package drafts

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBothTellHimUntilADeviceIsProven(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	p := newPhones(w)
	old := w.add("before")
	phone := p.add("one")
	w.pass(noticeQuiet)
	if len(p.got[phone]) != 0 || len(w.lark.sent) != 1 {
		t.Fatal("what waited already is the notice's", p.got, w.lark.sent)
	}
	d := w.add("the words themselves")
	w.pass(time.Second)
	if len(p.got[phone]) != 0 {
		t.Fatal("did not wait for the thread to finish")
	}
	w.pass(noticeQuiet)
	s := p.last(phone)
	if len(p.got[phone]) != 1 || s.ID != d.ID || s.Body != "They asked." || s.Title != d.whom("Owner") {
		t.Fatalf("%+v", p.got)
	}
	if len(w.lark.sent) != 2 || !strings.Contains(w.lark.sent[1].Content, "/#"+d.ID) {
		t.Fatal("no notice, though no device is proven", w.lark.sent)
	}

	// It was shown there: from now on that is enough.
	w.lark.talk = []Said{{ID: "om_sent2"}}
	p.seen(s, false)
	two := w.add("two")
	w.pass(noticeQuiet)
	if len(p.got[phone]) != 2 || p.last(phone).ID != two.ID {
		t.Fatal(p.got)
	}
	if last := w.lark.changed[len(w.lark.changed)-1]; len(w.lark.sent) != 2 || strings.Contains(last, two.ID) {
		t.Fatal("told twice", last)
	}

	// The notice is finished with what it lists, and then left.
	w.store.Withdraw(old.ID, "t3:one")
	w.store.Withdraw(d.ID, "t3:one")
	w.pass(time.Second)
	if last := w.lark.changed[len(w.lark.changed)-1]; !strings.HasPrefix(last, "om_sent2 ") || !strings.Contains(last, "All dealt with") || w.store.data.Notice != nil {
		t.Fatal(last, w.store.data.Notice)
	}
	changes := len(w.lark.changed)
	w.pass(time.Second)
	if len(w.lark.changed) != changes {
		t.Fatal("still edited")
	}
}

func TestTheNoticeComesBack(t *testing.T) {
	start := func(t *testing.T) (*world, *phones, string) {
		w := newWorld(t)
		w.signIn()
		p := newPhones(w)
		return w, p, p.prove("one")
	}
	noticed := func(w *world, d *Draft) bool {
		return len(w.lark.sent) == 1 && strings.Contains(w.lark.sent[0].Content, "/#"+d.ID)
	}
	t.Run("when it is not opened", func(t *testing.T) {
		w, p, phone := start(t)
		d := w.add("one")
		w.pass(noticeQuiet)
		p.seen(p.last(phone), false) // shown is not opened
		w.pass(unopened - time.Second)
		if len(w.lark.sent) != 0 {
			t.Fatal("too early")
		}
		w.pass(time.Second)
		if !noticed(w, d) || len(p.got[phone]) != 1 {
			t.Fatal(w.lark.sent, p.got)
		}
	})
	t.Run("sooner when its time runs out", func(t *testing.T) {
		w, _, _ := start(t)
		d := w.question()
		w.store.data.Drafts[d.ID].Due = w.now.Add(10 * time.Minute)
		w.pass(noticeQuiet)
		w.pass(4 * time.Minute)
		if len(w.lark.sent) != 0 {
			t.Fatal("too early")
		}
		if w.pass(time.Minute); !noticed(w, d) {
			t.Fatal(w.lark.sent)
		}
	})
	t.Run("not when it is opened", func(t *testing.T) {
		w, p, phone := start(t)
		w.add("one")
		w.pass(noticeQuiet)
		p.seen(p.last(phone), true)
		w.pass(2 * unopened)
		if len(w.lark.sent) != 0 {
			t.Fatal(w.lark.sent)
		}
	})
	for name, code := range map[string]int{"refused": 403, "broken": 500, "redirected": 307} {
		t.Run("when the push is "+name, func(t *testing.T) {
			w, p, phone := start(t)
			p.answer[phone] = code
			d := w.add("one")
			w.pass(noticeQuiet)
			if !noticed(w, d) || len(w.store.data.Push.Devices) != 1 {
				t.Fatal(w.lark.sent)
			}
		})
	}
	t.Run("when the network is down", func(t *testing.T) {
		w, p, _ := start(t)
		p.down = true
		d := w.add("one")
		w.now = w.now.Add(noticeQuiet)
		if err := w.store.Remind(); err == nil || strings.Contains(err.Error(), "apple") || !noticed(w, d) {
			t.Fatal("silent, or it names the address", err)
		}
	})
	for _, code := range []int{404, 410} {
		t.Run(fmt.Sprint("when the device is gone ", code), func(t *testing.T) {
			w, p, phone := start(t)
			before := w.add("before") // taken, and then the device disappears
			w.pass(noticeQuiet)
			p.answer[phone] = code
			d := w.add("one")
			w.pass(noticeQuiet)
			if !noticed(w, d) || !noticed(w, before) || len(w.store.data.Push.Devices) != 0 {
				t.Fatal(w.lark.sent)
			}
		})
	}
	t.Run("when only an unproven device took it", func(t *testing.T) {
		w, p, phone := start(t)
		p.add("two")
		p.answer[phone] = 500
		d := w.add("one")
		w.pass(noticeQuiet)
		if !noticed(w, d) {
			t.Fatal(w.lark.sent)
		}
	})
	t.Run("when notifications are turned off", func(t *testing.T) {
		w, _, phone := start(t)
		d := w.add("one")
		w.pass(noticeQuiet)
		w.post("/api/push/off", map[string]string{"endpoint": phone}, nil)
		w.pass(time.Second)
		if !noticed(w, d) {
			t.Fatal(w.lark.sent)
		}
	})
	t.Run("after a restart while it was being sent", func(t *testing.T) {
		w, p, phone := start(t)
		d := w.add("one")
		w.store.data.Push.tell(d.ID, &told{At: w.now})
		w.store.save()
		w.reopen()
		w.store.pusher.Transport = p
		w.pass(noticeQuiet)
		if !noticed(w, d) || len(p.got[phone]) != 0 {
			t.Fatal(w.lark.sent, p.got)
		}
	})
}

