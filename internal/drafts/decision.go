package drafts

import (
	"cmp"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// A decision is an item without a message: a question a session needs answered.
// The owner picks a choice on the page, or says it in the asking tool and a
// session records those words. Both leave the same record, and only one does.

// Decided is the state of a question that has its answer.
const Decided = "answered"

const (
	maxPart    = 3000 // characters in one part of a question
	maxExact   = 20000
	maxTitle   = 120
	maxLabel   = 80
	maxDone    = 24 // it is a button
	recordsFor = 366 * 24 * time.Hour
)

// Question is what the owner needs to decide without reading anything else.
type Question struct {
	// Action is exactly what happens on a yes, shown first. A new version keeps it
	// unless it says another. Questions asked before it was required have none.
	Action string `json:"action,omitempty"`
	// Exact is the very text the answer is about, such as a command a program runs
	// on a yes: shown in full as it is, never as markup. The program that asks with
	// it wrote the rest too, so only the action and the context have to be there.
	Exact     string   `json:"exact,omitempty"`
	Context   string   `json:"context"`
	Risks     string   `json:"risks"`   // and how they are handled
	Effects   string   `json:"effects"` // second-order
	TradeOffs string   `json:"trade_offs"`
	Choices   []Choice `json:"choices"`
	Recommend int      `json:"recommend"` // counted from 1
	Because   string   `json:"because"`
	// About names what the answer is for, as the tool that acts on it knows it:
	// that tool acts on no other question's answer. The owner sees it.
	About string `json:"about,omitempty"`
	// Link is the document or page he is asked to read or review. Such an item has
	// one choice, that he is done, and only the context has to be there.
	Link string `json:"link,omitempty"`
}

type Choice struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// Answer is the record of a decision.
type Answer struct {
	Choice int        `json:"choice,omitempty"` // counted from 1; none when his words are the answer
	Label  string     `json:"label,omitempty"`
	Words  string     `json:"words,omitempty"` // his own, exactly
	Full   string     `json:"full,omitempty"`  // with where the passages he commented on stand
	Notes  []Note     `json:"notes,omitempty"`
	Files  []Attached `json:"files,omitempty"`
	By     string     `json:"by"`
	At     time.Time  `json:"at"`
	How    string     `json:"how"` // "page", or "said" to a session
	Said   *Spoken    `json:"said,omitempty"`
}

// Spoken is the message he answered with, as the tool it was typed in has it.
type Spoken struct {
	MessageID string    `json:"message_id"`
	Author    string    `json:"author"` // the tool's own field for who wrote it, not anything in the text
	At        time.Time `json:"at"`
	URL       string    `json:"url,omitempty"`
	Recorded  Origin    `json:"recorded_by"`
}

const owner = "user" // Author, when the owner typed it himself

type QuestionRequest struct {
	Origin   Origin    `json:"origin"`
	Title    string    `json:"title"`
	Question Question  `json:"question"`
	Due      time.Time `json:"due,omitzero"`
	Replaces string    `json:"replaces,omitempty"`
	Changed  string    `json:"changed,omitempty"`
}

// noAction is what a question without its action is told.
const noAction = "Say exactly what happens on a yes (--action): what is changed, run, sent, bought or deleted, on which system, by whom and when, how it is undone, and what is not included."

func (q *Question) check(title string) error {
	if q.Link = strings.TrimSpace(q.Link); q.Link != "" {
		return q.checkReview(title)
	}
	parts := []struct {
		name string
		text *string
		max  int
	}{
		{"title", &title, maxTitle}, {"context", &q.Context, maxPart}, {"risks and how they are handled", &q.Risks, maxPart},
		{"second-order effects", &q.Effects, maxPart}, {"trade-offs", &q.TradeOffs, maxPart}, {"reason for the recommendation", &q.Because, maxPart},
	}
	for i := range q.Choices {
		parts = append(parts, struct {
			name string
			text *string
			max  int
		}{fmt.Sprintf("choice %d", i+1), &q.Choices[i].Label, maxLabel})
		q.Choices[i].Detail = strings.TrimSpace(q.Choices[i].Detail)
		if utf8.RuneCountInString(q.Choices[i].Detail) > maxWhy || secret.MatchString(q.Choices[i].Detail) {
			return problem(400, "Explain choice %d in at most %d characters, without secrets.", i+1, maxWhy)
		}
	}
	q.About = strings.Join(strings.Fields(q.About), " ")
	if utf8.RuneCountInString(q.About) > maxTitle || secret.MatchString(q.About) {
		return problem(400, "Name what the answer is for in at most %d characters, without secrets.", maxTitle)
	}
	switch q.Action = strings.TrimSpace(q.Action); {
	case utf8.RuneCountInString(q.Action) > maxPart:
		return problem(400, "The action is longer than %d characters.", maxPart)
	case secret.MatchString(q.Action):
		return problem(400, "The action seems to contain a password, key or token.")
	}
	switch q.Exact = strings.TrimSpace(q.Exact); {
	case utf8.RuneCountInString(q.Exact) > maxExact:
		return problem(400, "The exact text is longer than %d characters.", maxExact)
	case secret.MatchString(q.Exact):
		return problem(400, "The exact text seems to contain a password, key or token.")
	}
	optional := map[*string]bool{}
	if q.Exact != "" {
		optional = map[*string]bool{&q.Risks: true, &q.Effects: true, &q.TradeOffs: true, &q.Because: true}
	}
	var missing []string
	for _, p := range parts {
		*p.text = strings.TrimSpace(*p.text)
		switch {
		case *p.text == "" && optional[p.text]:
		case *p.text == "":
			missing = append(missing, p.name)
		case utf8.RuneCountInString(*p.text) > p.max:
			return problem(400, "The %s is longer than %d characters.", p.name, p.max)
		case secret.MatchString(*p.text):
			return problem(400, "The %s seems to contain a password, key or token.", p.name)
		}
	}
	if len(missing) > 0 {
		return problem(400, "The owner decides from this alone. Still missing: %s.", strings.Join(missing, ", "))
	}
	if len(q.Choices) < 2 || len(q.Choices) > 4 {
		return problem(400, "Give two to four choices.")
	}
	if q.Recommend == 0 && q.Exact != "" {
		return nil
	}
	if q.Recommend < 1 || q.Recommend > len(q.Choices) {
		return problem(400, "Say which choice you recommend, by its number.")
	}
	return nil
}

func (q *Question) checkReview(title string) error {
	u, err := url.Parse(q.Link)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(q.Link) > 2000 {
		return problem(400, "Give the https link the owner can open.")
	}
	if len(q.Choices) == 0 {
		q.Choices = []Choice{{Label: "Done"}}
	}
	q.Context, q.Recommend = strings.TrimSpace(q.Context), 1
	switch label := strings.TrimSpace(q.Choices[0].Label); {
	case len(q.Choices) > 1 || q.Choices[0].Detail != "" || q.Action+q.Exact+q.Risks+q.Effects+q.TradeOffs+q.Because != "":
		return problem(400, "Something to read has a link, the context and one button. To let the owner choose, ask a question.")
	case label == "" || utf8.RuneCountInString(label) > maxDone:
		return problem(400, "Say in at most %d characters what the owner is done with.", maxDone)
	case title == "" || q.Context == "":
		return problem(400, "Say what it is, why the owner should read it and what to look for.")
	case utf8.RuneCountInString(title) > maxTitle || utf8.RuneCountInString(q.Context) > maxPart || utf8.RuneCountInString(q.About) > maxTitle:
		return problem(400, "At most %d characters for the title and %d for the context.", maxTitle, maxPart)
	case secret.MatchString(strings.Join([]string{title, q.Context, label, q.About, q.Link}, "\n")):
		return problem(400, "It seems to contain a password, key or token.")
	default:
		q.Choices[0].Label = label
	}
	return nil
}

// text is the question in a few lines, for whoever hears what became of it.
func (q *Question) text(title string) string {
	if q.Link != "" {
		return title + "\n" + q.Link
	}
	lines := []string{title}
	for i, c := range q.Choices {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, c.Label))
	}
	return strings.Join(lines, "\n")
}

