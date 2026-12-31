package drafts

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const newOrigin, newSite = "https://desk.example.org", "desk.example.org"

// born is what a browser answers when asked to make a passkey.
func born(t *testing.T, k softKey, challenge, site, at string) created {
	t.Helper()
	client, _ := json.Marshal(map[string]string{"type": "webauthn.create", "challenge": challenge, "origin": at})
	id, _ := b64.DecodeString(k.id)
	hash := sha256.Sum256([]byte(site))
	data := append(hash[:], 0x45, 0, 0, 0, 0)
	data = append(data, make([]byte, 16)...)
	data = append(append(data, 0, byte(len(id))), id...)
	spki, err := x509.MarshalPKIXPublicKey(&k.key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return created{k.id, b64.EncodeToString(client), b64.EncodeToString(data), b64.EncodeToString(spki)}
}

// call asks the page at an address, as its own script would.
func (w *world) call(at, method, path string, body any, out any) *httptest.ResponseRecorder {
	w.t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(method, at+path, strings.NewReader(string(raw)))
	r.Header.Set("Origin", at)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Page", pageVersion())
	if w.cookie != nil {
		r.AddCookie(w.cookie)
	}
	rec := httptest.NewRecorder()
	w.page.ServeHTTP(rec, r)
	for _, c := range rec.Result().Cookies() {
		w.cookie = c
	}
	if out != nil {
		json.Unmarshal(rec.Body.Bytes(), out)
	}
	return rec
}

func TestThePageMovesWhenTheOldPasskeySaysSo(t *testing.T) {
	w := newWorld(t)
	w.cfg.Move = &Address{Origin: newOrigin, RPID: newSite}
	w.reopen()
	d := w.add("hello")
	fresh := newKey(t, "bmV3")

	// Before the move the new address serves the page and nothing else.
	var said map[string]string
	if rec := w.call(newOrigin, "GET", "/api/drafts", nil, &said); rec.Code != 409 || said["move_from"] != origin {
		t.Fatal(rec.Code, said)
	}
	if rec := w.call(newOrigin, "GET", "/", nil, nil); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if rec := w.call(newOrigin, "POST", "/api/enrol/begin", map[string]string{"ticket": "guess"}, nil); rec.Code == 200 {
		t.Fatal("enrolled without a signed-in start")
	}
	if rec := w.call(origin, "POST", "/api/move/begin", struct{}{}, nil); rec.Code != 401 {
		t.Fatal("started without signing in", rec.Code)
	}
	w.signIn()
	var page struct{ Move string }
	if w.call(origin, "GET", "/api/drafts", nil, &page); page.Move != newOrigin {
		t.Fatal(page)
	}
	start := func() (ticket, challenge string) {
		var begun struct{ URL string }
		w.call(origin, "POST", "/api/move/begin", struct{}{}, &begun)
		ticket = strings.TrimPrefix(begun.URL, newOrigin+"/#enrol=")
		var asked struct{ Options struct{ Challenge string } }
		if rec := w.call(newOrigin, "POST", "/api/enrol/begin", map[string]string{"ticket": ticket}, &asked); rec.Code != 200 {
			t.Fatal("enrol", rec.Code, rec.Body)
		}
		return ticket, asked.Options.Challenge
	}
	enrol := func(ticket string, c created) int {
		return w.call(newOrigin, "POST", "/api/enrol/finish", struct {
			Ticket string `json:"ticket"`
			created
		}{ticket, c}, nil).Code
	}
	ticket, challenge := start()
	for name, c := range map[string]created{
		"the old address":   born(t, fresh, challenge, newSite, origin),
		"another site":      born(t, fresh, challenge, rpID, newOrigin),
		"another challenge": born(t, fresh, "AAAA", newSite, newOrigin),
	} {
		if code := enrol(ticket, c); code == 200 {
			t.Error("enrolled with " + name)
		}
	}
	old := w.cookie
	w.cookie = nil // the new address has no cookie of the old one
	if code := enrol(ticket, born(t, fresh, challenge, newSite, newOrigin)); code != 200 {
		t.Fatal("enrol finish", code)
	}
	arrived := w.cookie
	if rec := w.call(newOrigin, "GET", "/api/drafts", nil, nil); rec.Code == 200 {
		t.Fatal("in before the move was signed")
	}
	if code := enrol(ticket, born(t, newKey(t, "dHdv"), challenge, newSite, newOrigin)); code == 200 {
		t.Fatal("a second passkey")
	}

	// Only the old passkey can sign the move.
	w.cookie = old
	sign := func(k softKey) int {
		var q question
		if rec := w.call(origin, "POST", "/api/move/sign", map[string]string{"ticket": ticket}, &q); rec.Code != 200 {
			t.Fatal("sign", rec.Code, rec.Body)
		}
		return w.call(origin, "POST", "/api/move/finish", signed{q.Ticket, k.sign(q.Options.Challenge, rpID, origin, "webauthn.get", 5)}, nil).Code
	}
	if code := sign(fresh); code == 200 || w.store.hasMoved() {
		t.Fatal("the new passkey moved itself", code)
	}
	if code := sign(w.key); code != 200 || !w.store.hasMoved() {
		t.Fatal("move", code)
	}

	// The old address sends readers on and takes nothing.
	check := func() {
		t.Helper()
		if rec := w.call(origin, "GET", "/x?y=1", nil, nil); rec.Code != http.StatusFound || rec.Header().Get("Location") != newOrigin+"/x?y=1" {
			t.Fatal(rec.Code, rec.Header())
		}
		if rec := w.call(origin, "POST", "/api/approve/begin", struct{}{}, nil); rec.Code != 412 {
			t.Fatal("old address still acts", rec.Code)
		}
		w.cookie = arrived
		if rec := w.call(newOrigin, "GET", "/api/drafts", nil, nil); rec.Code != 200 {
			t.Fatal("not signed in after arriving", rec.Code)
		}
		// An old link to the move starts no second one.
		var left struct{ To string }
		if w.call(newOrigin, "GET", "/api/move", nil, &left); left.To != "" {
			t.Fatal("still to move", left.To)
		}
		if rec := w.call(newOrigin, "POST", "/api/move/begin", struct{}{}, nil); rec.Code != 409 {
			t.Fatal("moved twice", rec.Code)
		}
	}
	check()
	w.reopen()
	check()

	// An approval with the new passkey is one a courier can check with the owner it knows.
	var q question
	w.call(newOrigin, "POST", "/api/approve/begin", approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), "", w.seen, w.at}, &q)
	if rec := w.call(newOrigin, "POST", "/api/approve/finish", signed{q.Ticket, fresh.sign(q.Options.Challenge, newSite, newOrigin, "webauthn.get", 5)}, nil); rec.Code != 200 {
		t.Fatal("approve", rec.Code, rec.Body)
	}
	proof := w.store.data.Drafts[d.ID].Proof
	digest := sha256.Sum256([]byte(proof.Statement))
	before := &Owner{origin, rpID, []Key{w.key.public()}}
	after, err := w.store.data.Moved.next(before)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyAssertion(proof.Assertion, after.Keys, after.RPID, after.Origin, digest[:]); err != nil {
		t.Fatal(err)
	}
	// A move nobody of his signed is not followed.
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if _, err := w.store.data.Moved.next(&Owner{origin, rpID, []Key{(softKey{other, w.key.id}).public()}}); err == nil {
		t.Fatal("followed a stranger's move")
	}
	// Without the move in the settings the page is at the old address again.
	w.cfg.Move = nil
	w.reopen()
	w.cookie = nil
	w.signIn()
}
