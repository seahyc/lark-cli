package drafts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func there(people ...string) *Described {
	return &Described{Outside: Outside{App: "WhatsApp", Account: "Owner (+65)", AccountID: "wa.1", Chat: "!room", To: people}, Name: "Bo Tan",
		Said: []Said{{ID: "1", From: "Bo Tan", Text: "when?", At: time.Date(2026, 12, 28, 5, 0, 0, 0, time.UTC)}}}
}

func (w *world) outside(text string) *Draft {
	w.t.Helper()
	d, err := w.store.Add(Request{Origin: w.session, Text: text, Why: "He asked.", Outside: there("Bo Tan (+66)")})
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

// carry approves a draft while a courier does do with it.
func (w *world) carry(d *Draft, do func(Delivery)) (int, map[string]string) {
	w.t.Helper()
	w.store.Errands("t3:")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			if e, _ := w.store.Errands("t3:"); len(e.Send) > 0 {
				do(e.Send[0])
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	code, got := w.approve(d, "")
	if code == 200 {
		<-done
	}
	return code, got
}

func TestAnotherAppGetsExactlyWhatWasApproved(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	w.seen = "1"
	d := w.outside("it moves on Thursday")
	owner := &Owner{origin, rpID, w.cfg.Keys}
	var kept Delivery
	code, got := w.carry(d, func(e Delivery) {
		kept = e
		if err := e.Verify(owner, w.now); err != nil {
			t.Error(err)
		}
		if err := w.store.Claim("t3-mac:", e.ID, e.Rev, nil); err == nil {
			t.Error("another machine took it")
		}
		if err := w.store.Claim("t3:", e.ID, e.Rev, nil); err != nil {
			t.Error(err)
		}
		if err := w.store.Claim("t3:", e.ID, e.Rev, nil); err == nil {
			t.Error("taken twice")
		}
		w.store.Delivered("t3:", e.ID, e.Rev, Sent, "m1", "")
	})
	if code != 200 || got["state"] != Sent || len(w.lark.sent) != 0 {
		t.Fatal(code, got, w.lark.sent)
	}
	if e, _ := w.store.Errands("t3:"); len(e.Send)+len(e.Read) != 0 {
		t.Fatal("it is still to be sent")
	}
	// The courier refuses whatever differs from what the passkey signed.
	for name, change := range map[string]func(*Delivery){
		"text":       func(e *Delivery) { e.Payload.Content = `{"text":"other"}` },
		"chat":       func(e *Delivery) { o := *e.Payload.Outside; o.Chat = "!other"; e.Payload.Outside = &o },
		"recipients": func(e *Delivery) { o := *e.Payload.Outside; o.Bcc = []string{"Eve"}; e.Payload.Outside = &o },
		"account":    func(e *Delivery) { o := *e.Payload.Outside; o.AccountID = "wa.2"; e.Payload.Outside = &o },
		"files":      func(e *Delivery) { e.Images = []Image{{SHA: "x"}} },
		"version":    func(e *Delivery) { e.Rev++ },
		"statement":  func(e *Delivery) { e.Proof.Statement = strings.Replace(e.Proof.Statement, `"now"`, `"later"`, 1) },
		"key": func(e *Delivery) {
			e.Proof.Assertion = newKey(t, w.key.id).sign("AAAA", rpID, origin, "webauthn.get", 5)
		},
	} {
		e := kept
		if change(&e); e.Verify(owner, w.now) == nil {
			t.Error("accepted another", name)
		}
	}
	if same := there("Bo Tan (+66)").Outside; !kept.Payload.Outside.Same(same) {
		t.Error("the same place looks different")
	}
	if more := there("Bo Tan (+66)", "Eve (+1)").Outside; kept.Payload.Outside.Same(more) {
		t.Error("somebody joined unnoticed")
	}
}

func TestWhatACourierCannotSendComesBack(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	w.seen = "1"
	d := w.outside("one")
	_, got := w.carry(d, func(e Delivery) { w.store.Delivered("t3:", e.ID, e.Rev, Failed, "", "the people have changed.") })
	if got["state"] != Waiting || !strings.Contains(got["warning"], "the people have changed") {
		t.Fatal(got)
	}
	d = w.outside("two")
	_, got = w.carry(d, func(e Delivery) {
		if err := w.store.Claim("t3:", e.ID, e.Rev, []Said{{ID: "2", From: "Bo Tan", At: w.now}}); err == nil {
			t.Error("sent although he wrote just now")
		}
	})
	if got["state"] != Waiting || !strings.Contains(got["warning"], "Bo Tan wrote there first") {
		t.Fatal(got)
	}
	d = w.outside("three")
	_, got = w.carry(d, func(e Delivery) {
		w.store.Claim("t3:", e.ID, e.Rev, nil)
		w.store.Delivered("t3:", e.ID, e.Rev, Unsure, "", "")
	})
	if got["state"] != Unsure {
		t.Fatal(got)
	}
	if err := w.store.Claim("t3:", d.ID, d.Rev, nil); err == nil {
		t.Fatal("sent again after an unclear answer")
	}
}

func TestAMachineThatIsAwaySendsNothing(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	w.seen = "1"
	d := w.outside("hello")
	w.now = w.now.Add(2 * courierGone)
	if w.store.offline(w.store.data.Drafts[d.ID]) != "ThinkPad" {
		t.Fatal("the page does not say so")
	}
	if code, _ := w.approve(d, ""); code != 503 || w.store.data.Drafts[d.ID].State != Waiting {
		t.Fatal(code)
	}
	// Approved for later, and then it is away for too long.
	w.store.Errands("t3:")
	w.store.hear(d.ID, there().Said, false)
	w.at = w.now.Add(time.Hour)
	if code, got := w.approve(d, ""); code != 200 || got["state"] != Scheduled {
		t.Fatal(code, got)
	}
	if e, _ := w.store.Errands("t3:"); len(e.Send) != 0 {
		t.Fatal("handed out too early")
	}
	w.now = w.at.Add(time.Minute)
	if e, _ := w.store.Errands("t3:"); len(e.Send) != 1 {
		t.Fatal("not handed out when due")
	}
	w.now = w.at.Add(lateMost + time.Minute)
	if err := errors.Join(w.store.SendDue(), w.store.Sweep()); err != nil {
		t.Fatal(err)
	}
	if got := w.store.data.Drafts[d.ID]; got.State != Waiting || got.Stopped == "" || len(w.lark.sent) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestACourierThatDiesLeavesItUnsure(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	w.seen = "1"
	d := w.outside("hello")
	w.store.Errands("t3:")
	w.at = w.now.Add(time.Minute)
	w.approve(d, "")
	w.now = w.at
	if err := w.store.Claim("t3:", d.ID, d.Rev, nil); err != nil {
		t.Fatal(err)
	}
	w.reopen()
	if w.store.data.Drafts[d.ID].State != Sending {
		t.Fatal("the service gave up while its courier may still answer")
	}
	w.now = w.now.Add(courierSlow + time.Second)
	if w.store.Sweep(); w.store.data.Drafts[d.ID].State != Unsure {
		t.Fatal(w.store.data.Drafts[d.ID].State)
	}
}

func TestAnOutsideDraftStaysWhereItIs(t *testing.T) {
	w := newWorld(t)
	d := w.outside("hello")
	other := there("Bo Tan (+66)")
	other.Chat = "!other"
	if _, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "x", Outside: other}); err == nil {
		t.Error("moved to another chat")
	}
	if _, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "x"}); err == nil {
		t.Error("moved to Lark")
	}
	if got, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "x", Outside: there("Bo Tan (+66)")}); err != nil || got.Text != "x" {
		t.Error(err)
	}
	a := w.store.data.Drafts[d.ID]
	b := w.outside("y")
	if _, err := w.store.Merge([]Pick{{a.ID, a.Rev}, {b.ID, b.Rev}}); err == nil {
		t.Error("combined")
	}
	nobody := there()
	if _, err := w.store.Add(Request{Origin: w.session, Text: "x", Why: "y", Outside: nobody}); err == nil {
		t.Error("nobody gets it")
	}
}