var marks = regexp.MustCompile(`\*\*(.+?)\*\*|\[([^\]]+)\]\([^)\s]+\)`)

// Question keeps a question for the owner, or a new version of one.
func (s *Store) Question(r QuestionRequest) (*Draft, error) {
	r.Title = strings.Join(strings.Fields(r.Title), " ")
	q := r.Question
	q.Choices = slices.Clone(q.Choices)
	if err := q.check(r.Title); err != nil {
		return nil, err
	}
	changed := shorten(r.Changed, 200)
	if secret.MatchString(changed) {
		return nil, problem(400, "The note on what changed seems to contain a password, key or token.")
	}
	write := func(d *Draft) {
		d.Question, d.To = &q, Place{Name: r.Title}
		d.Text = q.text(r.Title)
		if q.Recommend > 0 && q.Because != "" {
			d.Why = "Recommended: " + q.Choices[q.Recommend-1].Label
		} else {
			d.Why = shorten(oneLine(marks.ReplaceAllString(q.Action, "$1$2")), 160)
		}
		if q.Link != "" {
			d.Why = shorten(oneLine(marks.ReplaceAllString(q.Context, "$1$2")), 160)
		}
		d.Due, d.Changed, d.Updated = r.Due, changed, s.now()
	}
	if r.Replaces != "" {
		return s.change(r.Replaces, 0, by(r.Origin.ID), func(d *Draft) error {
			if d.Question == nil {
				return problem(400, "That is a message. Use replace for it.")
			}
			if (d.Question.Link == "") != (q.Link == "") {
				return problem(400, "A question and something to read do not replace each other. Withdraw it and add the other.")
			}
			if q.Link == "" && q.Action == "" {
				if q.Action = d.Question.Action; q.Action == "" {
					return problem(400, noAction)
				}
			}
			if d.State == Changes || d.State == Waiting {
				d.State, d.Expires = Waiting, s.now().Add(holdFor)
			}
			write(d)
			return nil
		})
	}
	if q.Link == "" && q.Action == "" {
		return nil, problem(400, noAction)
	}
	d := &Draft{ID: newID(), Rev: 1, State: Waiting, Origins: []Origin{r.Origin}, Created: s.now(), Expires: s.now().Add(holdFor)}
	write(d)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.in(Waiting, Changes, Held)) >= maxWaiting {
		return nil, problem(429, "%d items already wait for the owner.", maxWaiting)
	}
	s.data.Drafts[d.ID] = d
	return clone(d), s.save()
}

