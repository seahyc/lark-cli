package drafts

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	group  = "oc_group00000000000000"
	other  = "oc_other00000000000000"
	mine   = "oc_owner00000000000000"
	person = "oc_person0000000000000"
	ann    = "ou_ann"
	cy     = "ou_cy"
)

// fakeLark records what was sent and answers as Lark would.
type fakeLark struct {
	sent        []Payload
	keys        []string
	recalled    []string
	forwarded   []string
	unforwarded error
	onForward   func()
	fail        error
	uploaded    []string
	changed     []string
	frozen      error
	videos      []string
	upload      error
	groups      map[string][]string // chat id to its people
	groupNames  map[string]string   // chat id to its name; empty means "Bo Tan & Owner"
	made        []Group
	talk        []Said
	deaf        error
	blind       bool
	slow        chan struct{} // describing a chat waits for it
}

func (*fakeLark) AppID() string { return "cli_bot" }

func (f *fakeLark) Place(id string) (Place, map[string]string, error) {
	if f.slow != nil {
		<-f.slow
	}
	if f.blind {
		return Place{}, nil, errors.New("Lark is slow")
	}
	if people, ok := f.groups[id]; ok {
		names := map[string]string{}
		for _, p := range people {
			names[p] = p
		}
		name := f.groupNames[id]
		if name == "" {
			name = "Bo Tan & Owner"
		}
		return Place{ID: id, Name: name, Members: len(people), People: people}, names, nil
	}
	switch id {
	case group, other:
		return Place{ID: id, Name: "Ann & Owner", Members: 2, People: []string{"Ann Lee", "Owner"}}, map[string]string{ann: "Ann Lee", "ou_owner": "Owner"}, nil
	case mine, person:
		return Place{ID: id, Direct: true}, nil, nil
	}
	return Place{}, nil, errors.New("the bot is not in it")
}

func (*fakeLark) Quote(id string) (string, string, string, error) {
	if id == "om_parent000" {
		return group, ann, "when does it move?", nil
	}
	return other, "cli_bot", "elsewhere", nil
}

func (f *fakeLark) Talk(chat, parent string) ([]Said, error) { return f.talk, f.deaf }
func (f *fakeLark) Picture(message, key string) ([]byte, error) {
	return []byte("\x89PNG\r\n\x1a\n"), nil
}

func (*fakeLark) Person(id string) (string, error) {
	switch id {
	case "ou_bo":
		return "Bo Tan", nil
	case cy:
		return "Cy Lin", nil
	}
	return "", errors.New("unknown")
}

func (f *fakeLark) Detail(id string) string { return id + "@example.com" }

func (f *fakeLark) Groups(name string) (ids []string, err error) {
	for id := range f.groups {
		got := f.groupNames[id]
		if got == "" {
			got = "Bo Tan & Owner"
		}
		if name == got {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (f *fakeLark) CreateGroup(g Group, key string) (string, error) {
	f.made = append(f.made, g)
	id := fmt.Sprintf("oc_made0000000000000%d", len(f.made))
	f.groups[id] = g.People
	if f.groupNames == nil {
		f.groupNames = map[string]string{}
	}
	f.groupNames[id] = g.Name
	return id, nil
}

func (f *fakeLark) Avatar(chatID, openID string) ([]byte, error) {
	return []byte(png + "face of " + openID), nil
}

func (f *fakeLark) UploadVideo(path string) (string, error) {
	raw, _ := os.ReadFile(path)
	f.videos = append(f.videos, string(raw))
	return "file_1", nil
}

func (f *fakeLark) Upload(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil || f.upload != nil {
		return "", errors.Join(err, f.upload)
	}
	f.uploaded = append(f.uploaded, string(raw))
	return fmt.Sprintf("img_%d", len(f.uploaded)), nil
}

func (*fakeLark) Build(text string, images []string) (string, string, error) {
	var post []any
	for _, line := range strings.Split(text, "\n") {
		if line == imageMark {
			post, images = append(post, []any{map[string]any{"tag": "img", "image_key": images[0]}}), images[1:]
			continue
		}
		var out []any
		rest := line
		for {
			at := mention.FindStringSubmatchIndex(rest)
			if at == nil {
				break
			}
			out = append(out, map[string]any{"tag": "text", "text": rest[:at[0]]}, map[string]any{"tag": "at", "user_id": rest[at[2]:at[3]]})
			rest = rest[at[1]:]
		}
		post = append(post, append(out, map[string]any{"tag": "text", "text": rest}))
	}
	raw, err := json.Marshal(map[string]any{"en_us": map[string]any{"content": post}})
	return "post", string(raw), err
}

func (f *fakeLark) Send(p Payload, key string) (SentMessage, error) {
	f.sent, f.keys = append(f.sent, p), append(f.keys, key)
	return SentMessage{MessageID: fmt.Sprintf("om_sent%d", len(f.sent)), RootID: "om_root"}, f.fail
}

func (f *fakeLark) Forward(id, chat string) error {
	f.forwarded = append(f.forwarded, id+" "+chat)
	if f.onForward != nil {
		f.onForward()
	}
	return f.unforwarded
}

func (f *fakeLark) Change(id, content string) error {
	f.changed = append(f.changed, id+" "+content)
	return f.frozen
}

func (f *fakeLark) Recall(id string) error { f.recalled = append(f.recalled, id); return nil }

// softKey is a passkey in software.
type softKey struct {
	key *ecdsa.PrivateKey
	id  string
}

func newKey(t *testing.T, id string) softKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return softKey{k, id}
}

func (k softKey) public() Key {
	return Key{ID: k.id, X: b64.EncodeToString(k.key.X.FillBytes(make([]byte, 32))), Y: b64.EncodeToString(k.key.Y.FillBytes(make([]byte, 32)))}
}

func (k softKey) sign(challenge, rpID, origin, kind string, flags byte) Assertion {
	client, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin})
	site := sha256.Sum256([]byte(rpID))
	auth := append(site[:], flags, 0, 0, 0, 0)
	said := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, auth...), said[:]...))
	signature, _ := ecdsa.SignASN1(rand.Reader, k.key, digest[:])
	return Assertion{ID: k.id, ClientData: b64.EncodeToString(client), AuthData: b64.EncodeToString(auth), Signature: b64.EncodeToString(signature)}
}

type world struct {
	seen    string
	at      time.Time
	t       *testing.T
	store   *Store
	lark    *fakeLark
	page    http.Handler
	agent   http.Handler
	key     softKey
	cookie  *http.Cookie
	now     time.Time
	path    string
	cfg     *Config
	session Origin
}

const origin, rpID = "https://messages.vault.example.com", "vault.example.com"

func newWorld(t *testing.T) *world {
	w := &world{t: t, lark: &fakeLark{groups: map[string][]string{}}, key: newKey(t, "a2V5"), now: time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC), path: filepath.Join(t.TempDir(), "drafts.json"),
		session: Origin{ID: "t3:one", Title: "Move the job", URL: "https://t3.example.com/one"}}
	token := func(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
	w.cfg = &Config{Origin: origin, RPID: rpID, OwnerChat: mine, OwnerID: "ou_owner", OwnerName: "Owner", SenderName: "Chris", Web: "x", Agent: "x", Keys: []Key{w.key.public()},
		Clients: []Client{{Name: "ThinkPad", Prefix: "t3:", TokenSHA256: token("thinkpad")}, {Name: "Mac", Prefix: "t3-mac:", TokenSHA256: token("mac")}, {Name: "Chris", Prefix: "chris:", TokenSHA256: token("chris"), Bot: true}}}
	if err := w.cfg.check(); err != nil {
		t.Fatal(err)
	}
	w.reopen()
	return w
}

