package cmd

import (
	"context"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// fakeGateway adds a browser DevTools endpoint (for the session cookie) and Lark's web gateway to a fake
// browser. answer builds the response message for a command; a nil answer makes the gateway reply 401.
type fakeGateway struct {
	calls   []int // commands received
	cookies []string
}

func addFakeGateway(t *testing.T, f *fakeDevtools, session string, answer func(command int, message []pbItem) []byte) *fakeGateway {
	g := &fakeGateway{}
	mux := f.srv.Config.Handler.(*http.ServeMux)
	up := websocket.Upgrader{}
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"ws://` + r.Host + `/devtools/browser/b"}`))
	})
	mux.HandleFunc("/devtools/browser/b", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			var msg struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			if c.ReadJSON(&msg) != nil {
				return
			}
			cookies := []map[string]string{{"name": "session", "value": "other-site", "domain": ".example.com"}}
			if session != "" {
				cookies = append(cookies, map[string]string{"name": "session", "value": session, "domain": ".larksuite.com"})
			}
			_ = c.WriteJSON(map[string]any{"id": msg.ID, "result": map[string]any{"cookies": cookies}})
		}
	})
	mux.HandleFunc("/im/gateway/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		packet, err := pbParse(body)
		if err != nil || r.Header.Get("Content-Type") != "application/x-protobuf" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var command int
		var message, requestID []byte
		for _, p := range packet {
			switch p.field {
			case 3:
				command = int(p.varint)
			case 5:
				message = p.data
			case 6:
				requestID = p.data
			}
		}
		f.mu.Lock()
		g.calls = append(g.calls, command)
		g.cookies = append(g.cookies, r.Header.Get("Cookie"))
		f.mu.Unlock()
		fields, _ := pbParse(message)
		var reply []byte
		if answer != nil && r.Header.Get("x-command") == strconv.Itoa(command) {
			reply = answer(command, fields)
		}
		if reply == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		out := pbUint(nil, 2, 1)
		out = pbUint(out, 3, 1)
		out = pbBytes(out, 5, reply)
		out = pbBytes(out, 6, requestID)
		_, _ = w.Write(out)
	})
	t.Setenv("LARK_MSG_LINK_GATEWAY", f.srv.URL)
	t.Setenv("LARK_MSG_LINK_NO_GATEWAY", "")
	return g
}

// grantingGateway answers the test link with chat 123, position 7, created at 1700000000.123.
func grantingGateway(command int, message []pbItem) []byte {
	switch command {
	case 1151:
		if len(message) != 1 || string(message[0].data) != "test" {
			return pbUint(nil, 1, 0)
		}
		return pbBytes(pbUint(nil, 1, 1), 2, []byte("https://applink.larksuite.com/client/chat/open?chatId=123&position=7"))
	case 43:
		m := pbBytes(nil, 1, []byte("7000000000000000001"))
		m = pbUint(m, 4, 1700000000)
		m = pbUint(m, 14, 1700000999)       // update time, seconds
		m = pbUint(m, 28, 1844000000000000) // an unrelated large number
		m = pbUint(m, 62, 1700000000123)    // create time, milliseconds
		m = pbUint(m, 76, 1700000999456)    // update time, milliseconds
		return pbBytes(nil, 1, pbBytes(pbUint(nil, 1, 7), 2, m))
	case 1150:
		want := map[int]uint64{1: 123, 2: 1, 3: 7000000000000000001}
		for _, f := range message {
			if f.data != nil || want[f.field] != f.varint {
				return pbUint(nil, 9, 0) // a reply without a link
			}
			delete(want, f.field)
		}
		if len(want) != 0 {
			return pbUint(nil, 9, 0)
		}
		return pbBytes(pbBytes(nil, 1, []byte("NEW")), 2, []byte("https://applink.larksuite.com/client/message/link/open?token=NEW"))
	}
	return nil
}

func TestGatewayCreatesALinkForARememberedChatWithoutATab(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	f := newFakeDevtools(t, &fakeTab{id: "OTHER", url: "https://example.com/"})
	g := addFakeGateway(t, f, "SESSION-SECRET", grantingGateway)
	updateLinkState(func(s *linkState) { s.Chats["oc_known"] = "123" })
	plan := messageLinkPlan{Position: 7, AnchorMs: "1700000000123", MessageMs: "1700000000123"}
	link, err := createMessageLink(context.Background(), plan, "oc_known")
	if err != nil {
		t.Fatal(err)
	}
	if link != "https://applink.larksuite.com/client/message/link/open?token=NEW" {
		t.Fatalf("link = %q", link)
	}
	if len(g.calls) != 2 || g.calls[0] != 43 || g.calls[1] != 1150 {
		t.Fatalf("gateway commands: %v", g.calls)
	}
	if f.tab("OTHER").evals != 0 || len(f.tab("OTHER").navigated) != 0 {
		t.Fatal("touched a tab")
	}
	if e := loadLinkState().Tokens["NEW"]; e.ChatID != "123" || e.Position != "7" {
		t.Fatalf("new link not cached for reading back: %+v", e)
	}
}

// A chat position that holds a different message (a stale remembered chat id) must never get a link.
func TestGatewayCreateRefusesAMessageThatDoesNotMatch(t *testing.T) {
	isolateConfig(t)
	f := newFakeDevtools(t, &fakeTab{id: "OTHER", url: "https://example.com/"})
	g := addFakeGateway(t, f, "S", grantingGateway)
	for name, plan := range map[string]messageLinkPlan{
		"other create time": {Position: 7, AnchorMs: "1700000000999", MessageMs: "1700000000999", HintChat: "123"},
		"update time":       {Position: 7, AnchorMs: "1700000999456", MessageMs: "1700000999456", HintChat: "123"},
		"thread reply":      {Thread: true, Position: 7, AnchorMs: "1700000000123", MessageMs: "1700000000500", HintChat: "123"},
		"unknown chat":      {Position: 7, AnchorMs: "1700000000123", MessageMs: "1700000000123"},
	} {
		if _, err := createLinkViaGateway(context.Background(), plan); err == nil {
			t.Errorf("%s: created a link", name)
		}
	}
	for _, c := range g.calls {
		if c == 1150 {
			t.Fatal("asked Lark to create a link for a message that did not match")
		}
	}
}

func TestGatewayResolvesALinkWithoutAnyMessengerTab(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	f := newFakeDevtools(t, &fakeTab{id: "OTHER", url: "https://example.com/"})
	g := addFakeGateway(t, f, "SESSION-SECRET", grantingGateway)
	r, err := resolveMessageLink(context.Background(), testMsgLink)
	if err != nil {
		t.Fatal(err)
	}
	if r.Target.ChatID != "123" || r.Target.Position != "7" || r.CreateMs != "1700000000123" {
		t.Fatalf("resolved %+v", r)
	}
	if len(g.calls) != 2 || g.calls[0] != 1151 || g.calls[1] != 43 {
		t.Fatalf("gateway commands: %v", g.calls)
	}
	for _, c := range g.cookies {
		if c != "session=SESSION-SECRET" {
			t.Fatalf("sent cookie header %q, want only the Lark session", c)
		}
	}
	if f.tab("OTHER").evals != 0 || len(f.tab("OTHER").navigated) != 0 {
		t.Fatal("touched a tab")
	}
	if e := loadLinkState().Tokens["test"]; e.ChatID != "123" || e.CreateMs != "1700000000123" {
		t.Fatalf("answer not cached: %+v", e)
	}
	if b, _ := os.ReadFile(linkStatePath()); strings.Contains(string(b), "SESSION-SECRET") {
		t.Fatal("session cookie written to the cache")
	}
}

func TestGatewayFailureFallsBackToTheMessengerTab(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	f := newFakeDevtools(t, &fakeTab{id: "M", url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: resolverAnswer})
	g := addFakeGateway(t, f, "EXPIRED", nil) // the gateway answers 401
	if _, err := resolveMessageURL(context.Background(), testMsgLink); err != nil {
		t.Fatal(err)
	}
	if len(g.calls) != 1 || f.tab("M").evals != 1 {
		t.Fatalf("gateway calls %v, tab evaluations %d: want one failed gateway call, then the tab", g.calls, f.tab("M").evals)
	}
}

func TestGatewayDenialIsFinal(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	f := newFakeDevtools(t, &fakeTab{id: "M", url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: resolverAnswer})
	addFakeGateway(t, f, "S", func(command int, message []pbItem) []byte { return pbUint(nil, 1, 0) })
	_, err := resolveMessageURL(context.Background(), testMsgLink)
	if err == nil || !strings.Contains(err.Error(), "did not grant access") {
		t.Fatalf("err = %v", err)
	}
	if f.tab("M").evals != 0 {
		t.Fatal("asked the Messenger tab after Lark had already refused")
	}
}

func TestGatewayBaseOnlyAcceptsLarkOrLoopback(t *testing.T) {
	for v, ok := range map[string]bool{
		"": true,
		"https://internal-api-lark-api-sg.larksuite.com": true,
		"http://127.0.0.1:9":                             true,
		"https://evil.example.com":                       false,
		"http://internal-api-lark-api.larksuite.com":     false,
		"https://larksuite.com.evil.io":                  false,
	} {
		t.Setenv("LARK_MSG_LINK_GATEWAY", v)
		if _, err := gatewayBase("larksuite.com"); (err == nil) != ok {
			t.Errorf("gatewayBase with %q: err=%v, want ok=%v", v, err, ok)
		}
	}
	t.Setenv("LARK_MSG_LINK_GATEWAY", "")
	if base, _ := gatewayBase("feishu.cn"); base != "https://internal-api-lark-api.feishu.cn" {
		t.Errorf("default base = %q", base)
	}
}

func TestPbParseRejectsTruncatedInput(t *testing.T) {
	whole := pbBytes(pbUint(nil, 1, 300), 2, []byte("hello"))
	if items, err := pbParse(whole); err != nil || len(items) != 2 || items[0].varint != 300 || string(items[1].data) != "hello" {
		t.Fatalf("round trip: %v %v", items, err)
	}
	if _, err := pbParse(whole[:len(whole)-2]); err == nil {
		t.Fatal("accepted a truncated message")
	}
}
