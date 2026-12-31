package drafts

import (
	"strings"
	"testing"
)

// spoken is what the owner wrote, without what the thread is told about replying.
func spoken(note string) string {
	said, _, _ := strings.Cut(note, "\n\nThese comments stay on the item.")
	return said
}

func TestCommentsStayThroughVersionsWithTheirReplies(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.add("Ship on Friday.")
	if code := w.post("/api/feedback", map[string]any{"id": d.ID, "rev": d.Rev, "text": "Shorter.", "notes": []Note{{ID: "c1", Quote: "Friday", Comment: "why then?", More: []string{"and who says?"}}}}, nil); code != 200 {
		t.Fatal(code)
	}
	e := w.events("t3:")
	if len(e) != 1 || len(e[0].Comments) != 2 || !strings.Contains(e[0].Note, "lark draft reply "+d.ID) || !strings.Contains(e[0].Note, "- c1 on “Friday”") {
		t.Fatalf("%+v", e)
	}
	if err := w.store.Reply(d.ID, "c1", "t3:two", "not mine"); err == nil {
		t.Fatal("another session replied")
	}
	if err := w.store.Reply(d.ID, "nothing", "t3:one", "hm"); err == nil {
		t.Fatal("a reply under no comment")
	}
	if err := w.store.Reply(d.ID, "c1", "t3:one", "The release is Thursday."); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Resolve(d.ID, "c1", "", true); err != nil {
		t.Fatal(err)
	}
	now := w.store.data.Drafts[d.ID]
	if c := now.comment("c1"); c == nil || len(c.Replies) != 2 || c.Replies[1].By == "" || c.Resolved.IsZero() {
		t.Fatalf("%+v", now.Comments)
	}
	// A reply of the owner's opens it again.
	if code := w.post("/api/feedback", map[string]any{"id": d.ID, "rev": now.Rev, "text": "", "notes": []Note{{On: "c1", Comment: "Thursday it is", More: []string{"9am"}}}}, nil); code != 200 {
		t.Fatal(code)
	}
	if c := w.store.data.Drafts[d.ID].comment("c1"); len(c.Replies) != 4 || c.Replies[3].Text != "9am" || c.Replies[2].By != "" || !c.Resolved.IsZero() {
		t.Fatalf("%+v", c)
	}
}