func (w *world) reopen() {
	w.t.Helper()
	s, err := Open(w.path, w.cfg, w.lark)
	if err != nil {
		w.t.Fatal(err)
	}
	s.now = func() time.Time { return w.now }
	w.store, w.page, w.agent = s, NewPage(s).Handler(), s.AgentHandler()
}

func (w *world) add(text string) *Draft {
	w.t.Helper()
	d, err := w.store.Add(Request{Origin: w.session, To: group, Text: text, Why: "They asked."})
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

func (w *world) post(path string, body any, out any) int {
	w.t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", origin+path, bytes.NewReader(raw))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Page", pageVersion())
	return w.do(w.page, r, out)
}

func (w *world) do(h http.Handler, r *http.Request, out any) int {
	if w.cookie != nil {
		r.AddCookie(w.cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	for _, c := range rec.Result().Cookies() {
		w.cookie = c
	}
	raw, _ := io.ReadAll(rec.Body)
	if out != nil {
		json.Unmarshal(raw, out)
	}
	return rec.Code
}

type question struct {
	Ticket  string
	Options struct{ Challenge string }
}

func (w *world) signIn() {
	w.t.Helper()
	var q question
	w.post("/api/login/begin", struct{}{}, &q)
	if code := w.post("/api/login/finish", signed{q.Ticket, w.key.sign(q.Options.Challenge, rpID, origin, "webauthn.get", 5)}, nil); code != 200 {
		w.t.Fatalf("sign-in answered %d", code)
	}
}

func (w *world) approve(d *Draft, own string) (int, map[string]string) {
	w.t.Helper()
	var q question
	out := map[string]string{}
	if code := w.post("/api/approve/begin", approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), own, w.seen, w.at}, &q); code != 200 {
		return code, out
	}
	return w.post("/api/approve/finish", signed{q.Ticket, w.key.sign(q.Options.Challenge, rpID, origin, "webauthn.get", 5)}, &out), out
}

func (w *world) events(prefix string) []Event {
	e, _ := w.store.Events(prefix)
	return e
}

func TestApprovedTextIsSentUnchangedOnce(t *testing.T) {
	w := newWorld(t)
	d := w.add("@{ou_ann} it moves on Thursday")
	w.signIn()
	if code, got := w.approve(d, "t3:one"); code != 200 || got["state"] != Sent {
		t.Fatal(code, got)
	}
	if len(w.lark.sent) != 1 || w.lark.sent[0].Hash() != d.Payload.Hash() || w.lark.keys[0] != d.ID {
		t.Fatalf("sent %+v, approved %+v", w.lark.sent, d.Payload)
	}
	if code, _ := w.approve(d, ""); code != 404 || len(w.lark.sent) != 1 {
		t.Fatal("a draft was sent twice")
	}
	e := w.events("t3:")
	if len(e) != 1 || e[0].State != Sent || !e[0].Own || e[0].MessageID != "om_sent1" || e[0].Changed || e[0].Text != "@{Ann Lee} it moves on Thursday" {
		t.Fatalf("%+v", e)
	}
	if len(w.events("t3-mac:")) != 0 {
		t.Fatal("another machine saw it")
	}
	proof := w.store.data.Drafts[d.ID].Proof
	digest := sha256.Sum256([]byte(proof.Statement))
	if err := verifyAssertion(proof.Assertion, w.cfg.Keys, rpID, origin, digest[:]); err != nil || !strings.Contains(proof.Statement, d.Payload.Hash()) {
		t.Fatal("the kept proof does not show what was approved")
	}
}

func TestApprovalNeedsTheOwnersPasskey(t *testing.T) {
	w := newWorld(t)
	d := w.add("hello")
	if code, _ := w.approve(d, ""); code != 401 {
		t.Fatalf("not signed in: %d", code)
	}
	w.signIn()
	stranger := newKey(t, w.key.id)
	for name, sign := range map[string]func(string) Assertion{
		"another key":        func(c string) Assertion { return stranger.sign(c, rpID, origin, "webauthn.get", 5) },
		"unknown key":        func(c string) Assertion { return newKey(t, "eA").sign(c, rpID, origin, "webauthn.get", 5) },
		"another challenge":  func(string) Assertion { return w.key.sign("AAAA", rpID, origin, "webauthn.get", 5) },
		"the vault's page":   func(c string) Assertion { return w.key.sign(c, rpID, "https://vault.example.com", "webauthn.get", 5) },
		"another site":       func(c string) Assertion { return w.key.sign(c, "example.com", origin, "webauthn.get", 5) },
		"a registration":     func(c string) Assertion { return w.key.sign(c, rpID, origin, "webauthn.create", 5) },
		"nobody verified":    func(c string) Assertion { return w.key.sign(c, rpID, origin, "webauthn.get", 1) },
		"an empty signature": func(string) Assertion { return Assertion{ID: w.key.id} },
	} {
		var q question
		w.post("/api/approve/begin", approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), "", "", time.Time{}}, &q)
		if code := w.post("/api/approve/finish", signed{q.Ticket, sign(q.Options.Challenge)}, nil); code != 403 {
			t.Errorf("%s: %d", name, code)
		}
		if code := w.post("/api/approve/finish", signed{q.Ticket, w.key.sign(q.Options.Challenge, rpID, origin, "webauthn.get", 5)}, nil); code != 400 {
			t.Errorf("%s: its ticket worked a second time: %d", name, code)
		}
	}
	// A sign-in is not an approval.
	var q question
	w.post("/api/login/begin", struct{}{}, &q)
	if code := w.post("/api/approve/finish", signed{q.Ticket, w.key.sign(q.Options.Challenge, rpID, origin, "webauthn.get", 5)}, nil); code != 400 {
		t.Errorf("a sign-in ticket approved: %d", code)
	}
	w.post("/api/approve/begin", approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), "", "", time.Time{}}, &q)
	w.now = w.now.Add(ticketLife)
	if code := w.post("/api/approve/finish", signed{q.Ticket, w.key.sign(q.Options.Challenge, rpID, origin, "webauthn.get", 5)}, nil); code != 400 {
		t.Errorf("an old ticket worked: %d", code)
	}
	if len(w.lark.sent) != 0 {
		t.Fatal("something was sent")
	}
}

