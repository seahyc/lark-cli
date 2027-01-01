package drafts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A reply the bot proposes, and its program, which answers each claim with do.
func (w *world) proposal(text string) *Draft {
	w.t.Helper()
	d, err := w.store.Add(Request{Origin: Origin{ID: "chris:9cfd3b483636714a", Title: "Chris"}, To: group, Text: text, Why: "Ann asks when it moves.", Ref: "1", bot: true})
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

func (w *world) program(do func(Claim)) {
	stop := make(chan struct{})
	w.t.Cleanup(func() { close(stop) })
	store := w.store
	go func() {
		for {
			claims, moved := store.Claims("chris:")
			for _, c := range claims {
				do(c)
			}
			select {
			case <-moved:
			case <-stop:
				return
			}
		}
	}()
}

func TestAProposalIsSentOnlyOnceItsRequestIsClaimed(t *testing.T) {
	w := newWorld(t)
	d := w.proposal("@{ou_ann} on Thursday")
	w.signIn()
	var asked []Claim
	w.program(func(c Claim) {
		asked = append(asked, c)
		if len(w.lark.sent) != 0 {
			t.Error("it was sent before the claim")
		}
		if err := w.store.Claimed("t3:", c.ID, c.Rev, true, ""); err == nil {
			t.Error("another program answered the claim")
		}
		if err := w.store.Claimed("chris:", c.ID, c.Rev+1, true, ""); err == nil {
			t.Error("a claim for another version counted")
		}
		if err := w.store.Claimed("chris:", c.ID, c.Rev, true, ""); err != nil {
			t.Error(err)
		}
	})
	if code, _ := w.approve(d, "chris:9cfd3b483636714a"); code != 400 {
		t.Fatal("nobody but the bot answers its replies")
	}
	if code, got := w.approve(d, ""); code != 200 || got["state"] != Sent {
		t.Fatal(code, got)
	}
	if len(asked) != 1 || asked[0] != (Claim{d.ID, 1, "chris:9cfd3b483636714a", "1", "@{ou_ann} on Thursday"}) || len(w.lark.sent) != 1 || w.lark.sent[0].Hash() != d.Payload.Hash() {
		t.Fatalf("%+v %+v", asked, w.lark.sent)
	}
	if len(w.events("chris:")) != 0 {
		t.Fatal("its program looks at the draft, not at events")
	}
}

func TestWithoutAClaimNothingIsSentAndItWaitsAgain(t *testing.T) {
	was := claimWait
	claimWait = 50 * time.Millisecond
	defer func() { claimWait = was }()
	w := newWorld(t)
	d := w.proposal("on Thursday")
	w.signIn()
	code, got := w.approve(d, "") // nobody answers
	now := w.store.data.Drafts[d.ID]
	if code != 200 || got["state"] != Waiting || !strings.Contains(got["warning"], "Nothing was sent") || now.Rev != 2 || now.Proof != nil || now.Claiming {
		t.Fatal(code, got, now)
	}
	if err := w.store.Claimed("chris:", d.ID, 1, true, ""); err == nil {
		t.Fatal("an answer that came too late counted")
	}
	claimWait = was
	w.program(func(c Claim) { w.store.Claimed("chris:", c.ID, c.Rev, false, "You answered this in Lark.") })
	_, got = w.approve(clone(now), "")
	if got["state"] != Waiting || got["warning"] != "You answered this in Lark. Nothing was sent." || len(w.lark.sent) != 0 {
		t.Fatal(got, w.lark.sent)
	}
}

// Sent without a record of the yes, a restart would call it unsent and it could go out twice.
func TestAClaimThatCannotBeSavedSendsNothing(t *testing.T) {
	was := claimWait
	claimWait = 300 * time.Millisecond
	t.Cleanup(func() { claimWait = was })
	w := newWorld(t)
	d := w.proposal("on Thursday")
	w.signIn()
	w.program(func(c Claim) {
		w.store.mu.Lock()
		path := w.store.path
		w.store.path = path + "/gone/drafts.json"
		w.store.mu.Unlock()
		if err := w.store.Claimed("chris:", c.ID, c.Rev, true, ""); err == nil {
			t.Error("the yes was taken, but not saved")
		}
		w.store.mu.Lock()
		w.store.path = path
		w.store.mu.Unlock()
		time.Sleep(time.Second) // it is not asked again
	})
	w.approve(d, "")
	if got := w.store.data.Drafts[d.ID]; len(w.lark.sent) != 0 || got.State != Waiting || !strings.Contains(got.Stopped, "Nothing was sent") {
		t.Fatalf("sent %d, %s, %q", len(w.lark.sent), got.State, got.Stopped)
	}
}

func TestAProposalLarkRefusesWaitsAgain(t *testing.T) {
	w := newWorld(t)
	d := w.proposal("on Thursday")
	w.signIn()
	w.program(func(c Claim) { w.store.Claimed("chris:", c.ID, c.Rev, true, "") })
	w.lark.fail = errors.New("the bot is not in the chat")
	if _, got := w.approve(d, ""); got["state"] != Waiting || !strings.Contains(got["warning"], "Lark refused this") {
		t.Fatal(got)
	}
	w.lark.fail = ErrUnsure
	if _, got := w.approve(clone(w.store.data.Drafts[d.ID]), ""); got["state"] != Unsure {
		t.Fatal("one that may have gone out must never wait again", got)
	}
}

func TestARestartDuringAClaimSendsNothing(t *testing.T) {
	w := newWorld(t)
	d := w.proposal("on Thursday")
	one := w.store.data.Drafts[d.ID]
	one.State, one.Claiming, one.Proof = Sending, true, &Proof{}
	if err := w.store.save(); err != nil {
		t.Fatal(err)
	}
	w.reopen()
	if now := w.store.data.Drafts[d.ID]; now.State != Waiting || now.Rev != 2 || now.Proof != nil || now.Claiming {
		t.Fatalf("%+v", now)
	}
}

func TestAProposalStaysByItself(t *testing.T) {
	w := newWorld(t)
	d, other := w.proposal("on Thursday"), w.add("hello")
	w.signIn()
	if _, err := w.store.Merge([]Pick{{d.ID, 1}, {other.ID, 1}}); err == nil {
		t.Fatal("it was combined with another message")
	}
	w.at = w.now.Add(time.Hour)
	if code, _ := w.approve(d, ""); code != 400 {
		t.Fatal("it was scheduled, so its request would stay open meanwhile", code)
	}
	w.at = time.Time{}
	if err := w.store.Choose(d.ID, "chris:9cfd3b483636714a"); err == nil {
		t.Fatal("its replies went to a thread")
	}
	w.store.Withdraw(other.ID, "t3:one")
	w.now = w.now.Add(time.Minute)
	if err := w.store.Remind(); err != nil || len(w.lark.sent) != 1 || !strings.Contains(w.lark.sent[0].Content, "/#"+d.ID) {
		t.Fatal("the notice left it out", err)
	}
	// Feedback reaches its program also while the other threads' go through the queue.
	w.cfg.Wakes = &Wakes{URL: "x", TokenFile: "x"}
	if err := w.store.Ask(d.ID, 1, plain("say when")); err != nil {
		t.Fatal(err)
	}
	if e := w.events("chris:"); len(e) != 1 || e[0].State != Changes || e[0].Note != "say when" || w.store.target(e[0].Origin) != "" {
		t.Fatalf("%+v", e)
	}
	next, err := w.store.Replace(d.ID, Request{Origin: Origin{ID: "chris:9cfd3b483636714a"}, Text: "at 9 on Thursday", Ref: "2"})
	if err != nil || next.State != Waiting || next.Ref != "2" {
		t.Fatal(next, err)
	}
}
