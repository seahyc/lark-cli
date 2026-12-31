package drafts

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func (w *world) signs(k softKey, challenge string) Assertion {
	return k.sign(challenge, rpID, origin, "webauthn.get", 5)
}

func (w *world) confirm(k softKey, q question) int {
	return w.post("/api/passkeys/confirm", signed{q.Ticket, w.signs(k, q.Options.Challenge)}, nil)
}

// making asks to add k and has the browser make it; the answer is what a working passkey must sign.
func (w *world) making(k softKey, name string) (q question, code int) {
	w.t.Helper()
	var asked struct {
		Ticket  string
		Options struct {
			Challenge          string
			ExcludeCredentials []struct{ ID string }
		}
	}
	if code = w.post("/api/passkeys/add", map[string]string{"name": name}, &asked); code != 200 {
		return q, code
	}
	if len(asked.Options.ExcludeCredentials) == 0 {
		w.t.Fatal("a provider could replace a passkey that works")
	}
	raw, _ := json.Marshal(born(w.t, k, asked.Options.Challenge, rpID, origin))
	body := map[string]any{}
	json.Unmarshal(raw, &body)
	body["ticket"] = asked.Ticket
	return q, w.post("/api/passkeys/made", body, &q)
}

func (w *world) add2(k softKey, name string) {
	w.t.Helper()
	q, code := w.making(k, name)
	if code != 200 {
		w.t.Fatal("made", code)
	}
	if code := w.confirm(w.key, q); code != 200 {
		w.t.Fatal("confirm", code)
	}
}

func (w *world) listed() []listedKey {
	var said struct{ Passkeys []listedKey }
	w.call(origin, "GET", "/api/passkeys", nil, &said)
	return said.Passkeys
}

func TestAPasskeyIsAddedOnlyWithOneThatWorks(t *testing.T) {
	w := newWorld(t)
	second := newKey(t, "c2Vjb25k")
	for _, path := range []string{"/api/passkeys/add", "/api/passkeys/made", "/api/passkeys/remove", "/api/passkeys/confirm"} {
		if code := w.post(path, map[string]string{"name": "x"}, nil); code != 401 {
			t.Error(path, "without signing in:", code)
		}
	}
	w.signIn()
	q, code := w.making(second, "Bitwarden")
	if code != 200 {
		t.Fatal(code)
	}
	// The session and the new passkey itself are not enough.
	if code := w.confirm(second, q); code != 403 || len(w.store.here().Keys) != 1 {
		t.Fatal("the new passkey let itself in", code)
	}
	if code := w.confirm(w.key, q); code != 400 {
		t.Fatal("a ticket worked twice", code)
	}
	q, _ = w.making(second, "Bitwarden")
	if code := w.post("/api/passkeys/confirm", signed{q.Ticket, Assertion{ID: w.key.id}}, nil); code != 403 {
		t.Fatal("added without a signature", code)
	}
	// Neither an approval nor a sign-in question can add one, nor the other way round.
	var login question
	w.post("/api/login/begin", struct{}{}, &login)
	if code := w.confirm(w.key, login); code != 400 {
		t.Fatal("a sign-in ticket added", code)
	}
	d := w.add("hello")
	var approve question
	w.post("/api/approve/begin", approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), "", "", time.Time{}}, &approve)
	if code := w.confirm(w.key, approve); code != 400 || len(w.lark.sent) != 0 {
		t.Fatal("an approval ticket added", code)
	}
	q, _ = w.making(second, "Bitwarden")
	if code := w.post("/api/approve/finish", signed{q.Ticket, w.signs(w.key, q.Options.Challenge)}, nil); code == 200 {
		t.Fatal("a passkey question approved")
	}
	if len(w.store.here().Keys) != 1 || len(w.store.data.Keys) != 0 {
		t.Fatal("something was added")
	}

	w.add2(second, "Bitwarden")
	if l := w.listed(); len(l) != 2 || l[0].Name != "First passkey" || l[1].Name != "Bitwarden" || l[1].Added.IsZero() {
		t.Fatalf("%+v", l)
	}
	if _, code := w.making(second, "again"); code != 403 {
		t.Fatal("the same passkey twice", code)
	}
	// It survives a restart, signs in and approves.
	w.reopen()
	w.cookie = nil
	w.post("/api/login/begin", struct{}{}, &login)
	if rec := w.call(origin, "POST", "/api/login/finish", signed{login.Ticket, w.signs(second, login.Options.Challenge)}, nil); rec.Code != 200 {
		t.Fatal("sign in", rec.Code, rec.Body)
	}
	w.post("/api/approve/begin", approval{Pick{d.ID, d.Rev}, d.Payload.Hash(), "", w.seen, w.at}, &approve)
	if code := w.post("/api/approve/finish", signed{approve.Ticket, w.signs(second, approve.Options.Challenge)}, nil); code != 200 {
		t.Fatal("approve", code)
	}
}