func TestAChangeAfterThePageLoadedNeedsANewApproval(t *testing.T) {
	w := newWorld(t)
	d := w.add("one")
	w.signIn()
	var q question
	w.post("/api/approve/begin", approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), "", "", time.Time{}}, &q)
	if _, err := w.store.Replace(d.ID, Request{Origin: Origin{ID: "t3:one"}, Text: "two"}); err != nil {
		t.Fatal(err)
	}
	if code := w.post("/api/approve/finish", signed{q.Ticket, w.key.sign(q.Options.Challenge, rpID, origin, "webauthn.get", 5)}, nil); code != 409 {
		t.Fatalf("approved an old version: %d", code)
	}
	if code, _ := w.approve(d, ""); code != 409 || len(w.lark.sent) != 0 {
		t.Fatal("the old version could be approved")
	}
	if code, _ := w.approve(w.add("x"), "t3:somebody"); code != 400 {
		t.Fatal("replies went to a thread that did not write it")
	}
}

func TestFeedbackHoldsTheDraftUntilItIsReplaced(t *testing.T) {
	w := newWorld(t)
	d := w.add("It will move.")
	w.signIn()
	words := "Say *when*.\n<b>And ask</b> \"who reads it\""
	if code := w.post("/api/feedback", map[string]any{"id": d.ID, "rev": d.Rev, "text": words}, nil); code != 200 {
		t.Fatal(code)
	}
	held, _ := w.store.Lists()
	if held[0].State != Changes || held[0].Rev != 2 || !held[0].Feedback[0].Taken.IsZero() {
		t.Fatalf("%+v", held[0])
	}
	if code, _ := w.approve(d, ""); code != 404 {
		t.Fatal("feedback left it approvable")
	}
	if code, _ := w.approve(held[0], ""); code != 404 {
		t.Fatal("a draft waiting for changes could be approved")
	}
	if code := w.post("/api/edit", map[string]any{"id": d.ID, "rev": 2, "text": "x"}, nil); code != 404 {
		t.Fatal("editing made it approvable")
	}
	e := w.events("t3:")
	if len(e) != 1 || e[0].State != Changes || spoken(e[0].Note) != words || e[0].DraftID != d.ID || e[0].Own {
		t.Fatalf("%+v", e)
	}
	w.reopen() // nothing of this may live in memory only
	if err := w.store.Taken("t3-mac:", e[0].Seq); err != nil || len(w.events("t3:")) != 1 {
		t.Fatal("another machine took it")
	}
	w.store.Taken("t3:", e[0].Seq)
	if held, _ = w.store.Lists(); held[0].Feedback[0].Taken.IsZero() || len(w.events("t3:")) != 0 {
		t.Fatal("delivery is not shown")
	}
	next, err := w.store.Replace(d.ID, Request{Origin: Origin{ID: "t3:one"}, Text: "It moves on Thursday."})
	if err != nil || next.State != Waiting || next.Before != "It will move." {
		t.Fatal(err, next)
	}
	w.cookie = nil
	w.signIn()
	if code, got := w.approve(next, ""); code != 200 || got["state"] != Sent {
		t.Fatal(code, got)
	}
}

func TestHoldKeepsADraftAside(t *testing.T) {
	w := newWorld(t)
	d := w.add("one")
	w.signIn()
	if code := w.post("/api/hold", map[string]any{"id": d.ID, "rev": d.Rev, "hold": true}, nil); code != 200 {
		t.Fatal(code)
	}
	held, _ := w.store.Lists()
	if code, _ := w.approve(held[0], ""); code != 404 || held[0].State != Held {
		t.Fatal("a draft on hold could be sent")
	}
	w.now = w.now.Add(Lifetime)
	w.store.Sweep()
	next, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "two", Changed: "The date."})
	if err != nil || next.State != Held || next.Changed != "The date." {
		t.Fatal("a new version left the hold", err, next)
	}
	if err := w.store.Hold(d.ID, next.Rev, false); err != nil {
		t.Fatal(err)
	}
	back, _ := w.store.Lists()
	w.cookie = nil
	w.signIn()
	if code, got := w.approve(back[0], ""); code != 200 || got["state"] != Sent {
		t.Fatal(code, got)
	}
}

func TestSignInOutlivesARestart(t *testing.T) {
	w := newWorld(t)
	d := w.add("one")
	w.signIn()
	w.reopen()
	if code := w.post("/api/reject", map[string]any{"id": d.ID, "rev": 1}, nil); code != 200 {
		t.Fatal(code)
	}
	raw, _ := os.ReadFile(w.path)
	if strings.Contains(string(raw), w.cookie.Value) {
		t.Fatal("the cookie itself is on disk")
	}
}

func TestRejectCarriesItsReason(t *testing.T) {
	w := newWorld(t)
	d := w.add("hello")
	w.signIn()
	if code := w.post("/api/reject", map[string]any{"id": d.ID, "rev": d.Rev, "note": "Already settled."}, nil); code != 200 {
		t.Fatal(code)
	}
	if e := w.events("t3:"); len(e) != 1 || e[0].State != Rejected || e[0].Note != "Already settled." {
		t.Fatalf("%+v", e)
	}
	if code, _ := w.approve(d, ""); code != 404 {
		t.Fatal("a rejected draft was sent")
	}
}

func TestOwnersEdit(t *testing.T) {
	w := newWorld(t)
	d := w.add("@{ou_ann} hello")
	if d.Readable() != "@{Ann Lee} hello" {
		t.Fatal(d.Readable())
	}
	if _, err := w.store.Edit(d.ID, d.Rev, "@{Bob} hello"); err == nil {
		t.Fatal("a mention of nobody was accepted")
	}
	next, err := w.store.Edit(d.ID, d.Rev, "@{ann lee} good morning")
	if err != nil || next.Text != "@{ou_ann} good morning" {
		t.Fatal(err, next)
	}
	w.signIn()
	w.approve(next, "")
	if e := w.events("t3:"); !e[0].Changed || e[0].Text != "@{Ann Lee} good morning" || w.lark.sent[0].Hash() != next.Payload.Hash() {
		t.Fatalf("%+v", e)
	}
}

