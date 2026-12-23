package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// The fast resolver talks to the browser's DevTools port directly. It evaluates
// one read-only script in a Messenger tab that is already signed in and loaded,
// preferring the tab lark opened earlier and kept. Only when no such tab exists
// does it open one (through browserctrl, in the background) and keep it for the
// next run. A browserctrl call costs seconds of Node start-up and opening a
// Messenger tab costs a full web-client load, so both are avoided when possible.

// errNoDevTools means the fast path cannot reach the browser; the caller falls back to browserctrl alone.
var errNoDevTools = errors.New("browser DevTools port unavailable")

// linkResolverAgent is the browserctrl identity of the tab lark keeps. A stable id lets later runs reuse its claim.
const linkResolverAgent = "lark-msg-link"

type devtoolsTarget struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func devtoolsTargets(ctx context.Context, port int) ([]devtoolsTarget, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/json/list", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DevTools answered %s", resp.Status)
	}
	var targets []devtoolsTarget
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return nil, err
	}
	return targets, nil
}

// devtoolsPage is one DevTools connection to a page target.
type devtoolsPage struct {
	ws        *websocket.Conn
	next      int
	mu        sync.Mutex
	lastLoc   string // for the trace
	lastState messengerTabState
}

func dialDevtoolsPage(ctx context.Context, wsURL string) (*devtoolsPage, error) {
	u, err := url.Parse(wsURL)
	if err != nil || u.Scheme != "ws" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		return nil, fmt.Errorf("refusing non-local DevTools endpoint")
	}
	d := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	ws, _, err := d.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	return &devtoolsPage{ws: ws}, nil
}

func (p *devtoolsPage) Close() { _ = p.ws.Close() }

func (p *devtoolsPage) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next++
	id := p.next
	if err := p.ws.WriteJSON(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(60 * time.Second)
	}
	_ = p.ws.SetReadDeadline(deadline)
	for {
		var r struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := p.ws.ReadJSON(&r); err != nil {
			return nil, err
		}
		if r.ID != id {
			continue // an event or an older reply
		}
		if r.Error != nil {
			return nil, fmt.Errorf("DevTools %s: %s", method, r.Error.Message)
		}
		return r.Result, nil
	}
}

// eval runs an expression (awaiting a promise) and returns its string value.
func (p *devtoolsPage) eval(ctx context.Context, expr string) (string, error) {
	raw, err := p.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true})
	if err != nil {
		return "", err
	}
	var r struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", err
	}
	if ex := r.ExceptionDetails; ex != nil {
		d := ex.Text
		if ex.Exception != nil && ex.Exception.Description != "" {
			d = strings.SplitN(ex.Exception.Description, "\n", 2)[0]
		}
		return "", fmt.Errorf("%s", strings.TrimPrefix(d, "Error: "))
	}
	s, ok := r.Result.Value.(string)
	if !ok {
		return "", fmt.Errorf("browser script returned no text")
	}
	return s, nil
}

type messengerTabState int

const (
	tabElsewhere messengerTabState = iota
	tabLoading
	tabReady
	tabDegraded
	tabSignedOut
)

var messengerPath = regexp.MustCompile(`^/(next/)?messenger(/|$)`)

// classifyMessengerTab reads a tab's location and whether the web client's transport is up.
func classifyMessengerTab(origin, location string, transport bool) messengerTabState {
	if location == "" || location == "about:blank" {
		return tabLoading // a new tab before its first navigation commits
	}
	u, err := url.Parse(location)
	if err != nil {
		return tabElsewhere
	}
	want, _ := url.Parse(origin)
	host := strings.ToLower(u.Hostname())
	p := strings.ToLower(u.Path)
	signIn := strings.HasPrefix(host, "accounts.") || strings.HasPrefix(host, "passport.") || strings.HasPrefix(p, "/accounts") || strings.Contains(p, "/login") || strings.Contains(p, "/suite/passport")
	if u.Scheme == "https" && want != nil && host == want.Hostname() {
		switch {
		case signIn:
			return tabSignedOut
		case messengerPath.MatchString(u.Path) && strings.Contains(p, "degraded"):
			return tabDegraded
		case messengerPath.MatchString(u.Path) && transport:
			return tabReady
		case messengerPath.MatchString(u.Path):
			return tabLoading
		}
		return tabElsewhere
	}
	if signIn && (strings.HasSuffix(host, ".larksuite.com") || strings.HasSuffix(host, ".feishu.cn")) {
		return tabSignedOut
	}
	return tabElsewhere
}

const probeTabJS = `JSON.stringify({l:location.href,t:typeof window.LarkAPI?.transport?.callServerApi==="function"})`

