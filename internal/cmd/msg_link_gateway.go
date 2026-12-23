package cmd

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// The gateway route resolves a link token without a Messenger tab.
//
// The web client's callServerApi is one HTTPS POST to Lark's web gateway: a small protobuf packet
// {2: 1, 3: command, 5: request message, 6: request id}, authenticated only by the browser's "session"
// cookie. Sending that packet from here gives the same answer in a fraction of a second, and no Messenger
// tab has to be loaded or kept (a loaded Messenger keeps syncing: a CPU core or more on a small machine).
//
// The cookie is read from the running browser over its local DevTools port for each lookup. It is never
// written to disk or printed, and it is only ever sent to Lark's own gateway host (or to a loopback address
// in tests). When anything on this route fails, the caller falls back to the Messenger tab.
//
// Messages used (field numbers read from the web client's traffic, December 2026):
//
//	1151 GetMessageLinkPermission  request {1: token}             response {1: permission, 2: applink URL}
//	43   PullMessagesByPositions   request {1: chat id, 2: pos}   response {1: [{1: pos, 2: message}]}
//	     message {4: create time in seconds, ...: the same time in milliseconds}

var errGatewaySignedOut = errors.New("the Lark web session is signed out")

// pb helpers: the handful of protobuf wire operations this route needs.

func pbVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func pbUint(b []byte, field int, v uint64) []byte {
	return pbVarint(pbVarint(b, uint64(field)<<3), v)
}

func pbBytes(b []byte, field int, data []byte) []byte {
	b = pbVarint(b, uint64(field)<<3|2)
	b = pbVarint(b, uint64(len(data)))
	return append(b, data...)
}

type pbItem struct {
	field  int
	varint uint64 // wire type 0
	data   []byte // wire type 2; nil for other types
}

// pbParse splits one message into its fields. Fixed-width fields are skipped.
func pbParse(b []byte) ([]pbItem, error) {
	var out []pbItem
	bad := errors.New("malformed protobuf")
	read := func() (uint64, bool) {
		var v uint64
		for shift := uint(0); shift < 64; shift += 7 {
			if len(b) == 0 {
				return 0, false
			}
			c := b[0]
			b = b[1:]
			v |= uint64(c&0x7f) << shift
			if c < 0x80 {
				return v, true
			}
		}
		return 0, false
	}
	for len(b) > 0 {
		key, ok := read()
		if !ok || key>>3 == 0 {
			return nil, bad
		}
		item := pbItem{field: int(key >> 3)}
		switch key & 7 {
		case 0:
			if item.varint, ok = read(); !ok {
				return nil, bad
			}
			out = append(out, item)
		case 2:
			n, ok := read()
			if !ok || n > uint64(len(b)) {
				return nil, bad
			}
			item.data = b[:n:n]
			b = b[n:]
			out = append(out, item)
		case 1:
			if len(b) < 8 {
				return nil, bad
			}
			b = b[8:]
		case 5:
			if len(b) < 4 {
				return nil, bad
			}
			b = b[4:]
		default:
			return nil, bad
		}
	}
	return out, nil
}

// larkWebDomain is the registrable domain of a Lark/Feishu host, which the session cookie is scoped to.
func larkWebDomain(host string) (string, error) {
	host = strings.ToLower(host)
	for _, d := range []string{"larksuite.com", "feishu.cn"} {
		if host == d || strings.HasSuffix(host, "."+d) {
			return d, nil
		}
	}
	return "", fmt.Errorf("not a Lark/Feishu host")
}

// gatewayBase is the web gateway for a Lark domain. Any region's gateway serves a session, so the plain
// host is used. LARK_MSG_LINK_GATEWAY overrides it, but only with a Lark host or a loopback address: the
// session cookie must never be sent anywhere else.
func gatewayBase(domain string) (string, error) {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("LARK_MSG_LINK_GATEWAY")), "/"); v != "" {
		u, err := url.Parse(v)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return "", fmt.Errorf("invalid LARK_MSG_LINK_GATEWAY")
		}
		loopback := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
		_, derr := larkWebDomain(u.Hostname())
		if !(loopback && u.Scheme == "http") && !(derr == nil && u.Scheme == "https") {
			return "", fmt.Errorf("LARK_MSG_LINK_GATEWAY must be an https Lark host")
		}
		return v, nil
	}
	return "https://internal-api-lark-api." + domain, nil
}

