package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/yjwong/lark-cli/internal/api"
)

func TestMain(m *testing.M) {
	// Never touch the real resolver cache or a real browser from tests.
	dir, _ := os.MkdirTemp("", "lark-msg-link-test")
	os.Setenv("LARK_MSG_LINK_CACHE", filepath.Join(dir, "message-links.json"))
	os.Unsetenv("LARK_CDP_PORT")
	// Tests never reach Lark's real web gateway; addFakeGateway switches the route back on against a fake.
	os.Setenv("LARK_MSG_LINK_NO_GATEWAY", "1")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// fakeTab is one page target of fakeDevtools.
type fakeTab struct {
	id, url   string
	transport bool                       // whether the web client is up
	onEval    func(expr string) string   // answers the resolver script
	navigated []string                   // Page.navigate calls
	afterNav  func(t *fakeTab, u string) // what a navigation does
	evals     int
}

type fakeDevtools struct {
	mu   sync.Mutex
	tabs []*fakeTab
	srv  *httptest.Server
}

func newFakeDevtools(t *testing.T, tabs ...*fakeTab) *fakeDevtools {
	f := &fakeDevtools{tabs: tabs}
	up := websocket.Upgrader{}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []map[string]string
		for _, tab := range f.tabs {
			out = append(out, map[string]string{"id": tab.id, "type": "page", "url": tab.url, "webSocketDebuggerUrl": "ws://" + r.Host + "/devtools/page/" + tab.id})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/devtools/page/", func(w http.ResponseWriter, r *http.Request) {
		tab := f.tab(strings.TrimPrefix(r.URL.Path, "/devtools/page/"))
		c, err := up.Upgrade(w, r, nil)
		if err != nil || tab == nil {
			return
		}
		defer c.Close()
		for {
			var msg struct {
				ID     int            `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if c.ReadJSON(&msg) != nil {
				return
			}
			f.mu.Lock()
			var value string
			switch msg.Method {
			case "Page.navigate":
				u, _ := msg.Params["url"].(string)
				tab.navigated = append(tab.navigated, u)
				if tab.afterNav != nil {
					tab.afterNav(tab, u)
				}
			case "Runtime.evaluate":
				expr, _ := msg.Params["expression"].(string)
				if expr == probeTabJS {
					b, _ := json.Marshal(map[string]any{"l": tab.url, "t": tab.transport})
					value = string(b)
				} else {
					tab.evals++
					value = tab.onEval(expr)
				}
			}
			f.mu.Unlock()
			_ = c.WriteJSON(map[string]any{"id": msg.ID, "result": map[string]any{"result": map[string]any{"type": "string", "value": value}}})
		}
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	t.Setenv("LARK_CDP_PORT", f.srv.URL[strings.LastIndex(f.srv.URL, ":")+1:])
	t.Setenv("LARK_MSG_LINK_CACHE", filepath.Join(t.TempDir(), "message-links.json"))
	t.Setenv("LARK_MSG_LINK_BROWSER", "chrome")
	t.Setenv("LARK_MSG_LINK_WORKSPACE_URL", "https://team.larksuite.com")
	return f
}

func (f *fakeDevtools) tab(id string) *fakeTab {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.tabs {
		if t.id == id {
			return t
		}
	}
	return nil
}

const resolvedJSON = `{"permission":1,"url":"https://applink.larksuite.com/client/chat/open?chatId=123&position=7","createMs":"1700000000123"}`

func resolverAnswer(expr string) string {
	if !strings.Contains(expr, "GetMessageLinkPermissionRequest") {
		return `{}`
	}
	return resolvedJSON
}

// noBrowserctrl makes any browserctrl call fail the test.
func noBrowserctrl(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(dir+"/browserctrl", []byte("#!/bin/sh\necho \"$*\" >> \""+dir+"/calls\"\nexit 9\n"), 0o700)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Cleanup(func() {
		if b, err := os.ReadFile(dir + "/calls"); err == nil {
			t.Errorf("unexpected browserctrl calls: %s", b)
		}
	})
}

func TestDevtoolsResolverReusesReadyMessengerTab(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	other := &fakeTab{id: "OTHER", url: "https://example.com/", onEval: func(string) string { t.Error("evaluated in a non-Lark tab"); return "" }}
	degraded := &fakeTab{id: "DEGR", url: "https://team.larksuite.com/next/messenger/degraded", onEval: func(string) string { t.Error("evaluated in a degraded tab"); return "" }}
	ready := &fakeTab{id: "READY", url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: resolverAnswer}
	newFakeDevtools(t, other, degraded, ready)

	r, err := resolveMessageLink(context.Background(), testMsgLink)
	if err != nil || r.Target.ChatID != "123" || r.Target.Position != "7" || r.CreateMs != "1700000000123" {
		t.Fatalf("%+v %v", r, err)
	}
	if len(degraded.navigated) != 0 {
		t.Fatal("navigated someone else's degraded tab")
	}
	// A token always names the same message: the second resolve needs no browser.
	ready.onEval = func(string) string { t.Error("token cache missed"); return "" }
	if r, err = resolveMessageLink(context.Background(), testMsgLink); err != nil || r.Target.Position != "7" || r.CreateMs != "1700000000123" {
		t.Fatalf("cached: %+v %v", r, err)
	}
}

func TestDevtoolsResolverReloadsItsOwnDegradedTab(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	own := &fakeTab{id: "OWN", url: "https://team.larksuite.com/next/messenger/degraded", onEval: resolverAnswer,
		afterNav: func(tab *fakeTab, u string) {
			tab.url, tab.transport = "https://team.larksuite.com/next/messenger/", true
		}}
	newFakeDevtools(t, own)
	updateLinkState(func(s *linkState) { s.Browsers["chrome"] = linkBrowserEntry{TargetID: "OWN"} })
	if _, err := resolveMessageURL(context.Background(), testMsgLink); err != nil {
		t.Fatal(err)
	}
	if len(own.navigated) != 1 || own.navigated[0] != "https://team.larksuite.com/messenger/" || own.evals != 1 {
		t.Fatalf("navigated=%v evals=%d", own.navigated, own.evals)
	}
}

func TestDevtoolsResolverFailsFastWhenSignedOut(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	own := &fakeTab{id: "OWN", url: "https://team.larksuite.com/accounts/page/login?redirect_uri=x", onEval: func(string) string { t.Error("evaluated on a sign-in page"); return "" }}
	newFakeDevtools(t, own)
	updateLinkState(func(s *linkState) { s.Browsers["chrome"] = linkBrowserEntry{TargetID: "OWN"} })
	_, err := resolveMessageURL(context.Background(), testMsgLink)
	if err == nil || !strings.Contains(err.Error(), "signed out") {
		t.Fatalf("got %v", err)
	}
}

func TestDevtoolsResolverOpensAndKeepsATab(t *testing.T) {
	isolateConfig(t)
	f := newFakeDevtools(t)
	dir := t.TempDir()
	// browserctrl open adds a fresh tab to the fake browser and reports its target id; nothing else is allowed.
	script := "#!/bin/sh\necho \"$*\" >> " + dir + "/calls\ncase \"$5\" in open) curl -s " + f.srv.URL + "/add >/dev/null; echo '{\"id\":\"NEW1\",\"targetId\":\"NEWTAB\"}';; *) exit 9;; esac\n"
	_ = os.WriteFile(dir+"/browserctrl", []byte(script), 0o700)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	f.srv.Config.Handler.(*http.ServeMux).HandleFunc("/add", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.tabs = append(f.tabs, &fakeTab{id: "NEWTAB", url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: resolverAnswer})
		f.mu.Unlock()
	})
	if _, err := resolveMessageURL(context.Background(), testMsgLink); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(dir + "/calls")
	if got := strings.TrimSpace(string(b)); got != "--browser chrome --agent-id lark-msg-link open https://team.larksuite.com/messenger/ --until none --id --json" {
		t.Fatalf("browserctrl calls: %q", got)
	}
	if loadLinkState().Browsers["chrome"].TargetID != "NEWTAB" {
		t.Fatal("opened tab not kept for reuse")
	}
	if strings.Contains(string(b), " close ") {
		t.Fatal("closed the kept tab")
	}
}

func TestClassifyMessengerTab(t *testing.T) {
	o := "https://team.larksuite.com/messenger/"
	for _, c := range []struct {
		loc       string
		transport bool
		want      messengerTabState
	}{
		{"https://team.larksuite.com/next/messenger/", true, tabReady},
		{"https://team.larksuite.com/messenger/", true, tabReady},
		{"https://team.larksuite.com/next/messenger/", false, tabLoading},
		{"about:blank", false, tabLoading},
		{"https://team.larksuite.com/next/messenger/degraded", false, tabDegraded},
		{"https://team.larksuite.com/accounts/page/login?x=1", false, tabSignedOut},
		{"https://accounts.larksuite.com/accounts/page/login", false, tabSignedOut},
		{"https://team.larksuite.com/docx/abc", true, tabElsewhere},
		{"https://other.larksuite.com/next/messenger/", true, tabElsewhere},
		{"https://team.larksuite.com.evil.test/next/messenger/", true, tabElsewhere},
	} {
		if got := classifyMessengerTab(o, c.loc, c.transport); got != c.want {
			t.Errorf("%s: got %d want %d", c.loc, got, c.want)
		}
	}
}

// windowPages answers only the time-window query; the full scan must not be needed.
type windowPages struct{ calls []api.ListMessagesOptions }

func (p *windowPages) ListMessagesAsUser(kind, id string, opts *api.ListMessagesOptions) ([]api.Message, bool, string, error) {
	p.calls = append(p.calls, *opts)
	if opts.StartTime == "" {
		return []api.Message{{MessageID: "far", MessagePosition: "9"}}, false, "", nil
	}
	return []api.Message{{MessageID: "near-other", MessagePosition: "8"}, {MessageID: "exact", MessagePosition: "7"}}, false, "", nil
}

func TestFindLinkedMessageNearUsesCreateTimeWindow(t *testing.T) {
	p := &windowPages{}
	m, err := findLinkedMessageNear(p, messageLinkTarget{"123", "7"}, "1700000000123")
	if err != nil || m.MessageID != "exact" || len(p.calls) != 1 {
		t.Fatalf("%+v %v %+v", m, err, p.calls)
	}
	if p.calls[0].StartTime != strconv.Itoa(1700000000-2) || p.calls[0].EndTime != strconv.Itoa(1700000000+2) {
		t.Fatalf("window %+v", p.calls[0])
	}
	// The window misses: fall back to the exact full scan, never a near match.
	p = &windowPages{}
	if _, err := findLinkedMessageNear(p, messageLinkTarget{"123", "9"}, "1700000000123"); err != nil || len(p.calls) != 2 {
		t.Fatalf("%v %+v", err, p.calls)
	}
	// No create time: straight to the full scan.
	p = &windowPages{}
	if m, err := findLinkedMessageNear(p, messageLinkTarget{"123", "9"}, ""); err != nil || m.MessageID != "far" || len(p.calls) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestDevtoolsResolverPrefersAReadyTabOverReloadingItsOwn(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	own := &fakeTab{id: "OWN", url: "https://team.larksuite.com/next/messenger/degraded", onEval: func(string) string { t.Error("evaluated in a degraded tab"); return "" }}
	ready := &fakeTab{id: "USER", url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: resolverAnswer}
	newFakeDevtools(t, ready, own)
	updateLinkState(func(s *linkState) { s.Browsers["chrome"] = linkBrowserEntry{TargetID: "OWN"} })
	if _, err := resolveMessageURL(context.Background(), testMsgLink); err != nil {
		t.Fatal(err)
	}
	if len(own.navigated) != 0 || ready.evals != 1 {
		t.Fatalf("reloaded own tab (%v) instead of using the ready one (evals %d)", own.navigated, ready.evals)
	}
	if loadLinkState().Browsers["chrome"].TargetID != "OWN" {
		t.Fatal("forgot the kept tab")
	}
}

func TestDevtoolsResolverPrefersItsOwnReadyTab(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	other := &fakeTab{id: "USER", url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: func(string) string { t.Error("used another tab first"); return "" }}
	own := &fakeTab{id: "OWN", url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: resolverAnswer}
	newFakeDevtools(t, other, own)
	updateLinkState(func(s *linkState) { s.Browsers["chrome"] = linkBrowserEntry{TargetID: "OWN"} })
	if _, err := resolveMessageURL(context.Background(), testMsgLink); err != nil || own.evals != 1 {
		t.Fatalf("%v evals=%d", err, own.evals)
	}
}
