package drafts

import (
	"errors"
	"strings"
	"testing"
)

func (w *world) both(text string) *Draft {
	w.t.Helper()
	d, err := w.store.Add(Request{Origin: w.session, To: group, ParentID: "om_parent000", AlsoToGroup: true, Text: text, Why: "Everyone waits for it."})
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

func TestPayloadsWithoutAGroupCopyKeepTheirHash(t *testing.T) {
	p := Payload{AppID: "cli_1", ChatID: "oc_1", ParentID: "om_1", MsgType: "text", Content: "{}"}
	if got := p.Hash(); got != "9bde215c8d278b26fabc3e87a961ee4ac0061ea4c36305170354c3352ae8ab15" {
		t.Fatal(got)
	}
	was := p.Hash()
	if p.AlsoToGroup = true; p.Hash() == was {
		t.Fatal("the signature does not cover the group copy")
	}
}

func TestAReplyGoesToTheThreadAndTheGroup(t *testing.T) {
	w := newWorld(t)
	d := w.both("it is live")
	w.signIn()
	code, got := w.approve(d, "t3:one")
	if code != 200 || got["state"] != Sent || got["warning"] != "" {
		t.Fatal(code, got)
	}
	if len(w.lark.sent) != 1 || len(w.lark.forwarded) != 1 || w.lark.forwarded[0] != "om_sent1 "+group {
		t.Fatal(w.lark.sent, w.lark.forwarded)
	}
}

func TestAFailedGroupCopyIsToldAndTheReplyStays(t *testing.T) {
	w := newWorld(t)
	d := w.both("it is live")
	w.lark.unforwarded = errors.New("no permission")
	w.signIn()
	code, got := w.approve(d, "t3:one")
	command := "lark msg forward --message-id om_sent1 --to " + group + " --as bot"
	if code != 200 || got["state"] != Sent || !strings.Contains(got["warning"], "no permission") || !strings.Contains(got["warning"], command) {
		t.Fatal(code, got)
	}
	events := w.events("t3:")
	if e := events[len(events)-1]; e.State != Sent || e.MessageID != "om_sent1" || !strings.Contains(e.Note, command) {
		t.Fatalf("%+v", e)
	}
	if code, _ := w.approve(d, "t3:one"); code == 200 || len(w.lark.sent) != 1 {
		t.Fatal("sent again", code, w.lark.sent)
	}
}

func TestAStopBeforeTheGroupCopySendsNothingAgain(t *testing.T) {
	w := newWorld(t)
	d := w.both("it is live")
	var after *Draft
	w.lark.onForward = func() { // what a new process finds if this one dies here
		s, err := Open(w.path, w.cfg, w.lark)
		if err != nil {
			t.Fatal(err)
		}
		after = s.data.Drafts[d.ID]
	}
	w.signIn()
	w.approve(d, "t3:one")
	if after.State != Sent || after.MessageID != "om_sent1" || !strings.Contains(after.Note, "check the group") {
		t.Fatalf("%+v", after)
	}
	if len(w.lark.sent) != 1 || len(w.lark.forwarded) != 1 {
		t.Fatal(w.lark.sent, w.lark.forwarded)
	}
}

func TestOnlyAThreadReplyInAGroupIsCopied(t *testing.T) {
	w := newWorld(t)
	for _, r := range []Request{{To: group}, {To: "me", ParentID: "om_parent000"}} {
		r.Origin, r.AlsoToGroup, r.Text, r.Why = w.session, true, "hello", "A test."
		if _, err := w.store.Add(r); err == nil {
			t.Fatal("accepted", r.To, r.ParentID)
		}
	}
}

func TestMergedDraftsKeepTheGroupCopyOnlyInOneThread(t *testing.T) {
	w := newWorld(t)
	same, err := w.store.Add(Request{Origin: w.session, To: group, ParentID: "om_parent000", Text: "one", Why: "They asked."})
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.store.Merge([]Pick{{same.ID, 1}, {w.both("two").ID, 1}})
	if err != nil || !m.Payload.AlsoToGroup {
		t.Fatal(m, err)
	}
	m, err = w.store.Merge([]Pick{{w.both("three").ID, 1}, {w.add("four").ID, 1}})
	if err != nil || m.Payload.AlsoToGroup || m.Payload.ParentID != "" {
		t.Fatal(m, err)
	}
}
