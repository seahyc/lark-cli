package drafts

import (
	"log"
	"time"
)

// Said is one message of the conversation around a draft.
type Said struct {
	ID   string    `json:"id"`
	From string    `json:"from"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// talk is what was said around one draft when it was last looked at.
type talk struct {
	said []Said
	at   time.Time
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

// listen reads the conversation around a draft again if that was not done within
// maxAge. When Lark does not answer in time, what was known stands.
func (s *Store) listen(id string, maxAge time.Duration) []Said {
	s.mu.Lock()
	d, have := s.data.Drafts[id], s.talks[id]
	if d == nil || !d.pending() || d.Payload.ChatID == "" {
		s.mu.Unlock()
		return nil
	}
	if have != nil && s.now().Sub(have.at) < maxAge {
		s.mu.Unlock()
		return have.said
	}
	chat, parent := d.Payload.ChatID, d.Payload.ParentID
	s.mu.Unlock()

	done := make(chan []Said, 1)
	go func() {
		said, err := s.lark.Talk(chat, parent)
		s.mu.Lock()
		defer s.mu.Unlock()
		old := s.talks[id]
		if err != nil {
			log.Printf("%s: its conversation could not be read", id)
			if old == nil {
				old = &talk{}
			}
			s.talks[id] = &talk{old.said, s.now()}
		} else {
			for i := range said {
				if said[i].From == "" {
					said[i].From = s.cfg.SenderName
				}
			}
			s.talks[id] = &talk{said, s.now()}
			if old == nil || last(old.said) != last(said) {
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
	for _, d := range s.in(Waiting, Held, Changes) {
		ids = append(ids, d.ID)
	}
	for id := range s.talks {
		if d := s.data.Drafts[id]; d == nil || !d.pending() {
			delete(s.talks, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.listen(id, talkEvery)
	}
}

// Overtaken refuses an approval when somebody wrote in the conversation after the
// last message the owner's page showed him. It does not stop him when Lark is slow.
func (s *Store) Overtaken(id, seen string) error {
	said := s.listen(id, 0)
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || !d.close() {
		return nil
	}
	after := d.since(said)
	if len(after) == 0 || last(after) == seen {
		return nil
	}
	return problem(409, "%s wrote there just now. Read it, then approve if the message still fits.", after[len(after)-1].From)
}