// browserSessionCookie reads the web session cookie for domain from the running browser. No tab is involved.
func browserSessionCookie(ctx context.Context, port int, domain string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/json/version", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	var version struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	err = json.NewDecoder(resp.Body).Decode(&version)
	resp.Body.Close()
	if err != nil || version.WebSocketDebuggerURL == "" {
		return "", fmt.Errorf("browser DevTools endpoint not found")
	}
	p, err := dialDevtoolsPage(ctx, version.WebSocketDebuggerURL)
	if err != nil {
		return "", err
	}
	defer p.Close()
	raw, err := p.call(ctx, "Storage.getCookies", map[string]any{})
	if err != nil {
		return "", err
	}
	var r struct {
		Cookies []struct {
			Name   string `json:"name"`
			Value  string `json:"value"`
			Domain string `json:"domain"`
		} `json:"cookies"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return "", fmt.Errorf("cannot read the browser's cookies")
	}
	for _, c := range r.Cookies {
		if c.Name == "session" && strings.TrimPrefix(strings.ToLower(c.Domain), ".") == domain && c.Value != "" {
			return c.Value, nil
		}
	}
	return "", errGatewaySignedOut
}

// gatewayCall sends one command and returns its response message.
func gatewayCall(ctx context.Context, base, session string, command int, message []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	id := make([]byte, 4)
	_, _ = rand.Read(id)
	requestID := hex.EncodeToString(id)
	packet := pbUint(nil, 2, 1)
	packet = pbUint(packet, 3, uint64(command))
	packet = pbBytes(packet, 5, message)
	packet = pbBytes(packet, 6, []byte(requestID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/im/gateway/", bytes.NewReader(packet))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("x-command", strconv.Itoa(command))
	req.Header.Set("x-request-id", requestID)
	req.Header.Set("Cookie", "session="+session)
	// Never follow a redirect: the cookie header must not travel to another host.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Lark gateway unreachable") // the wrapped error could quote the request
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errGatewaySignedOut
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Lark gateway answered %s", resp.Status)
	}
	fields, err := pbParse(body)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		if f.field == 5 && f.data != nil {
			return f.data, nil
		}
	}
	return nil, fmt.Errorf("Lark gateway answered without a message")
}

// resolveLinkViaGateway answers like resolveMessageScript does in a Messenger tab: the link's permission
// and jump URL, plus the message's create time when it can be read.
func resolveLinkViaGateway(ctx context.Context, linkHost, token string) ([]byte, error) {
	if os.Getenv("LARK_MSG_LINK_NO_GATEWAY") != "" {
		return nil, fmt.Errorf("gateway route switched off by LARK_MSG_LINK_NO_GATEWAY")
	}
	domain, err := larkWebDomain(linkHost)
	if err != nil {
		return nil, err
	}
	base, err := gatewayBase(domain)
	if err != nil {
		return nil, err
	}
	browser, err := linkBrowser(ctx)
	if err != nil {
		return nil, err
	}
	port, _ := devtoolsPort(ctx, browser, loadLinkState())
	if port == 0 {
		return nil, errNoDevTools
	}
	session, err := browserSessionCookie(ctx, port, domain)
	if err != nil {
		return nil, err
	}
	traceLink("gateway route: session cookie read from %s", browser)
	answer, err := gatewayCall(ctx, base, session, 1151, pbBytes(nil, 1, []byte(token)))
	if err != nil {
		return nil, err
	}
	fields, err := pbParse(answer)
	if err != nil {
		return nil, err
	}
	out := struct {
		Permission int    `json:"permission"`
		URL        string `json:"url"`
		CreateMs   string `json:"createMs,omitempty"`
	}{}
	for _, f := range fields {
		switch {
		case f.field == 1 && f.data == nil:
			out.Permission = int(f.varint)
		case f.field == 2 && f.data != nil:
			out.URL = string(f.data)
		}
	}
	traceLink("gateway route: permission %d", out.Permission)
	if out.Permission == 1 {
		if u, err := url.Parse(out.URL); err == nil {
			q := u.Query()
			position, perr := strconv.ParseUint(q.Get("position"), 10, 64)
			if chat := q.Get("chatId"); chat != "" && perr == nil && q.Get("threadId") == "" {
				out.CreateMs = gatewayCreateMs(ctx, base, session, chat, position)
			}
		}
	}
	return json.Marshal(out)
}

// gatewayCreateMs reads the create time (ms) of the message at a chat position, or "" when it cannot. The
// millisecond field is found by value (the one that matches the seconds field), not by a fixed number.
func gatewayCreateMs(ctx context.Context, base, session, chat string, position uint64) string {
	answer, err := gatewayCall(ctx, base, session, 43, pbUint(pbBytes(nil, 1, []byte(chat)), 2, position))
	if err != nil {
		return ""
	}
	entries, err := pbParse(answer)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.field != 1 || entry.data == nil {
			continue
		}
		pair, err := pbParse(entry.data)
		if err != nil {
			continue
		}
		var key uint64
		var message []byte
		for _, f := range pair {
			if f.field == 1 && f.data == nil {
				key = f.varint
			} else if f.field == 2 && f.data != nil {
				message = f.data
			}
		}
		if key != position || message == nil {
			continue
		}
		fields, err := pbParse(message)
		if err != nil {
			return ""
		}
		var seconds uint64
		for _, f := range fields {
			if f.field == 4 && f.data == nil {
				seconds = f.varint
			}
		}
		for _, f := range fields {
			if f.data == nil && seconds > 0 && f.varint/1000 == seconds && f.varint >= 1e12 {
				return strconv.FormatUint(f.varint, 10)
			}
		}
	}
	return ""
}
