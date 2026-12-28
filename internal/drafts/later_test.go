package drafts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// later approves a draft to go out in three hours, in a conversation Ann began.
func (w *world) later(d *Draft) {
	w.t.Helper()
	w.lark.talk = []Said{{ID: "om_1", From: "Ann Lee", Text: "when?", At: w.now.Add(-time.Hour)}}
	w.at, w.seen = w.now.Add(3*time.Hour), "om_1"
	if code, got := w.approve(d, "t3:one"); code != 200 || got["state"] != Scheduled {
		w.t.Fatal(code, got)
	}
}

func (w *world) due() {
	w.t.Helper()
	if err := errors.Join(w.store.SendDue(), w.store.Sweep()); err != nil {
		w.t.Fatal(err)
	}
}

func TestAMessageGoesOutOnceAtTheApprovedTime(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.add("it moves on Thursday")
	w.later(d)
	kept := w.store.data.Drafts[d.ID]
	if at := w.at.Format(time.RFC3339); !strings.Contains(kept.Proof.Statement, `"send_at":"`+at+`"`) || !strings.Contains(kept.Proof.Statement, d.Payload.Hash()) {
		t.Fatal("the passkey did not sign the text with its time:", kept.Proof.Statement)
	}
	w.reopen() // a restart
	w.now = w.at.Add(-time.Second)
	if w.due(); len(w.lark.sent) != 0 {
		t.Fatal("sent too early")
	}
	w.now = w.at
	w.due()
	w.due()
	w.reopen()
	w.due()
	if len(w.lark.sent) != 1 || w.lark.sent[0].Hash() != d.Payload.Hash() {
		t.Fatalf("%+v", w.lark.sent)
	}
	if e := w.events("t3:"); len(e) != 1 || e[0].State != Sent || !e[0].Own {
		t.Fatalf("%+v", e)
	}
}

func TestAnyoneWhoWritesFirstStopsIt(t *testing.T) {
	for name, from := range map[string]string{"a colleague": "Ann Lee", "the owner": "Owner", "the bot": ""} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.signIn()
			d := w.add("it moves on Thursday")
			w.later(d)
			w.lark.talk = append(w.lark.talk, Said{ID: "om_2", From: from, Text: "never mind", At: w.now.Add(time.Minute)})
			w.now = w.at
			w.due()
			got := w.store.data.Drafts[d.ID]
			who := map[string]string{"Owner": "You", "": "Chris"}[from]
			if who == "" {
				who = from
			}
			if len(w.lark.sent) != 0 || got.State != Waiting || got.Proof != nil || !strings.HasPrefix(got.Stopped, who+" wrote there first") {
				t.Fatalf("%+v", got)
			}
			if w.now = w.now.Add(time.Hour); true {
				w.due()
			}
			if len(w.lark.sent) != 0 {
				t.Fatal("sent without a new approval")
			}
			// Told once, with the reason.
			w.store.Remind()
			w.store.Remind()
			if len(w.lark.sent) != 1 || !strings.Contains(w.lark.sent[0].Content, who+" wrote there first") {
				t.Fatalf("%+v", w.lark.sent)
			}
			// He reads it and approves the same text again, for now.
			w.at, w.seen = time.Time{}, "om_2"
			if code, out := w.approve(got, ""); code != 200 || out["state"] != Sent {
				t.Fatal(code, out)
			}
		})
	}
}

func TestItStopsAsSoonAsAWordIsSeen(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.add("it moves on Thursday")
	w.later(d)
	w.now = w.now.Add(2 * talkEvery)
	if w.store.Listen(); w.store.data.Drafts[d.ID].State != Scheduled {
		t.Fatal("stopped by what he had read")
	}
	w.lark.talk = append(w.lark.talk, Said{ID: "om_2", From: "Ann Lee", At: w.now})
	w.now = w.now.Add(2 * talkEvery)
	if w.store.Listen(); w.store.data.Drafts[d.ID].State != Waiting {
		t.Fatal("did not stop before its time")
	}
}