func TestSeveralAtOnceAreOnePush(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	p := newPhones(w)
	phone := p.prove("one")
	gone := w.add("gone")
	w.add("one")
	w.proposal("on Thursday") // has a card of its own in the chat
	w.store.Vault(w.cfg.Clients[0], VaultPage{Snapshot: true, Requests: []VaultRequest{{ID: "r1", Title: "Mail password", Requester: "a thread", State: "waiting", Requested: w.now.Unix()}}})
	w.store.Withdraw(gone.ID, "t3:one")
	w.pass(noticeQuiet)
	if s := p.last(phone); len(p.got[phone]) != 1 || s.Title != "3 items are waiting" || s.ID != "" || !strings.Contains(s.Body, "Mail password") {
		t.Fatalf("%+v", p.got)
	}
	p.seen(p.last(phone), true)
	w.pass(2 * unopened)
	if len(w.lark.sent) != 0 || len(p.got[phone]) != 1 {
		t.Fatal(w.lark.sent, p.got)
	}
}

func TestVaultRequestsAreToldToo(t *testing.T) {
	w := newWorld(t)
	ask := VaultRequest{ID: "r1", Title: "Mail password", Requester: "a thread", State: "waiting", Requested: w.now.Add(time.Hour).Unix()} // its clock is ahead
	w.store.Vault(w.cfg.Clients[0], VaultPage{Snapshot: true, Requests: []VaultRequest{ask}})
	w.pass(time.Second)
	if len(w.lark.sent) != 1 || !strings.Contains(w.lark.sent[0].Content, "1 request is waiting for you") || !strings.Contains(w.lark.sent[0].Content, "**Mail password**: a thread [Open]("+origin+"/#v-r1)") {
		t.Fatal(w.lark.sent)
	}
	w.add("x")
	w.lark.talk = []Said{{ID: "om_sent1"}}
	w.pass(noticeQuiet)
	w.store.Vault(w.cfg.Clients[0], VaultPage{Snapshot: true})
	w.pass(time.Second)
	if last := w.lark.changed[len(w.lark.changed)-1]; !strings.Contains(last, "~~Mail password~~ closed") || !strings.Contains(last, "1 message is") {
		t.Fatal(last)
	}

	w.signIn()
	p := newPhones(w)
	phone := p.prove("one")
	ask.ID = "r 2/x" // not one for a link
	w.store.Vault(w.cfg.Clients[0], VaultPage{Snapshot: true, Requests: []VaultRequest{ask}})
	w.pass(time.Second)
	if s := p.last(phone); s.Title != "Mail password" || s.Body != "a thread" || s.ID != "" {
		t.Fatalf("%+v", s)
	}
}

func TestOnlyWhatIsNewsIsPushed(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	p := newPhones(w)
	phone := p.prove("one")
	count := func(want int, what string) {
		t.Helper()
		w.pass(noticeQuiet)
		if len(p.got[phone]) != want || len(w.lark.sent) != 0 {
			t.Fatal(what, p.got[phone], w.lark.sent)
		}
	}
	one := w.add("one")
	w.store.Withdraw(one.ID, "t3:one")
	count(0, "it was dealt with before")
	d, other := w.add("one"), w.add("two")
	count(1, "two at once")
	p.seen(p.last(phone), true)
	first := p.last(phone)

	// His own doing.
	m, err := w.store.Merge([]Pick{{d.ID, 1}, {other.ID, 1}})
	if err != nil {
		t.Fatal(err)
	}
	count(1, "he combined them")
	if err := w.store.Split(m.ID, m.Rev); err != nil {
		t.Fatal(err)
	}
	count(1, "he separated them")
	w.store.Hold(d.ID, 1, true)
	count(1, "he put it on hold")
	w.store.Hold(d.ID, 2, false)
	count(1, "he took it back")

	// A new version after his feedback is news, and the old push says nothing about it.
	if err := w.store.Ask(other.ID, 1, plain("shorter")); err != nil {
		t.Fatal(err)
	}
	count(1, "he asked for changes")
	if _, err := w.store.Replace(other.ID, Request{Origin: w.session, Text: "t"}); err != nil {
		t.Fatal(err)
	}
	count(2, "a new version")
	p.seen(first, true)
	if w.store.data.Push.Told[other.ID].Opened {
		t.Fatal("an old notification counted for the new version")
	}
}