func probeMessengerTab(ctx context.Context, p *devtoolsPage, origin string) (messengerTabState, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s, err := p.eval(ctx, probeTabJS)
	if err != nil {
		return tabElsewhere, err
	}
	var r struct {
		L string `json:"l"`
		T bool   `json:"t"`
	}
	if json.Unmarshal([]byte(s), &r) != nil {
		return tabElsewhere, fmt.Errorf("cannot read tab state")
	}
	st := classifyMessengerTab(origin, r.L, r.T)
	if p.lastLoc != r.L || p.lastState != st {
		p.lastLoc, p.lastState = r.L, st
		traceLink("tab at %s (state %d)", r.L, st)
	}
	return st, nil
}

func signedOutError(browser, origin string) error {
	return fmt.Errorf("the Lark web session in %s is signed out: sign in at %s in that browser, then retry", browser, strings.TrimSuffix(origin, "messenger/"))
}

// waitMessengerReady polls the tab from outside the page (background tabs throttle in-page timers) until the
// web client is up. It reloads a degraded Messenger page once. It fails fast when the tab lands on a sign-in page.
func waitMessengerReady(ctx context.Context, p *devtoolsPage, browser, origin string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	reloaded := false
	var elsewhereSince time.Time
	for {
		st, err := probeMessengerTab(ctx, p, origin)
		if err != nil {
			// The document may be mid-navigation; the next probe answers.
			st = tabLoading
		}
		if st != tabElsewhere {
			elsewhereSince = time.Time{}
		} else if elsewhereSince.IsZero() {
			elsewhereSince = time.Now()
		}
		// A degraded page needs a reload; a page that stays off Messenger (not a passing redirect) is sent back.
		// This is only ever done to the tab lark opened.
		stuck := st == tabDegraded || (st == tabElsewhere && time.Since(elsewhereSince) > 3*time.Second)
		switch {
		case st == tabReady:
			return nil
		case st == tabSignedOut:
			return signedOutError(browser, origin)
		case stuck && reloaded && st == tabDegraded:
			return fmt.Errorf("Lark Messenger stays in degraded mode in %s after a reload", browser)
		case stuck && !reloaded:
			reloaded = true
			if _, err := p.call(ctx, "Page.navigate", map[string]any{"url": origin}); err != nil {
				return err
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Lark Messenger did not finish loading in %s within %s", browser, wait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// navigatedAway reports an evaluation cut short by the page navigating.
func navigatedAway(err error) bool {
	s := err.Error()
	return strings.Contains(s, "navigated or closed") || strings.Contains(s, "context was destroyed") || strings.Contains(s, "Cannot find context")
}

// devtoolsPort finds the browser's DevTools port: LARK_CDP_PORT, then the remembered port, then browserctrl's
// browser list. The second result says whether the port came from the cache (and may be stale).
func devtoolsPort(ctx context.Context, browser string, st *linkState) (int, bool) {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("LARK_CDP_PORT"))); err == nil && v > 0 {
		return v, false
	}
	if e := st.Browsers[browser]; e.Port > 0 {
		return e.Port, true
	}
	return browserctrlPort(ctx, browser), false
}

func browserctrlPort(ctx context.Context, browser string) int {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "browserctrl", "browsers", "--json")
	c.Env = browserctrlEnv()
	b, err := c.Output()
	if err != nil {
		return 0
	}
	var list []struct {
		Key        string `json:"key"`
		Port       int    `json:"port"`
		Debuggable bool   `json:"debuggable"`
	}
	if json.Unmarshal(b, &list) != nil {
		return 0
	}
	for _, l := range list {
		if l.Key == browser && l.Debuggable && l.Port > 0 {
			return l.Port
		}
	}
	return 0
}

// openResolverTab opens a background Messenger tab through browserctrl without waiting for the page's load event
// (the web client keeps loading long after it is usable) and returns its DevTools target id.
func openResolverTab(ctx context.Context, browser, origin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "browserctrl", "--browser", browser, "--agent-id", linkResolverAgent, "open", origin, "--until", "none", "--id", "--json")
	c.Env = browserctrlEnv()
	var stderr bytes.Buffer
	c.Stderr = &stderr
	b, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("browserctrl open: %s", strings.TrimSpace(stderr.String()+" "+err.Error()))
	}
	var r struct {
		TargetID string `json:"targetId"`
	}
	if json.Unmarshal(b, &r) != nil || r.TargetID == "" {
		return "", fmt.Errorf("browserctrl open returned no tab")
	}
	return r.TargetID, nil
}

// resolverWorkspace returns the configured workspace origin, or discovers it from the open tabs (persisting an
// origin seen on a Messenger tab, as the browserctrl path does).
func resolverWorkspace(urls []string) (string, error) {
	workspace := firstLinkSetting(msgLinkWorkspaceURL, os.Getenv("LARK_MSG_LINK_WORKSPACE_URL"), linkConfigWorkspace())
	if workspace != "" {
		return linkWorkspaceOrigin(workspace)
	}
	origin, messenger, err := discoverWorkspaceOrigin(urls)
	if err != nil {
		return "", err
	}
	if origin == "" {
		return "", fmt.Errorf("no Lark workspace found in the browser tabs; run `lark config set message_links.workspace_url https://<team>.larksuite.com`, or pass --workspace-url, or set LARK_MSG_LINK_WORKSPACE_URL, or open any signed-in Lark tab in the selected browser")
	}
	if messenger {
		cacheDiscoveredWorkspace(origin)
	}
	return origin, nil
}

