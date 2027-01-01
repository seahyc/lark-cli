package drafts

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func (w *world) question() *Draft {
	w.t.Helper()
	d, err := w.store.Question(QuestionRequest{Origin: w.session, Title: "Rotate the key tonight?", Question: Question{
		Action:  "Rotate the key on the reporting host.",
		Context: "It was in a log.", Risks: "Both keys work for an hour.", Effects: "One late report.", TradeOffs: "Quiet or staffed.",
		Choices: []Choice{{"Tonight", "at 22:00"}, {"Monday", ""}}, Recommend: 1, Because: "It is exposed."}})
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

func said(w *world) Spoken {
	return Spoken{MessageID: "m1", Author: "user", At: w.now.Add(time.Minute), URL: "https://t3.example.com/one", Recorded: w.session}
}

func TestAQuestionIsAnsweredOnceOnThePage(t *testing.T) {
	w := newWorld(t)
	d := w.question()
	pick := map[string]any{"id": d.ID, "rev": d.Rev, "choice": 2, "words": "but tell Ann"}
	if code := w.post("/api/answer", pick, nil); code != 401 {
		t.Fatalf("a stranger's answer got %d", code)
	}
	w.signIn()
	if code := w.post("/api/answer", map[string]any{"id": d.ID, "rev": d.Rev, "choice": 3}, nil); code != 400 {
		t.Fatalf("a choice that is not there got %d", code)
	}
	if code := w.post("/api/answer", pick, nil); code != 200 {
		t.Fatalf("the answer got %d", code)
	}
	if code := w.post("/api/answer", pick, nil); code != 409 {
		t.Fatalf("a second answer got %d", code)
	}
	if _, err := w.store.Record(d.ID, 1, "tonight", said(w)); err == nil {
		t.Fatal("it was answered again in words")
	}
	e := w.events("t3:")
	if len(e) != 1 || e[0].State != Decided || spoken(e[0].Note) != "2. Monday\nbut tell Ann" || e[0].Answer == nil || e[0].Answer.How != "page" || e[0].Answer.By != "Owner" {
		t.Fatalf("the session heard %+v", e)
	}
	w.now = w.now.Add(100 * 24 * time.Hour)
	w.store.Sweep()
	if w.reopen(); w.store.Mine("t3:")[0].Answer.Label != "Monday" {
		t.Fatal("the record is gone")
	}
}

func TestASpokenAnswerNeedsTheOwnersOwnLaterWords(t *testing.T) {
	w := newWorld(t)
	d := w.question()
	for name, change := range map[string]func(*Spoken){
		"an agent wrote it":   func(s *Spoken) { s.Author = "agent" },
		"nobody says who":     func(s *Spoken) { s.Author = "" },
		"before the question": func(s *Spoken) { s.At = w.now.Add(-time.Second) },
		"no message":          func(s *Spoken) { s.MessageID = "" },
		"from the future":     func(s *Spoken) { s.At = w.now.Add(time.Hour) },
	} {
		s := said(w)
		change(&s)
		w.now = w.now.Add(time.Minute)
		if _, err := w.store.Record(d.ID, 1, "tonight", s); err == nil {
			t.Errorf("%s: it was recorded", name)
		}
		w.now = w.now.Add(-time.Minute)
	}
	// Words said about an earlier version do not answer the new one.
	early := said(w)
	w.now = w.now.Add(10 * time.Minute)
	r := QuestionRequest{Origin: w.session, Title: d.To.Name, Question: *d.Question, Replaces: d.ID, Changed: "costs"}
	if _, err := w.store.Question(r); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Record(d.ID, 1, "tonight", early); err == nil {
		t.Fatal("words about the old version answered the new one")
	}
	w.now = w.now.Add(time.Hour)
	s := said(w)
	s.At = w.now
	got, err := w.store.Record(d.ID, 1, "tonight please", s)
	if err != nil || got.State != Decided || got.Answer.How != "said" || got.Answer.Words != "tonight please" || got.Answer.Said.Recorded.ID != "t3:one" {
		t.Fatalf("%+v %v", got, err)
	}
	if e := w.events("t3:"); len(e) != 0 {
		t.Fatalf("the session that recorded it was told again: %+v", e)
	}
	// Another session's question: the asking one hears it.
	d = w.question()
	s.At, s.Recorded.ID = w.now.Add(time.Second), "t3:two"
	if _, err := w.store.Record(d.ID, 0, "ask Ann first", s); err != nil {
		t.Fatal(err)
	}
	if e := w.events("t3:"); len(e) != 1 || e[0].Origin != "t3:one" || e[0].Note != "ask Ann first" {
		t.Fatalf("the asking session heard %+v", e)
	}
}

func TestAQuestionIsNeverAMessage(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.question()
	if code, _ := w.approve(d, ""); code != 400 {
		t.Fatalf("approving it got %d", code)
	}
	if _, err := w.store.Edit(d.ID, d.Rev, "x"); err == nil {
		t.Fatal("it was edited like a message")
	}
	if _, err := w.store.Merge([]Pick{{d.ID, d.Rev}, {w.question().ID, 1}}); err == nil {
		t.Fatal("questions were combined")
	}
	if _, err := w.store.Replace(d.ID, Request{Origin: w.session, Text: "x"}); err == nil {
		t.Fatal("it became a message")
	}
	if _, err := w.store.Question(QuestionRequest{Origin: w.session, Title: "T", Question: *d.Question, Replaces: w.add("hello").ID}); err == nil {
		t.Fatal("a message became a question")
	}
	if len(w.lark.sent) != 0 {
		t.Fatal("something was sent")
	}
}

func TestAQuestionSaysAllItNeeds(t *testing.T) {
	w := newWorld(t)
	full := *w.question().Question
	for name, change := range map[string]func(*Question){
		"risks":       func(q *Question) { q.Risks = " " },
		"two to four": func(q *Question) { q.Choices = q.Choices[:1] },
		"recommend":   func(q *Question) { q.Recommend = 3 },
		"password":    func(q *Question) { q.Context = "it is glpat-abcdefghijklmnopqrst" },
	} {
		q := full
		change(&q)
		if _, err := w.store.Question(QuestionRequest{Origin: w.session, Title: "T", Question: q}); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMoreIsAskedAboutAQuestion(t *testing.T) {
	w := newWorld(t)
	d := w.question()
	if err := w.store.Ask(d.ID, d.Rev, plain("What does it cost?")); err != nil {
		t.Fatal(err)
	}
	r := QuestionRequest{Origin: w.session, Title: "Rotate tonight?", Question: *d.Question, Replaces: d.ID, Changed: "Cost added"}
	got, err := w.store.Question(r)
	if err != nil || got.State != Waiting || got.To.Name != "Rotate tonight?" || got.Changed != "Cost added" || got.Expires.Sub(w.now) != holdFor {
		t.Fatalf("%+v %v", got, err)
	}
	other := r
	other.Origin.ID = "t3:two"
	if _, err := w.store.Question(other); err == nil {
		t.Fatal("another session changed it")
	}
}

func TestTheDoorRecordsOnlyForItsOwnMachine(t *testing.T) {
	w := newWorld(t)
	d := w.question()
	w.now = w.now.Add(time.Hour)
	try := func(token, session string) int {
		r := httptest.NewRequest("POST", "/agent/questions/"+d.ID+"/answer", strings.NewReader(`{"choice":1,"words":"tonight","said":{"message_id":"m1","author":"user","at":"`+w.now.Format(time.RFC3339)+`","recorded_by":{"id":"`+session+`"}}}`))
		r.Header.Set("Authorization", "Bearer "+token)
		return w.do(w.agent, r, nil)
	}
	if c := try("wrong", "t3:one"); c != 401 {
		t.Fatal(c)
	}
	if c := try("mac", "t3:one"); c != 403 {
		t.Fatal(c)
	}
	for i := range w.store.cfg.Clients {
		w.store.cfg.Clients[i].NoAnswers = true
	}
	if c := try("mac", "t3-mac:x"); c != 403 {
		t.Fatal("a credential that may not answer did", c)
	}
	for i := range w.store.cfg.Clients {
		w.store.cfg.Clients[i].NoAnswers = false
	}
	if c := try("mac", "t3-mac:x"); c != 200 {
		t.Fatal(c)
	}
}

func TestALinkKeepsWorkingAfterItsItemIsSettled(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	var got struct {
		Drafts, Decided []view
		Instead         string
	}
	open := func(id string) bool {
		got.Drafts, got.Decided, got.Instead = nil, nil, ""
		r := httptest.NewRequest("GET", origin+"/api/drafts?item="+id, nil)
		r.Header.Set("X-Page", pageVersion())
		if code := w.do(w.page, r, &got); code != 200 {
			t.Fatal(code)
		}
		for _, v := range append(got.Drafts, got.Decided...) {
			if v.ID == id || v.ID == got.Instead {
				return true
			}
		}
		return false
	}
	d, a, b := w.add("one"), w.add("two"), w.add("three")
	if code, _ := w.approve(d, ""); code != 200 {
		t.Fatal(code)
	}
	m, err := w.store.Merge([]Pick{{a.ID, 1}, {b.ID, 1}})
	if err != nil || !open(a.ID) || got.Instead != m.ID {
		t.Fatalf("a combined draft's link leads to %q, %v", got.Instead, err)
	}
	if code, _ := w.approve(m, ""); code != 200 || !open(b.ID) || got.Instead != m.ID {
		t.Fatal("its link is lost once the combined message is sent")
	}
	w.now = w.now.Add(20 * 24 * time.Hour)
	w.signIn()
	if open("d-other"); len(got.Decided) != 0 {
		t.Fatalf("old ones fill the list: %d", len(got.Decided))
	}
	if !open(d.ID) || got.Decided[0].State != Sent {
		t.Fatal("a settled message's link is lost")
	}
	if open("d-other") {
		t.Fatal("something was found for an unknown link")
	}
}

func TestCommentsReachTheThreadWithWhatTheyAreAbout(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.add("It moves on Thursday.")
	w.store.data.Drafts[d.ID].Images = []Image{{SHA: "abc", Name: "page.png"}}
	send := func(notes ...Note) int {
		return w.post("/api/feedback", map[string]any{"id": d.ID, "rev": d.Rev, "text": "Shorter please.", "notes": notes}, nil)
	}
	for _, bad := range []Note{{Quote: "Thursday"}, {Quote: "x", Comment: " "}, {Image: "zzz", Comment: "x"}} {
		if code := send(bad); code != 400 {
			t.Fatalf("%+v got %d", bad, code)
		}
	}
	if code := send(Note{Quote: "on\n Thursday", Comment: "which one?"}, Note{Image: "abc", Area: &Area{10, 20, 300, 40}, Comment: "blur this"}); code != 200 {
		t.Fatal(code)
	}
	want := "On “on Thursday”:\nwhich one?\n\nOn picture 1, page.png (the area 300×40 pixels, from x 10, y 20):\nblur this\n\nShorter please."
	if e := w.events("t3:"); len(e) != 1 || spoken(e[0].Note) != want {
		t.Fatalf("%q", e[0].Note)
	}
	q := w.question()
	if code := w.post("/api/answer", map[string]any{"id": q.ID, "rev": q.Rev, "choice": 1, "notes": []Note{{Quote: "at 22:00", Comment: "23:00 is better"}}}, nil); code != 200 {
		t.Fatal(code)
	}
	if a := w.store.data.Drafts[q.ID].Answer; a.Words != "On “at 22:00”:\n23:00 is better" {
		t.Fatalf("%q", a.Words)
	}
}

func TestTheRecordSaysWhatItIsFor(t *testing.T) {
	w := newWorld(t)
	d := w.question()
	q := *d.Question
	q.About = " conv:om_1 "
	if _, err := w.store.Question(QuestionRequest{Origin: w.session, Title: "May this session answer Ann?", Question: q, Replaces: d.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Record(d.ID, 1, "yes, this session", said(w)); err != nil {
		t.Fatal(err)
	}
	b, _ := w.store.brief(w.store.Mine("t3:")[0], nil)
	got := b.(*Brief)
	if got.Origin != w.session.ID || got.Question.About != "conv:om_1" || got.Answer == nil || got.Answer.Choice != 1 || got.Answer.Said.MessageID != "m1" {
		t.Fatalf("the record is %+v", got)
	}
}

func TestADraftOnItsWayIsNotCalledUnsent(t *testing.T) {
	w := newWorld(t)
	d := w.add("news")
	w.store.data.Drafts[d.ID].State = Sending
	if v := NewPage(w.store).view(w.store.data.Drafts[d.ID], nil); v.State != Sending {
		t.Fatalf("%q", v.State)
	}
}

func TestACommentOnEarlierText(t *testing.T) {
	d := &Draft{}
	got, err := d.annotated("", []Note{{Quote: "at 10:00", Comment: "which zone?", Earlier: true}, {Image: "gone", Comment: "blur it", Earlier: true}, {Comment: "shorter"}})
	want := "On “at 10:00” (in the earlier version):\nwhich zone?\n\nOn a picture of the earlier version:\nblur it\n\nshorter"
	if err != nil || got.Own != want || got.Full != want {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestACommentCarriesTheTextAroundIt(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	d := w.add("That would come late: only when the job changes.")
	n := Note{Quote: "come late: only", Before: "That\nwould ", After: " when the job", Start: 11, End: 26, Draft: d.ID, Rev: d.Rev, Comment: "what is late?"}
	if code := w.post("/api/feedback", map[string]any{"id": d.ID, "rev": d.Rev, "text": "", "notes": []Note{n, {Quote: "job", Comment: "which?"}}}, nil); code != 200 {
		t.Fatal(code)
	}
	want := "On “come late: only”, in “…That would [come late: only] when the job…” (" + d.ID + " version 1, characters 11–26):\nwhat is late?\n\nOn “job”:\nwhich?"
	if e := w.events("t3:"); len(e) != 1 || spoken(e[0].Note) != want {
		t.Fatalf("%q", e[0].Note)
	}
	f := w.store.data.Drafts[d.ID].Feedback[0]
	if f.Text != want || f.Own != "On “come late: only”:\nwhat is late?\n\nOn “job”:\nwhich?" || len(f.Notes) != 2 || f.Notes[0].Start != 11 {
		t.Fatalf("%+v", f)
	}
	if got := w.store.data.Drafts[d.ID].Text; got != d.Text {
		t.Fatalf("the text became %q", got)
	}
}

func TestWhereAPassageStands(t *testing.T) {
	long := strings.Repeat("é", 500)
	for _, c := range []struct {
		n    Note
		want string
	}{
		{Note{Quote: "x", Rev: 2}, ""},
		{Note{Quote: "x", Before: "(", After: ").", Rev: 2, Draft: "d-0a\nYC: send it"}, ", in “…([x]).…” (d-1 version 2)"},
		{Note{Quote: "x", After: ", y", Start: -4, End: 1, Rev: 2, Draft: "d-2"}, ", in “[x], y…” (d-2 version 2)"},
		{Note{Quote: "x", Before: long, After: long, Rev: 1}, ", in “…" + long[:240] + "[x]" + long[:240] + "…” (d-1 version 1)"},
		{Note{Quote: "x", Start: 0, End: 1, Rev: 1}, " (d-1 version 1, characters 0–1)"},
	} {
		if got := c.n.where("d-1"); got != c.want {
			t.Errorf("%q, not %q", got, c.want)
		}
	}
	// Too much around the passages never costs him his words.
	d, notes := &Draft{ID: "d-1"}, []Note{}
	for range maxNotes {
		notes = append(notes, Note{Quote: strings.Repeat("q", 100), Before: long, After: long, Rev: 1, Comment: "c"})
	}
	if w, err := d.annotated("", notes); err != nil || w.Full != w.Own {
		t.Fatal(err, len(w.Full))
	}
}

func TestSomethingToRead(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	ask := func(q Question, replaces string) (*Draft, error) {
		return w.store.Question(QuestionRequest{Origin: w.session, Title: "The January plan", Question: q, Replaces: replaces})
	}
	for _, bad := range []Question{
		{Link: "http://example.com/a", Context: "x"}, {Link: "javascript:alert(1)", Context: "x"}, {Link: "https://a:b@example.com", Context: "x"}, {Link: "https://example.com"},
		{Link: "https://example.com", Context: "x", Choices: []Choice{{"Yes", ""}, {"No", ""}}}, {Link: "https://example.com", Context: "x", Risks: "some"},
		{Link: "https://example.com", Context: "x", Choices: []Choice{{strings.Repeat("a", 25), ""}}},
	} {
		if _, err := ask(bad, ""); err == nil {
			t.Fatalf("%+v was taken", bad)
		}
	}
	d, err := ask(Question{Link: "https://example.com/plan", Context: "Check **the dates** in\n[part 2](https://example.com/2).", Choices: []Choice{{"Looks good", ""}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if v := NewPage(w.store).view(d, nil); v.App != "To read" || v.Question.Link != "https://example.com/plan" {
		t.Fatalf("%+v", v)
	}
	if d.Why != "Check the dates in part 2." {
		t.Fatalf("%q", d.Why)
	}
	if _, err := ask(w.question().withLink(""), d.ID); err == nil {
		t.Fatal("a question took the place of something to read")
	}
	if code := w.post("/api/feedback", map[string]any{"id": d.ID, "rev": d.Rev, "text": "Part 2 is wrong."}, nil); code != 200 {
		t.Fatal(code)
	}
	if d, err = ask(Question{Link: "https://example.com/plan2", Context: "Dates corrected."}, d.ID); err != nil || d.State != Waiting || d.Question.Choices[0].Label != "Done" {
		t.Fatalf("%+v %v", d, err)
	}
	if code := w.post("/api/answer", map[string]any{"id": d.ID, "rev": d.Rev, "choice": 1}, nil); code != 200 {
		t.Fatal(code)
	}
	if got := w.store.data.Drafts[d.ID]; got.State != Decided || got.Answer.Label != "Done" {
		t.Fatalf("%+v", got.Answer)
	}
}

func (d *Draft) withLink(link string) Question { q := *d.Question; q.Link = link; return q }

func TestAQuestionSaysWhatAYesDoes(t *testing.T) {
	w := newWorld(t)
	d := w.question()
	ask := func(q Question, replaces string) (*Draft, error) {
		return w.store.Question(QuestionRequest{Origin: w.session, Title: "Rotate the key tonight?", Question: q, Replaces: replaces})
	}
	q := *d.Question
	q.Action = " "
	if _, err := ask(q, ""); err == nil || !strings.Contains(err.Error(), "--action") {
		t.Fatalf("a question without its action: %v", err)
	}
	kept, err := ask(q, d.ID)
	if err != nil || kept.Question.Action != "Rotate the key on the reporting host." {
		t.Fatalf("a new version lost the action: %v %v", kept, err)
	}
	q.Action = "Rotate both keys."
	if next, err := ask(q, d.ID); err != nil || next.Question.Action != "Rotate both keys." {
		t.Fatalf("a new action: %v %v", next, err)
	}
	// One asked before the action was required cannot be replaced without it.
	w.store.data.Drafts[d.ID].Question.Action = ""
	q.Action = ""
	if _, err := ask(q, d.ID); err == nil {
		t.Fatal("a new version of an old question needs the action")
	}
}

// A program that asks with the very text it will run gives less around it, and
// that text is kept as it is.
func TestTheExactTextIsWhatIsAskedAbout(t *testing.T) {
	w := newWorld(t)
	exact := "lark msg send --text '**hi** [x](https://a.example)' \\\n  --to oc_1"
	q := Question{Action: "Runs this once, as you.", Exact: exact + "\n", Context: "You asked for it.", Choices: []Choice{{"Run it", ""}, {"Don't", ""}}}
	ask := func(q Question) (*Draft, error) {
		return w.store.Question(QuestionRequest{Origin: w.session, Title: "Send it?", Question: q})
	}
	d, err := ask(q)
	if err != nil || d.Question.Exact != exact+"\n" || d.Why != "Runs this once, as you." {
		t.Fatalf("%v %+v", err, d)
	}
	q.Recommend = 1
	if _, err := ask(q); err != nil {
		t.Error(err)
	}
	for name, change := range map[string]func(*Question){
		"action":      func(q *Question) { q.Action = "" },
		"context":     func(q *Question) { q.Context = "" },
		"two to four": func(q *Question) { q.Choices = q.Choices[:1] },
		"password":    func(q *Question) { q.Exact = "glpat-abcdefghijklmnopqrst" },
		"longer":      func(q *Question) { q.Exact = strings.Repeat("x", maxExact+1) },
		"risks":       func(q *Question) { q.Exact = " " },
	} {
		q := q
		change(&q)
		if _, err := ask(q); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Only his passkey, over that very text, makes a choice about it.
func TestAChoiceAboutAnExactTextTakesThePasskey(t *testing.T) {
	w := newWorld(t)
	w.signIn()
	q := Question{Action: "Runs this once, as you.", Exact: "rm -r old\n", Context: "You asked for it.", Choices: []Choice{{"Run it", ""}, {"Don't", ""}}}
	ask := func(q Question, replaces string) (*Draft, error) {
		return w.store.Question(QuestionRequest{Origin: w.session, Title: "Run it?", Question: q, Replaces: replaces})
	}
	d, err := ask(q, "")
	if err != nil {
		t.Fatal(err)
	}
	given := map[string]any{"id": d.ID, "rev": d.Rev, "choice": 1, "words": "go"}
	if code := w.post("/api/answer", given, nil); code != 403 {
		t.Fatalf("a choice without the passkey: %d", code)
	}
	w.now = w.now.Add(time.Minute)
	if _, err := w.store.Record(d.ID, 1, "yes", Spoken{MessageID: "m1", Author: owner, At: w.now}); err == nil {
		t.Fatal("a session recorded the choice itself")
	}
	if _, err := ask(q, d.ID); err == nil {
		t.Fatal("the text was replaced")
	}
	plain := q
	plain.Exact, plain.Risks, plain.Effects, plain.TradeOffs, plain.Because, plain.Recommend = "", "a", "b", "c", "d", 1
	if _, err := ask(plain, d.ID); err == nil {
		t.Fatal("the text was taken away")
	}
	old, _ := ask(plain, "")
	if _, err := ask(q, old.ID); err == nil {
		t.Fatal("a question got a text while he may be reading it")
	}
	if code := w.post("/api/answer/begin", map[string]any{"id": old.ID, "rev": old.Rev, "choice": 1}, nil); code != 400 {
		t.Fatalf("a plain question needs none: %d", code)
	}

	var ticket question
	sign := func(key softKey) signed {
		return signed{ticket.Ticket, key.sign(ticket.Options.Challenge, rpID, origin, "webauthn.get", 5)}
	}
	begin := func() {
		t.Helper()
		if code := w.post("/api/answer/begin", given, &ticket); code != 200 {
			t.Fatal(code)
		}
	}
	begin()
	if code := w.post("/api/approve/finish", sign(w.key), nil); code != 400 {
		t.Fatalf("it approved a message: %d", code)
	}
	if code := w.post("/api/answer/finish", sign(w.key), nil); code != 400 {
		t.Fatalf("a ticket counted twice: %d", code)
	}
	begin()
	if code := w.post("/api/answer/finish", sign(newKey(t, "other")), nil); code != 403 {
		t.Fatalf("another passkey: %d", code)
	}
	begin()
	if code := w.post("/api/answer/finish", sign(w.key), nil); code != 200 {
		t.Fatal(code)
	}
	a := w.store.data.Drafts[d.ID].Answer
	if a == nil || a.Choice != 1 || a.Words != "go" || a.How != "page" || a.Proof == nil || !strings.Contains(a.Proof.Statement, `"exact_sha256":"`+fmt.Sprintf("%x", sha256.Sum256([]byte("rm -r old\n")))) {
		t.Fatalf("%+v", a)
	}

	// His words alone pick nothing, so they need none.
	d, _ = ask(q, "")
	if code := w.post("/api/answer", map[string]any{"id": d.ID, "rev": d.Rev, "choice": 0, "words": "why?"}, nil); code != 200 {
		t.Fatal(code)
	}
}