func TestARemovedPasskeyStaysRemoved(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	var q question
	if code := w.post("/api/passkeys/remove", map[string]string{"id": w.key.id}, &q); code != 409 {
		t.Fatal("removed the only passkey", code)
	}
	second := newKey(t, "c2Vjb25k")
	w.add2(second, "Bitwarden")
	added := append([]KeyChange{}, w.store.data.Keys...)
	mine := w.cookie
	w.cookie = nil
	w.signIn() // another device
	other := w.cookie
	w.cookie = mine

	w.post("/api/passkeys/remove", map[string]string{"id": second.id}, &q)
	if code := w.confirm(newKey(t, "eA"), q); code != 403 || len(w.store.here().Keys) != 2 {
		t.Fatal("a stranger removed", code)
	}
	w.post("/api/passkeys/remove", map[string]string{"id": second.id}, &q)
	if code := w.confirm(w.key, q); code != 200 || len(w.store.here().Keys) != 1 {
		t.Fatal("remove", code)
	}
	removed := w.store.data.Keys
	if rec := w.call(origin, "GET", "/api/passkeys", nil, nil); rec.Code != 200 {
		t.Fatal("signed myself out", rec.Code)
	}
	w.cookie = other
	if rec := w.call(origin, "GET", "/api/passkeys", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatal("the other device stayed signed in", rec.Code)
	}
	var login question
	w.post("/api/login/begin", struct{}{}, &login)
	if code := w.post("/api/login/finish", signed{login.Ticket, w.signs(second, login.Options.Challenge)}, nil); code != 403 {
		t.Fatal("a removed passkey signed in", code)
	}

	// The old addition cannot be played again, out of place or after the removal.
	owner := &Owner{origin, rpID, w.cfg.Keys}
	for name, chain := range map[string][]KeyChange{
		"played again":      append(append([]KeyChange{}, removed...), added[0]),
		"without its start": removed[1:],
		"twice":             {added[0], added[0]},
		"an altered name":   {{Statement: added[0].Statement + " ", Assertion: added[0].Assertion}},
	} {
		if _, err := owner.with(chain); err == nil {
			t.Error("held: " + name)
		}
	}
	if _, err := (&Owner{origin, rpID, []Key{second.public()}}).with(added); err == nil {
		t.Error("held for another owner")
	}

	// A courier that heard of the removal keeps it when the service leaves it out.
	kept := owner.Newer(nil, removed)
	for name, offered := range map[string][]KeyChange{"the shorter one": added, "nothing": nil, "rubbish": {{Statement: "{}"}}} {
		if got := owner.Newer(kept, offered); len(got) != 2 {
			t.Error("forgot the removal when offered " + name)
		}
	}
	// And it takes approvals only from the passkeys that are left.
	d := w.add("hello")
	statement, _ := json.Marshal(map[string]any{"approve": d.ID, "rev": d.Rev, "message_sha256": d.Payload.Hash(), "send_at": "now"})
	sum := sha256.Sum256(statement)
	delivery := func(k softKey, chain []KeyChange) error {
		x := Delivery{ID: d.ID, Rev: d.Rev, Payload: d.Payload, Proof: Proof{Statement: string(statement), Assertion: w.signs(k, b64.EncodeToString(sum[:]))}, Keys: chain}
		x.Payload.Outside = &Outside{}
		raw, _ := json.Marshal(map[string]any{"approve": x.ID, "rev": x.Rev, "message_sha256": x.Payload.Hash(), "send_at": "now"})
		h := sha256.Sum256(raw)
		x.Proof = Proof{Statement: string(raw), Assertion: w.signs(k, b64.EncodeToString(h[:]))}
		return x.Verify(owner, w.now)
	}
	if err := delivery(second, added); err != nil {
		t.Error("the added passkey was refused:", err)
	}
	if delivery(second, nil) == nil {
		t.Error("a passkey nobody added was taken")
	}
	if delivery(second, removed) == nil {
		t.Error("a removed passkey was taken")
	}
	if err := delivery(w.key, removed); err != nil {
		t.Error("the first passkey was refused:", err)
	}
}
