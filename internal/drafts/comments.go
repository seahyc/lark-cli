package drafts

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Comment is a note the owner has shared. It stays on the item through new
// versions, with what was said under it. What is said here approves nothing.
type Comment struct {
	Note
	At       time.Time `json:"at"`
	Replies  []Remark  `json:"replies,omitempty"`
	Resolved time.Time `json:"resolved,omitzero"`
}

// Remark is one reply under a comment.
type Remark struct {
	By    string     `json:"by,omitempty"` // who wrote it, or empty for the owner
	Text  string     `json:"text"`
	Files []Attached `json:"files,omitempty"`
	At    time.Time  `json:"at"`
}

// Told is a comment as the thread hears of it, with the id it answers under.
type Told struct {
	ID    string `json:"id"`
	About string `json:"about,omitempty"`
	Text  string `json:"text"`
}

// Version is what the message said before its thread replaced it.
type Version struct {
	Rev  int       `json:"rev"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

const (
	maxComments = 200
	maxVersions = 20
)

var noteID = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)

// holders are the drafts whose comments d shows: itself, and those combined in it.
func (s *Store) holders(d *Draft) []*Draft {
	all := []*Draft{d}
	for _, id := range d.Sources {
		if one := s.data.Drafts[id]; one != nil {
			all = append(all, one)
		}
	}
	return all
}

func (d *Draft) comment(id string) *Comment {
	if i := slices.IndexFunc(d.Comments, func(c Comment) bool { return c.ID == id }); i >= 0 {
		return &d.Comments[i]
	}
	return nil
}

// comments are those shown on d. A combined message shows each of its parts' once.
func (s *Store) comments(d *Draft) []Comment {
	var out []Comment
	seen := map[string]bool{}
	for _, h := range s.holders(d) {
		for _, c := range h.Comments {
			if !seen[c.ID] {
				seen[c.ID] = true
				c.Replies = slices.Clone(c.Replies)
				out = append(out, c)
			}
		}
	}
	return out
}

// Comments are comments for a caller that does not hold the lock.
func (s *Store) Comments(d *Draft) []Comment {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.comments(d)
}

// keep puts what the owner shared on t: new comments, and replies under old
// ones. It gives back what the thread is told.
func (t *Draft) keep(w Words, at time.Time) []Told {
	var told []Told
	add := func(n Note) {
		if t.comment(n.ID) != nil || len(t.Comments) >= maxComments {
			return
		}
		c := Comment{Note: n, At: at}
		for _, more := range n.More {
			c.Replies = append(c.Replies, Remark{Text: more, At: at})
		}
		c.More = nil
		t.Comments = append(t.Comments, c)
		told = append(told, Told{ID: n.ID, About: shorten(n.Quote, 200), Text: strings.Join(append([]string{n.Comment}, n.More...), "\n")})
	}
	for _, n := range w.Notes {
		if n.On == "" {
			add(n)
		} else if c := t.comment(n.On); c != nil {
			said := append([]string{n.Comment}, n.More...)
			for i, text := range said {
				r := Remark{Text: text, At: at}
				if i == 0 {
					r.Files = n.Files
				}
				c.Replies = append(c.Replies, r)
			}
			c.Resolved = time.Time{} // a reply opens it again
			told = append(told, Told{ID: c.ID, About: shorten(c.Quote, 200), Text: strings.Join(said, "\n")})
		}
	}
	if w.Said != "" || len(w.Files) > 0 {
		add(Note{ID: newID(), Comment: w.Said, Files: w.Files, Draft: t.ID, Rev: t.Rev})
	}
	return told
}

// replyHint tells the thread how to answer under what the owner shared.
func replyHint(draft string, told []Told) string {
	if len(told) == 0 {
		return ""
	}
	out := "\n\nThese comments stay on the item. Under each, say what you changed and why, or answer it: lark draft reply " + draft + " <comment id> --text \"…\" (a reply approves and sends nothing)."
	for _, c := range told {
		about := oneLine(c.Text)
		if c.About != "" {
			about = "on “" + oneLine(c.About) + "”: " + about
		}
		out += "\n- " + c.ID + " " + shorten(about, 120)
	}
	return out
}

// answered says under each open comment that waits for one that a new version is
// there. A bot's program writes versions and nothing else.
func (d *Draft) answered(by, text string, at time.Time) {
	if text == "" {
		text = "Wrote a new version."
	}
	for i, c := range d.Comments {
		if c.Resolved.IsZero() && (len(c.Replies) == 0 || c.Replies[len(c.Replies)-1].By == "") {
			d.Comments[i].Replies = append(c.Replies, Remark{By: by, Text: text, At: at})
		}
	}
}

// Reply is the writing session's word under one of the comments on its draft.
func (s *Store) Reply(id, comment, origin, text string) error {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > maxText {
		return problem(400, "Write the reply first (at most %d characters).", maxText)
	}
	if secret.MatchString(text) {
		return problem(400, "The reply seems to contain a password, key or token.")
	}
	return s.under(id, comment, func(h *Draft, c *Comment) error {
		i := slices.IndexFunc(h.Origins, func(o Origin) bool { return o.ID == origin })
		if i < 0 {
			return errOrigin
		}
		by := h.Origins[i].Title
		if by == "" {
			by = "The thread"
		}
		c.Replies = append(c.Replies, Remark{By: by, Text: text, At: s.now()})
		return nil
	})
}

// Resolve closes a comment, or opens it again. An origin limits it to that
// session's own drafts; the owner gives none.
func (s *Store) Resolve(id, comment, origin string, resolved bool) error {
	return s.under(id, comment, func(h *Draft, c *Comment) error {
		if origin != "" && !slices.ContainsFunc(h.Origins, func(o Origin) bool { return o.ID == origin }) {
			return errOrigin
		}
		c.Resolved = time.Time{}
		if resolved {
			c.Resolved = s.now()
		}
		return nil
	})
}

// under changes one comment wherever the item keeps it.
func (s *Store) under(id, comment string, do func(*Draft, *Comment) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil {
		return errGone
	}
	found, refused := false, error(nil)
	for _, h := range s.holders(d) {
		if c := h.comment(comment); c != nil {
			if err := do(h, c); err != nil {
				refused = err
				continue
			}
			found = true
		}
	}
	switch {
	case found:
		return s.save()
	case refused != nil:
		return refused
	}
	return problem(404, "That comment is not there.")
}
