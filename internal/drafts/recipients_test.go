package drafts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestThePageSaysWhenHeHasNeverWrittenThere(t *testing.T) {
	w := newWorld(t)
	d := w.add("It moves on Thursday.")
	if got := w.store.recipient(w.store.data.Drafts[d.ID]); got != nil {
		t.Fatalf("without a checker there is nothing to say, not %+v", got)
	}
	sum := sha256.Sum256([]byte("looker"))
	w.cfg.Clients = append(w.cfg.Clients, Client{Name: "Recipients", Prefix: "recipients:", Only: "recipients", TokenSHA256: hex.EncodeToString(sum[:])})
	if err := w.cfg.check(); err != nil {
		t.Fatal(err)
	}
	call := func(token, method, path string, body, out any) int {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+token)
		return w.do(w.agent, r, out)
	}
	// Its key does this and nothing else, and no other key does this.
	if code := call("looker", "GET", "/agent/drafts", nil, nil); code != 403 {
		t.Fatalf("the checker's key listed drafts: %d", code)
	}
	if code := call("looker", "POST", "/agent/drafts/"+d.ID+"/withdraw", struct{}{}, nil); code != 403 {
		t.Fatalf("the checker's key withdrew: %d", code)
	}
	for _, token := range []string{"thinkpad", "chris"} {
		if code := call(token, "GET", "/agent/recipients", nil, nil); code != 403 {
			t.Fatalf("%s asked where messages go: %d", token, code)
		}
		if code := call(token, "POST", "/agent/recipients", struct{}{}, nil); code != 403 {
			t.Fatalf("%s said who is known: %d", token, code)
		}
	}
	if got := w.store.recipient(w.store.data.Drafts[d.ID]); got == nil || got.State != "unchecked" {
		t.Fatalf("before the check: %+v", got)
	}
	var asked []Going
	if code := call("looker", "GET", "/agent/recipients", nil, &asked); code != 200 || len(asked) != 1 || asked[0].App != "Lark" || asked[0].Chat != group {
		t.Fatalf("asked %d %+v", code, asked)
	}
	to := asked[0].To
	if len(to) != 1 || to[0] != "Ann Lee" {
		t.Fatalf("the owner is not one of them: %v", to)
	}
	say := func(key string, c Checked) {
		c.Key = key
		if code := call("looker", "POST", "/agent/recipients", map[string]any{"checks": []Check{{d.ID, c}}}, nil); code != 200 {
			t.Fatalf("saying answered %d", code)
		}
	}
	say("another", Checked{})
	if got := w.store.recipient(w.store.data.Drafts[d.ID]); got.State != "unchecked" {
		t.Fatalf("a word on another destination counted: %+v", got)
	}
	say(asked[0].Key, Checked{New: to, Near: []Near{{"Ann Lee", "Anne Lee"}}})
	got := w.store.recipient(w.store.data.Drafts[d.ID])
	if got.State != "first" || !got.Group && len(got.New) != 1 || len(got.Near) != 1 {
		t.Fatalf("first: %+v", got)
	}
	call("looker", "GET", "/agent/recipients", nil, &asked)
	if len(asked) != 0 {
		t.Fatalf("asked again at once: %+v", asked)
	}
	say(w.store.going(w.store.data.Drafts[d.ID]).Key, Checked{})
	if got := w.store.recipient(w.store.data.Drafts[d.ID]); got != nil {
		t.Fatalf("a known one has a line: %+v", got)
	}
	say(w.store.going(w.store.data.Drafts[d.ID]).Key, Checked{Unchecked: true})
	if got := w.store.recipient(w.store.data.Drafts[d.ID]); got == nil || got.State != "unchecked" || !got.Since.IsZero() {
		t.Fatalf("a check that could not run is silent: %+v", got)
	}
	// Once the page itself has sent there, it is not the first time any more.
	say(w.store.going(w.store.data.Drafts[d.ID]).Key, Checked{New: to})
	before := w.add("An earlier one.")
	w.store.data.Drafts[before.ID].State = Sent
	if got := w.store.recipient(w.store.data.Drafts[d.ID]); got != nil {
		t.Fatalf("sent there before: %+v", got)
	}
}