// devtoolsEvalInMessenger evaluates the script in a ready Messenger tab over DevTools. It returns errNoDevTools
// (wrapped) when the browser cannot be reached that way.
func devtoolsEvalInMessenger(ctx context.Context, browser string, buildScript func(origin string) string) ([]byte, error) {
	st := loadLinkState()
	port, cached := devtoolsPort(ctx, browser, st)
	traceLink("devtools port %d (cached %v)", port, cached)
	if port == 0 {
		return nil, errNoDevTools
	}
	targets, err := devtoolsTargets(ctx, port)
	if err != nil && cached {
		if port = browserctrlPort(ctx, browser); port > 0 {
			targets, err = devtoolsTargets(ctx, port)
		}
	}
	if err != nil || port == 0 {
		return nil, fmt.Errorf("%w: %v", errNoDevTools, err)
	}
	urls := make([]string, 0, len(targets))
	for _, t := range targets {
		if t.Type == "page" {
			urls = append(urls, t.URL)
		}
	}
	origin, err := resolverWorkspace(urls)
	if err != nil {
		return nil, err
	}
	own := st.Browsers[browser].TargetID
	traceLink("%d tabs listed; kept tab %q", len(targets), own)
	remember := func(targetID string) {
		updateLinkState(func(s *linkState) {
			s.Browsers[browser] = linkBrowserEntry{Port: port, TargetID: targetID, UsedAt: time.Now()}
		})
	}
	if own != "" {
		// Mark the kept tab as in use before touching it, so "lark msg close-tab" does not close it mid-lookup.
		remember(own)
	}

	run := func(t devtoolsTarget, wait time.Duration, mine bool) ([]byte, bool, error) {
		p, err := dialDevtoolsPage(ctx, t.WebSocketDebuggerURL)
		if err != nil {
			return nil, false, nil
		}
		defer p.Close()
		if mine {
			// A tab that has just loaded may still redirect or reload once the client is up, which destroys the
			// evaluation; wait for it again and rerun the (read-only or idempotent) script.
			for attempt := 0; ; attempt++ {
				if err := waitMessengerReady(ctx, p, browser, origin, wait); err != nil {
					return nil, true, err
				}
				traceLink("tab %s ready (own)", t.ID)
				out, err := p.eval(ctx, buildScript(origin))
				traceLink("script done (err %v)", err)
				if err != nil && attempt < 3 && navigatedAway(err) {
					continue
				}
				return []byte(out), true, err
			}
		} else if st, err := probeMessengerTab(ctx, p, origin); err != nil || st != tabReady {
			traceLink("tab %s not usable (state %d)", t.ID, st)
			return nil, false, nil // someone else's tab that is not usable as it is: leave it alone
		}
		traceLink("tab %s ready", t.ID)
		out, err := p.eval(ctx, buildScript(origin))
		traceLink("script done (err %v)", err)
		return []byte(out), true, err
	}

	// Use a Messenger tab that is ready as it is: the kept tab first, then any other tab of the workspace.
	// Reloading or opening a Messenger tab can push the workspace's other Messenger tabs into degraded mode,
	// so that is done only when no tab is usable as it is.
	var ownTab *devtoolsTarget
	var ready []devtoolsTarget
	for _, t := range targets {
		if t.Type != "page" || t.WebSocketDebuggerURL == "" {
			continue
		}
		if t.ID == own {
			t := t
			ownTab = &t
			ready = append([]devtoolsTarget{t}, ready...)
		} else if classifyMessengerTab(origin, t.URL, true) == tabReady {
			ready = append(ready, t)
		}
	}
	for i, t := range ready {
		if i == 5 {
			break
		}
		if out, used, err := run(t, 0, false); used {
			if err == nil {
				remember(own) // refresh the port; the kept tab, if any, stays the same
			}
			return out, err
		}
	}
	// The kept tab exists but is not ready: wait for it, reloading it when degraded.
	if ownTab != nil {
		if out, used, err := run(*ownTab, 45*time.Second, true); used {
			if err == nil {
				remember(own)
			}
			return out, err
		}
	}
	// 3. Open a background tab and keep it for later runs.
	traceLink("opening a resolver tab")
	id, err := openResolverTab(ctx, browser, origin)
	traceLink("opened %s (err %v)", id, err)
	if err != nil {
		return nil, err
	}
	remember(id)
	targets, err = devtoolsTargets(ctx, port)
	if err != nil {
		return nil, err
	}
	for _, t := range targets {
		if t.ID == id {
			out, _, err := run(t, 45*time.Second, true)
			return out, err
		}
	}
	return nil, fmt.Errorf("the resolver tab %s is not visible over DevTools", id)
}