// Answer records the owner's choice from the page.
func (s *Store) Answer(id string, rev, choice int, words Words) error {
	_, err := s.settle(id, rev, choice, words, nil)
	return err
}

// Record keeps an answer the owner typed to a session. The words count only if
// the tool says he wrote them, and only for the question as it stood by then.
func (s *Store) Record(id string, choice int, words string, said Spoken) (*Draft, error) {
	said.At = said.At.UTC()
	if said.Author != owner {
		return nil, problem(403, "The owner did not type that message, so it answers nothing.")
	}
	if said.MessageID == "" || strings.TrimSpace(words) == "" {
		return nil, problem(400, "Name the message and quote the owner's words from it.")
	}
	return s.settle(id, 0, choice, plain(words), &said)
}

func (s *Store) settle(id string, rev, choice int, w Words, said *Spoken) (*Draft, error) {
	words, full := strings.TrimSpace(w.Own), strings.TrimSpace(w.Full)
	if utf8.RuneCountInString(words) > maxText {
		return nil, problem(400, "The answer is longer than %d characters.", maxText)
	}
	if secret.MatchString(words) {
		return nil, problem(400, "The answer seems to contain a password, key or token. Share it through the vault instead.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	switch {
	case d == nil || d.Question == nil:
		return nil, problem(404, "There is no such question.")
	case d.Answer != nil:
		return nil, problem(409, "That was already answered: %s", d.Answer.brief())
	case !d.pending() || !s.now().Before(d.Expires):
		return nil, errGone
	case rev != 0 && d.Rev != rev:
		return nil, problem(409, "The question changed since you opened it. Read it again, then answer.")
	case choice < 0 || choice > len(d.Question.Choices):
		return nil, problem(400, "There is no choice %d.", choice)
	case choice == 0 && words == "":
		return nil, problem(400, "Pick a choice or write your answer.")
	case said != nil && !said.At.After(d.Updated):
		return nil, problem(409, "That message came before this version of the question, so it cannot answer it.")
	case said != nil && said.At.After(s.now().Add(time.Minute)):
		return nil, problem(400, "That message is from the future.")
	}
	a := &Answer{Choice: choice, Words: words, By: s.cfg.ownerName(), At: s.now(), How: "page", Said: said}
	a.Files = w.Files
	if a.Notes = w.Notes; full != words {
		a.Full = full
	}
	if choice > 0 {
		a.Label = d.Question.Choices[choice-1].Label
	}
	if said != nil {
		a.How, a.At = "said", said.At
	}
	d.Answer = a
	d.State, d.Note, d.Decided = Decided, a.brief(), s.now()
	var told []Told
	if said == nil { // written on the page, so it stands there to be answered
		told = d.keep(w, s.now())
	}
	log.Printf("%s %s, %s", d.ID, Decided, a.How)
	if said == nil || said.Recorded.ID != d.Origins[0].ID { // who recorded it knows
		s.tell(d, Event{State: Decided, To: d.To, Note: d.Note + replyHint(d.ID, told), Text: d.Text, Answer: a, Comments: told})
	}
	return clone(d), s.save()
}

func (a *Answer) brief() string {
	words := cmp.Or(a.Full, a.Words)
	switch {
	case a.Choice == 0:
		return words
	case words == "":
		return fmt.Sprintf("%d. %s", a.Choice, a.Label)
	}
	return fmt.Sprintf("%d. %s\n%s", a.Choice, a.Label, words)
}

func (c *Config) ownerName() string {
	if c.OwnerName == "" {
		return "the owner"
	}
	return c.OwnerName
}