func TestItIsNeverSentMuchTooLateOrUnread(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	late, unread := w.add("late"), w.add("unread")
	w.later(late)
	w.now = w.at.Add(lateMost + time.Second)
	if w.due(); len(w.lark.sent) != 0 || !strings.Contains(w.store.data.Drafts[late.ID].Stopped, "30 minutes late") {
		t.Fatal("sent more than 30 minutes late")
	}
	w.later(unread)
	w.lark.deaf = errors.New("no answer")
	w.now = w.at.Add(time.Minute)
	if w.due(); len(w.lark.sent) != 0 || w.store.data.Drafts[unread.ID].State != Scheduled {
		t.Fatal("sent without reading the conversation")
	}
	w.lark.deaf = nil
	w.now = w.at.Add(lateMost)
	if w.due(); len(w.lark.sent) != 1 {
		t.Fatal("not sent once Lark could be read again")
	}
	w.lark.deaf = errors.New("no answer")
	d := w.add("another")
	w.at = w.now.Add(time.Hour)
	if code, _ := w.approve(d, ""); code != 503 || w.store.data.Drafts[d.ID].State != Waiting {
		t.Fatal("scheduled without knowing what was said:", code)
	}
}

func TestAScheduledOneThatLarkRefusesOrLoses(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.add("refused")
	w.later(d)
	w.now, w.lark.fail = w.at, errors.New("the bot is out")
	if w.due(); w.store.data.Drafts[d.ID].State != Waiting || !strings.Contains(w.store.data.Drafts[d.ID].Stopped, "the bot is out") {
		t.Fatalf("%+v", w.store.data.Drafts[d.ID])
	}
	d, w.lark.fail = w.add("lost"), nil
	w.later(d)
	w.now, w.lark.fail = w.at, ErrUnsure
	w.due()
	tried := len(w.lark.sent)
	w.lark.fail = nil
	if w.due(); w.store.data.Drafts[d.ID].State != Unsure || len(w.lark.sent) != tried {
		t.Fatalf("%s, %d sent", w.store.data.Drafts[d.ID].State, len(w.lark.sent))
	}
}

func TestOnlyTheOwnerDecidesTheTime(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	at := w.now.Add(2 * time.Hour)
	d, err := w.store.Add(Request{Origin: w.session, To: group, Text: "hello", Why: "They asked.", SendAt: at})
	if err != nil || !d.SendAt.Equal(at) {
		t.Fatal(err, d)
	}
	w.now = at.Add(time.Minute)
	if w.due(); len(w.lark.sent) != 0 {
		t.Fatal("a proposal was sent")
	}
	w.later(d)
	if _, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "hello", SendAt: w.now.Add(time.Hour)}); err == nil || w.store.data.Drafts[d.ID].State != Scheduled {
		t.Fatal("a thread moved the approved time")
	}
	if _, err := w.store.Edit(d.ID, d.Rev, "other"); err == nil {
		t.Fatal("edited after the approval")
	}
	// A new text is one nobody approved.
	next, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "hello there"})
	if err != nil || next.State != Waiting || next.Proof != nil || !next.SendAt.Equal(w.at) {
		t.Fatal(err, next)
	}
	w.now = w.at
	if w.due(); len(w.lark.sent) != 0 {
		t.Fatal("a new text went out on the old approval")
	}
	for _, bad := range []time.Time{w.now, w.now.Add(-time.Hour), w.now.Add(farthest + time.Hour)} {
		if w.at = bad; true {
			if code, _ := w.approve(next, ""); code != 400 {
				t.Fatal(bad, code)
			}
		}
	}
	w.later(next)
	if _, err := w.store.Withdraw(d.ID, w.session.ID); err != nil {
		t.Fatal("a thread could not take its message back:", err)
	}
	w.now = w.at
	if w.due(); len(w.lark.sent) != 0 {
		t.Fatal("sent after it was withdrawn")
	}
}

func TestTheOwnerChangesHisMindAboutTheTime(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.add("hello")
	w.later(d)
	first := w.at
	w.at = first.Add(time.Hour)
	if code, _ := w.approve(d, ""); code != 200 {
		t.Fatal(code)
	}
	w.now = first
	if w.due(); len(w.lark.sent) != 0 {
		t.Fatal("sent at the old time")
	}
	if code := w.post("/api/cancel", Pick{d.ID, d.Rev}, nil); code != 200 {
		t.Fatal(code)
	}
	w.now = w.at
	if w.due(); len(w.lark.sent) != 0 {
		t.Fatal("sent after he cancelled")
	}
	d = w.store.data.Drafts[d.ID]
	w.later(d)
	w.at = time.Time{}
	if code, got := w.approve(d, ""); code != 200 || got["state"] != Sent || len(w.lark.sent) != 1 {
		t.Fatal(code, got)
	}
	w.now = w.now.Add(4 * time.Hour)
	if w.due(); len(w.lark.sent) != 1 {
		t.Fatal("sent twice")
	}
}
