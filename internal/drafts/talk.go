package drafts

import (
	"log"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
)

// Said is one message of the conversation around a draft.
type Said struct {
	ID   string    `json:"id"`
	From string    `json:"from"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`

	Link      string     `json:"link,omitempty"`     // opens it in Lark
	Pictures  []string   `json:"pictures,omitempty"` // Lark's keys
	Reactions []Reaction `json:"reactions,omitempty"`
	Began     bool       `json:"began,omitempty"` // the thread hangs under this one
	Left      int        `json:"left,omitempty"`  // messages between the one before and this that are not here
}

// Reaction is an emoji under a message, by Lark's name for it, and how many gave it.
type Reaction struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// talk is what was said around one draft when it was last looked at.
type talk struct {
	said   []Said
	at     time.Time
	failed bool // the last look did not work
}

const (
	talkEvery = 5 * time.Minute  // for a draft nobody has open
	talkFresh = 20 * time.Second // for one the owner opens
	talkWait  = 2500 * time.Millisecond
	oldAfter  = 24 * time.Hour
)

// close says whether what others write there bears on the draft: it answers in a
// thread, or the chat is a private one. A busy group goes on about other things.
func (d *Draft) close() bool { return d.Payload.ParentID != "" || d.To.Members <= 3 }

// since are the messages that came after the draft was written.
func (d *Draft) since(said []Said) (out []Said) {
	for _, m := range said {
		if m.At.After(d.Updated) {
			out = append(out, m)
		}
	}
	return out
}

// talkOf is the conversation a message would join, as Lark has it now.
func (s *Store) talkOf(d *Draft) ([]Said, error) {
	if d.Payload.Outside != nil {
		return s.heardOf(d.ID)
	}
	said, err := s.lark.Talk(d.Payload.ChatID, d.Payload.ParentID)
	said = slices.Clone(said)
	for i := range said {
		if said[i].From == "" {
			said[i].From = s.cfg.SenderName
		}
	}
	return said, err
}

// listen reads the conversation around a draft again if that was not done within
// maxAge. When Lark does not answer in time, what was known stands.
func (s *Store) listen(id string, maxAge time.Duration) []Said {
	s.mu.Lock()
	d, have := s.data.Drafts[id], s.talks[id]
	if d == nil || !d.open() || d.Payload.ChatID == "" {
		s.mu.Unlock()
		return nil
	}
	if have != nil && s.now().Sub(have.at) < maxAge {
		s.mu.Unlock()
		return have.said
	}
	about := clone(d)
	s.mu.Unlock()

	done := make(chan []Said, 1)
	go func() {
		said, err := s.talkOf(about)
		s.mu.Lock()
		defer s.mu.Unlock()
		old := s.talks[id]
		if err != nil {
			log.Printf("%s: its conversation could not be read", id)
			if old == nil {
				old = &talk{}
			}
			s.talks[id] = &talk{old.said, s.now(), true}
			if !old.failed {
				s.touch()
			}
		} else {
			s.talks[id] = &talk{said: said, at: s.now()}
			if old == nil || old.failed || !reflect.DeepEqual(old.said, said) {
				s.touch()
			}
		}
		done <- s.talks[id].said
	}()
	select {
	case said := <-done:
		return said
	case <-time.After(talkWait):
	}
	if have != nil {
		return have.said
	}
	return nil
}

func last(said []Said) string {
	if len(said) == 0 {
		return ""
	}
	return said[len(said)-1].ID
}

// Listen keeps up with the conversations around the drafts that wait.
func (s *Store) Listen() {
	s.mu.Lock()
	ids := []string{}
	for _, d := range s.in(Waiting, Held, Changes, Scheduled) {
		ids = append(ids, d.ID)
	}
	for id := range s.talks {
		if d := s.data.Drafts[id]; d == nil || !d.open() {
			delete(s.talks, id)
		}
	}
	for id := range s.wheres {
		if d := s.data.Drafts[id]; d == nil || !d.open() {
			delete(s.wheres, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.mu.Lock()
		most := talkEvery
		if d := s.data.Drafts[id]; d != nil && d.Payload.Outside != nil {
			most = 0 // already read, by its machine
		}
		s.mu.Unlock()
		await(s.locate(id, talkEvery))
		said := s.listen(id, most)
		s.mu.Lock()
		if d := s.data.Drafts[id]; d != nil && d.State == Scheduled && !d.atOnce() {
			if _, err := s.wroteFirst(d, said); err != nil {
				log.Printf("error: %v", err)
			}
		}
		s.mu.Unlock()
	}
}

// Overtaken refuses an approval when somebody wrote in the conversation after the
// last message the owner's page showed him. It does not stop him when Lark is slow.
func (s *Store) Overtaken(id, seen string) error {
	said := s.listen(id, 0)
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil {
		return nil
	}
	return d.overtaken(said, seen)
}

func (d *Draft) overtaken(said []Said, seen string) error {
	if !d.close() {
		return nil
	}
	after := d.since(said)
	if len(after) == 0 || last(after) == seen {
		return nil
	}
	return problem(409, "%s wrote there just now. Read it, then approve if the message still fits.", after[len(after)-1].From)
}

// picture is one that a message in the conversation around a draft shows. It
// stays at Lark: the page gets it when it draws it.
func (s *Store) picture(id, message, key string) (raw []byte, kind string, err error) {
	s.mu.Lock()
	t := s.talks[id]
	known := t != nil && slices.ContainsFunc(t.said, func(m Said) bool { return m.ID == message && slices.Contains(m.Pictures, key) })
	s.mu.Unlock()
	if !known {
		return nil, "", problem(404, "That picture is not here.")
	}
	if raw, err = s.lark.Picture(message, key); err != nil {
		return nil, "", err
	}
	if kind = http.DetectContentType(raw); !strings.HasPrefix(kind, "image/") {
		return nil, "", problem(404, "That is not a picture.")
	}
	return raw, kind, nil
}
