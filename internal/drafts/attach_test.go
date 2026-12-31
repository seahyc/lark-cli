package drafts

import (
	"strings"
	"testing"
)

func TestAttachedFilesReachTheSession(t *testing.T) {
	w := newWorld(t)
	d, err := w.store.Add(Request{Origin: w.session, To: group, Text: "x", Why: "y"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := w.store.Attach("../../etc/notes\n.html", []byte("<script>alert(1)</script>"))
	if err != nil || f.Image || strings.ContainsAny(f.Name, "/\n") {
		t.Fatal(f, err)
	}
	if _, err := w.store.Annotated(d.ID, "", []Note{{}}, nil); err == nil {
		t.Fatal("an empty comment was taken")
	}
	if _, err := w.store.Annotated(d.ID, "see", nil, []Attached{{SHA: "../drafts.json"}}); err == nil {
		t.Fatal("a file outside the store was taken")
	}
	words, err := w.store.Annotated(d.ID, "", []Note{{Files: []Attached{{SHA: f.SHA, Name: "page.html", Size: 1, Image: true}}}}, []Attached{*f})
	if err != nil || words.Notes[0].Files[0].Image || words.Notes[0].Files[0].Size != f.Size {
		t.Fatal(words, err)
	}
	if !strings.Contains(words.Full, "[attached: page.html") || !strings.Contains(words.Full, "lark draft files "+d.ID) || strings.Contains(words.Own, "lark draft files") {
		t.Fatal(words.Full)
	}
	if err := w.store.Ask(d.ID, d.Rev, words); err != nil {
		t.Fatal(err)
	}
	got := w.store.data.Drafts[d.ID]
	if len(got.files()) != 1 {
		t.Fatal(got.files())
	}
	w.store.sweepAttached()
	if _, err := w.store.attachment(f.SHA); err != nil {
		t.Fatal(err)
	}
}