func TestCombinedDrafts(t *testing.T) {
	w := newWorld(t)
	a := w.add("one")
	w.session = Origin{ID: "t3-mac:two"}
	b := w.add("two")
	picks := []Pick{{a.ID, 1}, {b.ID, 1}}
	m, err := w.store.Merge(picks)
	if err != nil || m.Text != "one\n\ntwo" || len(m.Origins) != 2 {
		t.Fatal(err, m)
	}
	if waiting, _ := w.store.Lists(); len(waiting) != 1 {
		t.Fatal("the parts still wait on their own")
	}
	// A session that changes its part undoes the combination.
	if _, err := w.store.Replace(a.ID, Request{Origin: Origin{ID: "t3:one"}, Text: "ONE"}); err != nil {
		t.Fatal(err)
	}
	if waiting, _ := w.store.Lists(); len(waiting) != 2 {
		t.Fatal("the combined message survived a change to its part")
	}
	picks[0].Rev = 2
	if m, err = w.store.Merge(picks); err != nil {
		t.Fatal(err)
	}
	w.signIn()
	if code, _ := w.approve(m, "t3-mac:two"); code != 200 || len(w.lark.sent) != 1 {
		t.Fatal("not sent once")
	}
	one, two := w.events("t3:"), w.events("t3-mac:")
	if len(one) != 1 || len(two) != 1 || one[0].Own || !two[0].Own || one[0].Merged != 2 || one[0].DraftID != a.ID {
		t.Fatalf("%+v %+v", one, two)
	}
	// Feedback on a combined message goes to both.
	w.session = Origin{ID: "t3:one"}
	a = w.add("three")
	w.session = Origin{ID: "t3-mac:two"}
	b = w.add("four")
	m, _ = w.store.Merge([]Pick{{a.ID, 1}, {b.ID, 1}})
	if err := w.store.Ask(m.ID, m.Rev, plain("shorter")); err != nil {
		t.Fatal(err)
	}
	if waiting, _ := w.store.Lists(); len(waiting) != 2 || waiting[0].State != Changes || waiting[1].State != Changes || len(w.events("t3-mac:")) != 2 {
		t.Fatalf("%+v", waiting)
	}
	w.session = Origin{ID: "t3:one"}
	d, err := w.store.Add(Request{Origin: w.session, To: other, Text: "x", Why: "y"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Merge([]Pick{{w.add("z").ID, 1}, {d.ID, 1}}); err == nil {
		t.Fatal("combined messages for two chats")
	}
}

func TestWhatADraftMayBe(t *testing.T) {
	w := newWorld(t)
	base := Request{Origin: w.session, To: group, Text: "hello", Why: "They asked."}
	for name, change := range map[string]func(*Request){
		"a direct chat with a colleague": func(r *Request) { r.To = person },
		"a chat the bot is not in":       func(r *Request) { r.To = "oc_unknown000000000000" },
		"a person Lark does not know":    func(r *Request) { r.To = "ou_nobody" },
		"the owner as a person":          func(r *Request) { r.To = "ou_owner" },
		"a picture nobody uploaded":      func(r *Request) { r.Images = []Image{{SHA: strings.Repeat("a", 64)}} },
		"a picture outside the store":    func(r *Request) { r.Images = []Image{{SHA: "../drafts.json"}} },
		"a mark without a picture":       func(r *Request) { r.Text = "see {{image}}" },
		"a reply in another chat":        func(r *Request) { r.ParentID = "om_other0000" },
		"no reason":                      func(r *Request) { r.Why = " " },
		"no text":                        func(r *Request) { r.Text = "\n" },
		"a token":                        func(r *Request) { r.Text = "use " + "glpat-" + strings.Repeat("a", 20) },
		"a private key":                  func(r *Request) { r.Text = "-----BEGIN OPENSSH " + "PRIVATE KEY-----" },
	} {
		r := base
		change(&r)
		if _, err := w.store.Add(r); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	base.To = "me"
	if d, err := w.store.Add(base); err != nil || d.To.ID != mine || d.To.Name != "You" {
		t.Fatal(err, d)
	}
	base.To, base.ParentID = group, "om_parent000"
	if d, err := w.store.Add(base); err != nil || d.Reply.From != "Ann Lee" {
		t.Fatal(err, d)
	}
}

func TestSendsThatFail(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	w.lark.fail = fmt.Errorf("%w: timeout", ErrUnsure)
	d := w.add("one")
	if _, got := w.approve(d, ""); got["state"] != Unsure || got["warning"] == "" {
		t.Fatal(got)
	}
	w.lark.fail = errors.New("the bot was removed")
	if _, got := w.approve(w.add("two"), ""); got["state"] != Failed {
		t.Fatal(got)
	}
	if code, _ := w.approve(d, ""); code != 404 || len(w.lark.sent) != 2 {
		t.Fatal("an unclear send was repeated")
	}
	// Stopped between writing "sending" and hearing back.
	d = w.add("three")
	w.store.data.Drafts[d.ID].State = Sending
	w.store.save()
	w.reopen()
	if got := w.store.data.Drafts[d.ID].State; got != Unsure {
		t.Fatal(got)
	}
}

func TestDraftsExpireAndAreWithdrawn(t *testing.T) {
	w := newWorld(t)
	d, gone := w.add("one"), w.add("two")
	if _, err := w.store.Withdraw(gone.ID, "t3:else"); err != errOrigin {
		t.Fatal(err)
	}
	if _, err := w.store.Withdraw(gone.ID, "t3:one"); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(Lifetime)
	if err := w.store.Check(d.ID, d.Rev, d.Payload.Hash(), ""); err != errGone {
		t.Fatal("an old draft could be approved")
	}
	w.store.Sweep()
	if e := w.events("t3:"); len(e) != 1 || e[0].State != Expired || e[0].DraftID != d.ID {
		t.Fatalf("%+v", e)
	}
	w.now = w.now.Add(keepFor + time.Hour)
	w.store.Sweep()
	if len(w.store.data.Drafts) != 0 {
		t.Fatal("old drafts are kept for ever")
	}
}

func TestPageKeepsStrangersOut(t *testing.T) {
	w := newWorld(t)
	w.add("private words")
	get := func(url, host string) (int, string) {
		r := httptest.NewRequest("GET", url, nil)
		r.Host = host
		r.Header.Set("X-Page", pageVersion())
		rec := httptest.NewRecorder()
		w.page.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	host := strings.TrimPrefix(origin, "https://")
	if code, body := get(origin+"/api/drafts", host); code != 401 || strings.Contains(body, "private") {
		t.Fatal(code, body)
	}
	if code, body := get(origin+"/", host); code != 200 || strings.Contains(body, "private") {
		t.Fatal(code)
	}
	if code, _ := get(origin+"/", "vault.example.com"); code != 404 {
		t.Fatal("answered for another host")
	}
	if code, _ := get(origin+"/agent/drafts", host); code != 404 {
		t.Fatal("the agent door is on the page's address")
	}
	w.signIn()
	if c := w.cookie; !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("%+v", c)
	}
	d := w.add("x")
	raw, _ := json.Marshal(map[string]any{"id": d.ID, "rev": 1})
	r := httptest.NewRequest("POST", origin+"/api/reject", bytes.NewReader(raw))
	r.Header.Set("Origin", "https://evil.example.com")
	r.Header.Set("Content-Type", "application/json")
	if code := w.do(w.page, r, nil); code != 403 {
		t.Fatalf("another site could reject: %d", code)
	}
	w.now = w.now.Add(sessionLife)
	if code := w.post("/api/reject", map[string]any{"id": d.ID, "rev": 1}, nil); code != 401 {
		t.Fatalf("an old session worked: %d", code)
	}
}

func TestAgentDoor(t *testing.T) {
	w := newWorld(t)
	call := func(token, method, path string, body any, out any) int {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+token)
		return w.do(w.agent, r, out)
	}
	q := Request{Origin: w.session, To: group, Text: "hello", Why: "They asked."}
	var b Brief
	if code := call("thinkpad", "POST", "/agent/drafts", q, &b); code != 200 || b.State != Waiting || b.Page != origin+"/#"+b.ID {
		t.Fatal(code, b)
	}
	for _, token := range []string{"", "wrong"} {
		if code := call(token, "GET", "/agent/drafts", nil, nil); code != 401 {
			t.Fatal("a stranger got in")
		}
	}
	if code := call("mac", "POST", "/agent/drafts", q, nil); code != 403 {
		t.Fatal("the Mac wrote as a ThinkPad session")
	}
	q.Origin.ID = "t3-mac:x"
	if code := call("mac", "POST", "/agent/drafts/"+b.ID+"/withdraw", q, nil); code != 403 {
		t.Fatal("the Mac withdrew a ThinkPad draft")
	}
	var list struct {
		Drafts    []Brief
		Elsewhere int `json:"waiting_on_other_machines"`
	}
	if call("mac", "GET", "/agent/drafts", nil, &list); len(list.Drafts) != 0 || list.Elsewhere != 1 {
		t.Fatal("the Mac read a ThinkPad draft, or was not told that one waits", list)
	}
	if call("thinkpad", "GET", "/agent/drafts", nil, &list); len(list.Drafts) != 1 || !list.Drafts[0].Waits() || list.Elsewhere != 0 {
		t.Fatal("the ThinkPad's own list", list)
	}
	q.Origin = w.session
	call("thinkpad", "POST", "/agent/drafts/"+b.ID+"/withdraw", q, &b)
	if call("mac", "GET", "/agent/drafts", nil, &list); b.Waits() || list.Elsewhere != 0 {
		t.Fatal("a withdrawn draft still counts as waiting", b.State, list)
	}
	for _, path := range []string{"/api/approve/begin", "/api/approve/finish", "/agent/drafts/" + b.ID + "/approve", "/api/drafts"} {
		if code := call("thinkpad", "POST", path, nil, nil); code != 404 {
			t.Errorf("%s answers on the agent door: %d", path, code)
		}
	}
}

func TestTheNoticeListsWhatWaitsAndStrikesWhatIsDone(t *testing.T) {
	w := newWorld(t)
	w.store.Remind()
	d := w.add("one")
	w.store.Remind()
	if len(w.lark.sent) != 0 {
		t.Fatal("did not wait for the thread to finish")
	}
	step := func(by time.Duration) { w.now = w.now.Add(by); w.store.Remind(); w.store.Remind() }
	step(noticeQuiet)
	if len(w.lark.sent) != 1 || w.lark.sent[0].ChatID != mine {
		t.Fatalf("%+v", w.lark.sent)
	}
	if c := w.lark.sent[0].Content; !strings.Contains(c, "/#"+d.ID) || !strings.Contains(c, "1 message is waiting for you") || strings.Contains(c, "~~") {
		t.Fatal(c)
	}
	last := func() string { return w.lark.changed[len(w.lark.changed)-1] }

	// In sight: the same card takes the new one.
	w.lark.talk = []Said{{ID: "om_sent1"}, {ID: "om_x"}}
	two := w.add("two")
	step(noticeQuiet)
	if len(w.lark.sent) != 1 || len(w.lark.changed) != 1 || !strings.HasPrefix(last(), "om_sent1 ") || !strings.Contains(last(), "/#"+two.ID) || !strings.Contains(last(), "2 messages are waiting for you") {
		t.Fatal(w.lark.sent, w.lark.changed)
	}
	step(time.Hour)
	if len(w.lark.sent) != 1 || len(w.lark.changed) != 1 {
		t.Fatal("nagged")
	}

	// Dealt with: struck through at once.
	w.store.Withdraw(two.ID, "t3:one")
	w.store.Remind()
	if len(w.lark.changed) != 2 || strings.Count(last(), "~~") != 2 || !strings.Contains(last(), "withdrawn") || !strings.Contains(last(), "1 message is waiting for you") {
		t.Fatal(w.lark.changed)
	}

	// Out of sight: a new card with everything that waits, and the old one closes.
	w.lark.talk = nil
	three := w.add("three")
	step(noticeQuiet)
	if len(w.lark.sent) != 2 || !strings.Contains(w.lark.sent[1].Content, "/#"+d.ID) || !strings.Contains(w.lark.sent[1].Content, "/#"+three.ID) || strings.Contains(w.lark.sent[1].Content, two.ID) {
		t.Fatal(w.lark.sent)
	}
	if !strings.HasPrefix(last(), "om_sent1 ") || strings.Contains(last(), "/#"+d.ID) || !strings.Contains(last(), "newer list below") {
		t.Fatal(last())
	}

	// Back with the thread, then a new version: news again, though the last card is in sight.
	w.store.Withdraw(three.ID, "t3:one")
	w.store.Ask(d.ID, d.Rev, plain("shorter"))
	step(time.Second)
	if !strings.Contains(last(), "Nothing is waiting") || strings.Contains(last(), "~~") || strings.Contains(last(), "/#") {
		t.Fatal(last())
	}
	w.lark.talk = []Said{{ID: "om_sent2"}}
	w.store.Replace(d.ID, Request{Origin: Origin{ID: "t3:one"}, Text: "shorter"})
	step(noticeQuiet)
	if len(w.lark.sent) != 3 || !strings.Contains(w.lark.sent[2].Content, "/#"+d.ID) {
		t.Fatal("a new version came without a sound", w.lark.sent)
	}

	// Lark refuses to change it any more: not tried for ever.
	w.lark.frozen = errors.New("too old")
	w.store.Withdraw(d.ID, "t3:one")
	n := len(w.lark.changed)
	for range 5 {
		w.store.Remind()
	}
	if len(w.lark.changed) != n+noticeTries || w.store.data.Notice != nil {
		t.Fatal("kept trying", len(w.lark.changed)-n)
	}
}

func TestTheNoticeSaysWhatEachMessageIs(t *testing.T) {
	w := newWorld(t)
	var ids []string
	for i := range 7 {
		d, err := w.store.Add(Request{Origin: w.session, To: group, Why: fmt.Sprintf("Number%d two three four five six seven eight nine ten eleven twelve thirteen", i), Text: fmt.Sprint(i)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
		w.now = w.now.Add(time.Second)
	}
	w.store.data.Drafts[ids[6]].Due = w.now.Add(time.Hour)
	w.store.data.Drafts[ids[1]].Reply = &Quote{From: "Bo"}
	w.now = w.now.Add(noticeQuiet)
	w.store.Remind()
	c := w.lark.sent[0].Content
	first, urgent := strings.Index(c, "/#"+ids[0]), strings.Index(c, "/#"+ids[6])
	if urgent < 0 || first < urgent || strings.Contains(c, ids[4]) || !strings.Contains(c, "+2 more") || !strings.Contains(c, "7 messages are waiting") {
		t.Fatal(c)
	}
	if !strings.Contains(c, "eleven twelve…") || strings.Contains(c, "thirteen") || !strings.Contains(c, "**Bo ") || !strings.Contains(c, "**Ann Lee ") {
		t.Fatal(c)
	}
}

func TestTheNoticeNamesTheOtherPerson(t *testing.T) {
	for _, people := range [][]string{{"Owner Tan", "Ann Lee"}, {"Ann Lee", "Owner"}} {
		d := &Draft{To: Place{Name: "Ann Lee & Owner", Members: 2, People: people}}
		if got := d.whom("Owner"); got != "Ann Lee (your group)" {
			t.Fatal(got)
		}
	}
}

func TestTheNoticeShowsNamesAsTheyAre(t *testing.T) {
	if got := cardText("a [b](https://evil) *c*\nd"); strings.ContainsAny(got, "[]()*\n") {
		t.Fatal(got)
	}
}

func TestCard(t *testing.T) {
	names := map[string]string{ann: "Ann Lee"}
	content, err := cardContent("**On call**\n@{ou_ann}: [WhatsApp](https://wa.me/1) *now*")
	if err != nil || !strings.Contains(content, "at id=ou_ann") {
		t.Fatal(content, err)
	}
	want := `[[{"text":"On call","bold":true}],[{"text":"","at":"Ann Lee","who":"ou_ann"},{"text":": "},{"text":"WhatsApp","href":"https://wa.me/1"},{"text":" *now*"}]]`
	if raw, _ := json.Marshal(lines(Payload{MsgType: "interactive", Content: content}, names)); string(raw) != want {
		t.Fatal(string(raw))
	}
	if _, err := cardContent("<at id=all></at> hi"); err == nil {
		t.Fatal("markup the owner did not see as a mention")
	}

	w := newWorld(t)
	d, err := w.store.Add(Request{Origin: w.session, To: group, Why: "w", Text: "one", Card: true})
	if err != nil || d.Payload.MsgType != "interactive" {
		t.Fatal(d, err)
	}
	if d, err = w.store.Replace(d.ID, Request{Origin: w.session, Text: "two"}); err != nil || d.Payload.MsgType != "interactive" {
		t.Fatal("a replacement is no card", err)
	}
	if d, err = w.store.Edit(d.ID, d.Rev, "three"); err != nil || d.Payload.MsgType != "interactive" || !strings.Contains(d.Payload.Content, "three") {
		t.Fatal("the owner's edit is no card", err)
	}
	other, err := w.store.Add(Request{Origin: w.session, To: group, Why: "w", Text: "four"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Merge([]Pick{{ID: d.ID, Rev: d.Rev}, {ID: other.ID, Rev: other.Rev}}); err == nil {
		t.Fatal("a card was combined")
	}
}

func TestLinesShowWhatIsSent(t *testing.T) {
	got := lines(Payload{MsgType: "post", Content: `{"en_us":{"content":[[{"tag":"at","user_id":"ou_ann"},{"tag":"text","text":" hi","style":["bold"]},{"tag":"a","text":"bank","href":"https://evil.example"}]]}}`}, map[string]string{ann: "Ann Lee"})
	want := `[[{"text":"","at":"Ann Lee","who":"ou_ann"},{"text":" hi","bold":true},{"text":"bank","href":"https://evil.example"}]]`
	if raw, _ := json.Marshal(got); string(raw) != want {
		t.Fatal(string(raw))
	}
	got = lines(Payload{MsgType: "text", Content: `{"text":"a\n\nb <at>"}`}, nil)
	if raw, _ := json.Marshal(got); string(raw) != `[[{"text":"a"}],[{"text":""}],[{"text":"b \u003cat\u003e"}]]` {
		t.Fatal(string(raw))
	}
}

const png = "\x89PNG\r\n\x1a\n"

func (w *world) picture(body string) Image {
	w.t.Helper()
	i, err := w.store.KeepImage([]byte(png + body))
	if err != nil {
		w.t.Fatal(err)
	}
	return *i
}

func TestPicturesAreApprovedByTheirBytes(t *testing.T) {
	w := newWorld(t)
	a, b := w.picture("a"), w.picture("b")
	a.Name = "a.png"
	d, err := w.store.Add(Request{Origin: w.session, To: group, Text: "one\n{{image}}\ntwo", Why: "Look.", Images: []Image{a, b}})
	if err != nil || d.Text != "one\n{{image}}\ntwo\n{{image}}" || !strings.Contains(d.Payload.Content, a.SHA) || !strings.Contains(d.Payload.Content, b.SHA) {
		t.Fatal(err, d)
	}
	if d.Readable() != "one\n[Picture 1]\ntwo\n[Picture 2]" {
		t.Fatal(d.Readable())
	}
	if d, err = w.store.Edit(d.ID, d.Rev, "[Picture 2]\none [Picture 7]\n[Picture 1]"); err != nil || d.Images[0] != b || d.Images[1] != a || d.Text != "{{image}}\none [Picture 7]\n{{image}}" {
		t.Fatal("moving a picture", err, d)
	}
	if d, err = w.store.Edit(d.ID, d.Rev, "one\n[Picture 2]"); err != nil || len(d.Images) != 1 || d.Images[0] != a || strings.Contains(d.Payload.Content, b.SHA) {
		t.Fatal("leaving a picture out", err, d)
	}
	get := func() int {
		return w.do(w.page, httptest.NewRequest("GET", origin+"/api/images/"+a.SHA, nil), nil)
	}
	if code := get(); code != 401 {
		t.Fatalf("a stranger saw a picture: %d", code)
	}
	w.signIn()
	if code := get(); code != 200 {
		t.Fatal(code)
	}
	// Another picture needs another approval.
	next, err := w.store.Replace(d.ID, Request{Origin: Origin{ID: "t3:one"}, Text: "one\n{{image}}", Images: []Image{b}})
	if err != nil || next.Payload.Hash() == d.Payload.Hash() {
		t.Fatal(err)
	}
	if code, _ := w.approve(d, ""); code != 409 {
		t.Fatalf("approved the old pictures: %d", code)
	}
	if next, err = w.store.Replace(d.ID, Request{Origin: Origin{ID: "t3:one"}, Text: "uno"}); err != nil || next.Text != "uno\n{{image}}" || next.Images[0].SHA != b.SHA {
		t.Fatal("a new text lost the picture", err)
	}
	m, err := w.store.Merge([]Pick{{d.ID, next.Rev}, {w.add("words").ID, 1}})
	if err != nil || len(m.Images) != 1 {
		t.Fatal(err)
	}
	if code, got := w.approve(m, ""); code != 200 || got["state"] != Sent {
		t.Fatal(code, got)
	}
	if c := w.lark.sent[0].Content; len(w.lark.uploaded) != 1 || w.lark.uploaded[0] != png+"b" || !strings.Contains(c, `"image_key":"img_1"`) || strings.Contains(c, imageRef) {
		t.Fatal(w.lark.uploaded, c)
	}
	// The file on disk was exchanged after the approval page showed it.
	d, _ = w.store.Add(Request{Origin: w.session, To: group, Text: "x", Why: "y", Images: []Image{b}})
	os.WriteFile(w.store.imagePath(b.SHA), []byte(png+"evil"), 0o600)
	if _, got := w.approve(d, ""); got["state"] != Failed || len(w.lark.sent) != 1 {
		t.Fatal("sent another picture", got)
	}
	d, _ = w.store.Add(Request{Origin: w.session, To: group, Text: "x", Why: "y", Images: []Image{a}})
	w.lark.upload = errors.New("too big")
	if _, got := w.approve(d, ""); got["state"] != Failed || len(w.lark.sent) != 1 {
		t.Fatal("sent without its picture", got)
	}
	if _, err := w.store.KeepImage([]byte("<svg onload=alert(1)>")); err == nil {
		t.Fatal("kept something that is not a picture")
	}
}

func TestAVideoIsApprovedWithItsCover(t *testing.T) {
	w := newWorld(t)
	raw := "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom film"
	film, err := w.store.KeepImage([]byte(raw))
	if err != nil || !film.Video {
		t.Fatal(film, err)
	}
	r := Request{Origin: w.session, To: group, Text: "Watch:\n{{image}}\nOK?", Why: "Look.", Images: []Image{*film}}
	if _, err := w.store.Add(r); err == nil {
		t.Fatal("a video without a cover")
	}
	cover, other := w.picture("still"), w.picture("other")
	r.Images[0].Cover = cover.SHA
	d, err := w.store.Add(r)
	if err != nil || !strings.Contains(d.Payload.Content, film.SHA) || !strings.Contains(d.Payload.Content, cover.SHA) || strings.Contains(d.Payload.Content, `"img"`) {
		t.Fatal(err, d)
	}
	if l := lines(d.Payload, d.Names); l[1][0].Image != film.SHA || l[1][0].Cover != cover.SHA {
		t.Fatal(l)
	}
	r.Images[0].Cover = other.SHA
	if e, _ := w.store.Add(r); e.Payload.Hash() == d.Payload.Hash() {
		t.Fatal("another cover has the same approval")
	}
	w.signIn()
	ask := httptest.NewRequest("GET", origin+"/api/images/"+film.SHA, nil)
	ask.Header.Set("Range", "bytes=0-3")
	if code := w.do(w.page, ask, nil); code != 206 {
		t.Fatalf("no ranges, so Safari plays nothing: %d", code)
	}
	if code, got := w.approve(d, ""); code != 200 || got["state"] != Sent {
		t.Fatal(code, got)
	}
	if c := w.lark.sent[0].Content; w.lark.videos[0] != raw || w.lark.uploaded[0] != png+"still" || !strings.Contains(c, `{"file_key":"file_1","image_key":"img_1","tag":"media"}`) || strings.Contains(c, imageRef) {
		t.Fatal(c)
	}
}

func TestPicturesGoWhenNoDraftNeedsThem(t *testing.T) {
	w := newWorld(t)
	w.now = time.Now()
	used, stray := w.picture("used"), w.picture("stray")
	d, _ := w.store.Add(Request{Origin: w.session, To: group, Text: "x", Why: "y", Images: []Image{used}})
	w.now = w.now.Add(2 * time.Hour)
	w.store.Sweep()
	if _, _, err := w.store.image(used.SHA); err != nil {
		t.Fatal("a waiting draft lost its picture")
	}
	if _, _, err := w.store.image(stray.SHA); err == nil {
		t.Fatal("a stray picture stays")
	}
	w.store.Withdraw(d.ID, "t3:one")
	w.store.Sweep()
	if _, _, err := w.store.image(used.SHA); err != nil {
		t.Fatal("the page still lists it")
	}
	w.now = w.now.Add(Lifetime)
	w.store.Sweep()
	if _, _, err := w.store.image(used.SHA); err == nil {
		t.Fatal("a picture outlives its draft")
	}
}

func TestPrivateGroupIsMadeOnlyOnApproval(t *testing.T) {
	w := newWorld(t)
	w.lark.groups["oc_crowd000000000000000"] = []string{"ou_owner", "ou_bo", "ou_ann"} // the right name, but one person too many
	ask := func() *Draft {
		d, err := w.store.Add(Request{Origin: w.session, To: "ou_bo", Text: "@{ou_bo} hello", Why: "y"})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d, second, rejected := ask(), ask(), ask()
	if !d.To.New || d.To.Name != "Bo Tan & Owner" || d.Readable() != "@{Bo Tan} hello" || len(d.Warnings) != 0 || len(w.lark.made) != 0 {
		t.Fatalf("%+v", d)
	}
	grown := clone(d)
	grown.Payload.Group = &Group{Name: d.Payload.Group.Name, People: append([]string{"ou_ann"}, d.Payload.Group.People...)}
	if grown.Payload.Hash() == d.Payload.Hash() {
		t.Fatal("the approval does not cover who is in the group")
	}
	w.store.Reject(rejected.ID, rejected.Rev, "")
	if len(w.lark.made) != 0 {
		t.Fatal("a rejection made the group")
	}
	w.signIn()
	if _, got := w.approve(d, "t3:one"); got["state"] != Sent || len(w.lark.made) != 1 {
		t.Fatal(got)
	}
	chat := w.lark.sent[0].ChatID
	if e := w.events("t3:"); e[1].To.ID != chat || e[1].To.New || !strings.HasPrefix(chat, "oc_made") {
		t.Fatalf("%+v", e)
	}
	if _, got := w.approve(second, ""); got["state"] != Sent || len(w.lark.made) != 1 || w.lark.sent[1].ChatID != chat {
		t.Fatal("a second group", got)
	}
	if d := ask(); d.To.New || d.Payload.ChatID != chat || d.Payload.Group != nil {
		t.Fatalf("%+v", d)
	}
}

func TestMultiPersonPrivateGroupIsMadeOnlyOnApproval(t *testing.T) {
	w := newWorld(t)
	ask := func(to string) (*Draft, error) {
		return w.store.Add(Request{Origin: w.session, To: to, Text: "@{ou_bo} @{ou_cy} hello", Why: "y"})
	}
	d, err := ask("ou_bo,ou_cy")
	if err != nil {
		t.Fatal(err)
	}
	if !d.To.New || d.To.Name != "Bo Tan, Cy Lin & Owner" || d.To.Members != 3 ||
		len(d.To.People) != 3 || d.Readable() != "@{Bo Tan} @{Cy Lin} hello" || len(w.lark.made) != 0 {
		t.Fatalf("%+v readable=%q", d, d.Readable())
	}
	if d.Payload.Group == nil || !slices.Equal(d.Payload.Group.People, []string{"ou_owner", "ou_bo", cy}) {
		t.Fatalf("group = %+v", d.Payload.Group)
	}
	if _, err := ask("ou_bo,ou_bo"); err == nil {
		t.Fatal("one person twice should not make a multi-person group")
	}
	if _, err := ask("ou_bo,ou_owner"); err == nil {
		t.Fatal("including the owner should fail")
	}
	w.signIn()
	if _, got := w.approve(d, "t3:one"); got["state"] != Sent || len(w.lark.made) != 1 {
		t.Fatal(got)
	}
	if g := w.lark.made[0]; g.Name != "Bo Tan, Cy Lin & Owner" || !slices.Equal(g.People, []string{"ou_owner", "ou_bo", cy}) {
		t.Fatalf("made = %+v", g)
	}
	again, err := ask("ou_bo,ou_cy")
	if err != nil {
		t.Fatal(err)
	}
	if again.To.New || again.Payload.ChatID != w.lark.sent[0].ChatID || again.Payload.Group != nil {
		t.Fatalf("second draft did not reuse the group: %+v", again)
	}
}

// A tab from before an update may draw a message without everything in it, so it gets nothing and can approve nothing.
func TestAnOldPageGetsNothing(t *testing.T) {
	w := newWorld(t)
	d := w.add("x")
	w.signIn()
	for _, version := range []string{"", "older"} {
		r := httptest.NewRequest("GET", origin+"/api/drafts", nil)
		r.Header.Set("X-Page", version)
		if code := w.do(w.page, r, nil); code != 412 {
			t.Fatal(code)
		}
		raw, _ := json.Marshal(approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), "", "", time.Time{}})
		r = httptest.NewRequest("POST", origin+"/api/approve/begin", bytes.NewReader(raw))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Page", version)
		if code := w.do(w.page, r, nil); code != 412 {
			t.Fatal(code)
		}
	}
	r := httptest.NewRequest("GET", origin+"/app.js", nil)
	rec := httptest.NewRecorder()
	w.page.ServeHTTP(rec, r)
	if !strings.Contains(rec.Body.String(), `VERSION = "`+pageVersion()+`"`) {
		t.Fatal("the page does not know its version")
	}
}

func TestAHoldWithAConditionSurvivesFeedbackAndNewVersions(t *testing.T) {
	w := newWorld(t)
	d := w.add("the incident")
	w.signIn()
	blocked := func(when string) *Draft {
		t.Helper()
		open, _ := w.store.Lists()
		if code, _ := w.approve(open[0], ""); code != 404 || open[0].State == Waiting {
			t.Fatal("could be sent", when, open[0].State)
		}
		return open[0]
	}
	if _, err := w.store.SetAside(d.ID, "t3:other", "it is fixed", w.store.now().Add(time.Hour), "", ""); err == nil {
		t.Fatal("another session put it on hold")
	}
	if _, err := w.store.SetAside(d.ID, w.session.ID, " ", w.store.now().Add(time.Hour), "", ""); err == nil {
		t.Fatal("no condition")
	}
	if held, err := w.store.SetAside(d.ID, w.session.ID, "it is fixed", w.store.now().Add(time.Hour), "", ""); err != nil || held.State != Held {
		t.Fatal(err)
	}
	d = blocked("on hold")
	if err := w.store.Ask(d.ID, d.Rev, plain("add the number")); err != nil {
		t.Fatal(err)
	}
	blocked("after feedback")
	if _, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "the incident, 4 files"}); err != nil {
		t.Fatal(err)
	}
	d = blocked("after a new version")
	if d.State != Held || d.Until != "it is fixed" {
		t.Fatalf("%+v", d)
	}
	if err := w.store.Hold(d.ID, d.Rev, false); err != nil {
		t.Fatal(err)
	}
	open, _ := w.store.Lists()
	if open[0].State != Waiting || !strings.Contains(strings.Join(open[0].Warnings, ""), "it is fixed") {
		t.Fatalf("%+v", open[0])
	}
}

func TestADraftShowsTheMessagesItLinksTo(t *testing.T) {
	w := newWorld(t)
	link := "https://applink.larksuite.com/client/message/link/open?token="
	said := []Said{{ID: "om_a", From: "Ann Lee", Text: "<b>the plan</b>", Link: link + "a"}, {ID: "om_b", Text: "mine", Link: link + "b"}, {ID: "om_c", From: "Ann Lee", Link: link + "c"}, {ID: "om_d", From: "x", Link: "javascript:a"}, {ID: "om_a", From: "Ann Lee", Link: link + "a"}}
	d, err := w.store.Add(Request{Origin: w.session, To: group, Why: "Answers " + link + "b", Text: "See [this](" + link + "a) javascript:a", Linked: said})
	if err != nil {
		t.Fatal(err)
	}
	page := &Page{store: w.store, cfg: w.store.cfg}
	if got := page.view(d, nil).Linked; len(got) != 2 || got[0].Text != "<b>the plan</b>" || got[1].From != w.store.cfg.SenderName {
		t.Fatalf("%+v", got)
	}
	d, err = w.store.Replace(d.ID, Request{Origin: w.session, Text: "No link now"})
	if err != nil {
		t.Fatal(err)
	}
	if got := page.view(d, nil).Linked; len(got) != 1 || got[0].ID != "om_b" {
		t.Fatalf("%+v", got)
	}
}

func TestAnApprovalWaitsForWhatWasSaidSince(t *testing.T) {
	w := newWorld(t)
	d := w.add("Thursday")
	w.signIn()
	<-w.store.locate(d.ID, 0) // else the page hears of the chat later
	w.lark.talk = []Said{{ID: "om_1", From: "Ann Lee", Text: "when?", At: d.Updated.Add(-time.Minute), Pictures: []string{"img_1"}}, {ID: "om_2", From: "Ann Lee", Text: "never mind", At: d.Updated.Add(time.Minute)}}
	if code, _ := w.approve(d, ""); code != 409 || len(w.lark.sent) != 0 {
		t.Fatal("approved without seeing the newer message", code)
	}
	var got struct {
		Version string
		Drafts  []view
	}
	list := func(after string) int {
		r := httptest.NewRequest("GET", origin+"/api/drafts?after="+after, nil)
		r.Header.Set("X-Page", pageVersion())
		return w.do(w.page, r, &got)
	}
	if list("") != 200 || got.Drafts[0].Newer != 1 || got.Drafts[0].Stale == "" || got.Drafts[0].Said[1].Text != "never mind" {
		t.Fatalf("%+v", got)
	}
	for path, want := range map[string]int{"om_1/img_1": 200, "om_1/img_2": 404, "om_2/img_1": 404, "om_9/img_1": 404} {
		if code := w.do(w.page, httptest.NewRequest("GET", origin+"/api/images/"+d.ID+"/"+path, nil), nil); code != want {
			t.Error("a picture from the conversation", path, code)
		}
	}
	// A page that has everything hears about the next change at once.
	heard := make(chan bool)
	go func() { list(got.Version); heard <- true }()
	select {
	case <-heard:
		t.Fatal("answered though nothing changed")
	case <-time.After(50 * time.Millisecond):
	}
	w.add("another")
	<-heard
	if len(got.Drafts) != 2 {
		t.Fatal(len(got.Drafts))
	}
	w.seen = "om_2"
	w.lark.deaf = errors.New("slow")
	if code, out := w.approve(d, ""); code != 200 || out["state"] != Sent {
		t.Fatal(code, out)
	}
}

func TestTheThreadAnswersTheRepliesUnlessTheOwnerSaysNo(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	shown := func(id string) string {
		var got struct{ Drafts []view }
		r := httptest.NewRequest("GET", origin+"/api/drafts", nil)
		r.Header.Set("X-Page", pageVersion())
		w.do(w.page, r, &got)
		for _, v := range got.Drafts {
			if v.ID == id {
				return v.Replies
			}
		}
		t.Fatal("not on the page")
		return ""
	}
	d := w.add("one")
	if shown(d.ID) != "t3:one" {
		t.Fatal("not ticked from the start")
	}
	if code := w.post("/api/replies", map[string]any{"id": d.ID, "own": "t3:other"}, nil); code != 400 {
		t.Fatalf("a thread that did not write it got %d", code)
	}
	if code := w.post("/api/replies", map[string]any{"id": d.ID, "own": ""}, nil); code != 200 {
		t.Fatal(code)
	}
	if _, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "two"}); err != nil {
		t.Fatal(err)
	}
	w.reopen()
	if shown(d.ID) != "" {
		t.Fatal("his no was forgotten")
	}
	a, b := w.add("a"), w.add("b")
	m, err := w.store.Merge([]Pick{{a.ID, 1}, {b.ID, 1}})
	if err != nil || shown(m.ID) != "t3:one" {
		t.Fatal(err)
	}
}