func TestDevicesAreKeptInTheStore(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	p := newPhones(w)
	phone := p.prove("one")
	key := w.store.data.Push.Key
	w.reopen()
	w.store.pusher.Transport = p
	if w.store.data.Push.Key != key || !w.store.data.Push.proven() {
		t.Fatal("lost with a restart")
	}
	var state map[string]any
	if w.post("/api/push", map[string]string{"endpoint": phone}, &state); state["on"] != true || state["proven"] != true || state["others"] != 0.0 {
		t.Fatal(state)
	}
	if raw, _ := json.Marshal(state); strings.Contains(string(raw), key) || strings.Contains(string(raw), "apple") {
		t.Fatal("a secret left the store")
	}
	list := httptest.NewRequest("GET", origin+"/api/drafts", nil)
	list.Header.Set("X-Page", pageVersion())
	var drafts json.RawMessage
	if code := w.do(w.page, list, &drafts); code != 200 || strings.Contains(string(drafts), key) || strings.Contains(string(drafts), "apple") {
		t.Fatal("a secret is in the list", code)
	}
	for i := range maxDevices + 3 {
		w.now = w.now.Add(time.Second)
		p.add(fmt.Sprint("more", i))
	}
	if n := len(w.store.data.Push.Devices); n != maxDevices || w.store.data.Push.device(phone) == nil {
		t.Fatal("too many, or the one that works was dropped", n)
	}
	w.post("/api/push/off", map[string]any{"endpoint": phone, "others": true}, nil)
	if n := len(w.store.data.Push.Devices); n != 1 || w.store.data.Push.device(phone) == nil {
		t.Fatal(n)
	}
}

func TestPushCallsAreTheOwnersOnly(t *testing.T) {
	w := newWorld(t)
	for _, path := range []string{"", "/on", "/off", "/test", "/seen"} {
		if code := w.post("/api/push"+path, map[string]string{}, nil); code != 401 {
			t.Error(path, code)
		}
	}
	w.signIn()
	good := b64.EncodeToString(private(t, newPushKey()).PublicKey().Bytes())
	for _, q := range []map[string]string{
		{"endpoint": "https://127.0.0.1/x", "p256dh": good, "auth": b64.EncodeToString(phoneAuth)},
		{"endpoint": "https://web.push.apple.com/x", "p256dh": "BAAA", "auth": b64.EncodeToString(phoneAuth)},
		{"endpoint": "https://web.push.apple.com/x", "p256dh": good, "auth": "AAAA"},
	} {
		if code := w.post("/api/push/on", q, nil); code != 400 {
			t.Error(q, code)
		}
	}
	if code := w.post("/api/push/test", map[string]string{"endpoint": "https://web.push.apple.com/x"}, nil); code != 404 {
		t.Error("a test to an address nobody subscribed", code)
	}
	p := newPhones(w)
	p.add("one")
	w.post("/api/push/seen", map[string]any{"token": "AAAAAAAAAAAAAAAAAAAAAAAAAA", "opened": true}, nil)
	if w.store.data.Push.proven() {
		t.Error("proven by a token it never got")
	}
}

func TestAnOlderStoreOpens(t *testing.T) {
	w := newWorld(t)
	d := w.add("one")
	w.pass(noticeQuiet)
	raw, _ := os.ReadFile(w.path)
	if strings.Contains(string(raw), `"push"`) {
		t.Fatal("written without any device")
	}
	w.reopen()
	w.signIn()
	p := newPhones(w)
	phone := p.prove("one")
	w.pass(time.Minute)
	if len(p.got[phone]) != 0 || len(w.lark.sent) != 1 || w.store.data.Drafts[d.ID].State != Waiting {
		t.Fatal(p.got, w.lark.sent)
	}
}

func TestTheInstalledPage(t *testing.T) {
	w := newWorld(t)
	for path, kind := range map[string]string{"/sw.js": "text/javascript; charset=utf-8", "/manifest.webmanifest": "application/manifest+json; charset=utf-8", "/icon-180.png": "image/png", "/icon-192.png": "image/png", "/icon-512.png": "image/png"} {
		rec := httptest.NewRecorder()
		w.page.ServeHTTP(rec, httptest.NewRequest("GET", origin+path, nil))
		if rec.Code != 200 || rec.Header().Get("Content-Type") != kind || strings.Contains(rec.Body.String(), "PAGE_VERSION") {
			t.Error(path, rec.Code, rec.Header())
		}
		if policy := rec.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'none'") || !strings.Contains(policy, "worker-src 'self'; manifest-src 'self'") {
			t.Error(policy)
		}
	}
}
