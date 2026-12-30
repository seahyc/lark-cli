package drafts

import (
	"log"
	"slices"
	"strings"
	"time"
)

// The bot's own proposals: replies it would give to people who asked it something.
// The owner can also decide them elsewhere, on a card in his chat with the bot. So
// that one request never gets two answers, the page asks the bot's program for the
// request (a claim) after the owner's passkey and before anything is sent. Without
// a clear yes nothing goes out, and the message waits for him again.

var claimWait = 20 * time.Second

// Claim is one approved message whose request the bot's program must give first.
type Claim struct {
	ID     string `json:"id"`
	Rev    int    `json:"rev"`
	Origin string `json:"origin"`
	Ref    string `json:"ref"`
	Text   string `json:"text"` // exactly what goes out, mentions as @{ou_…}
}

func (s *Store) fetches(prefix string) bool {
	return slices.ContainsFunc(s.cfg.Clients, func(c Client) bool { return c.fetches() && c.Prefix == prefix })
}

// fetches says that this client reads its outcomes with GET /agent/events, also
// when the others are woken through the queue: the queue may not know it.
func (c Client) fetches() bool { return c.Bot || c.Only == draftsOnly }

// Claims are those that wait for an answer now, and a channel that closes when anything changes.
func (s *Store) Claims(prefix string) ([]Claim, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Claim{}
	for _, d := range s.in(Sending) {
		if d.Claiming && strings.HasPrefix(d.Origins[0].ID, prefix) {
			out = append(out, Claim{d.ID, d.Rev, d.Origins[0].ID, d.Ref, d.Text})
		}
	}
	return out, s.moved
}

// Claimed answers one. An answer that comes too late counts for nothing: the
// message waits again under a new version, and the program must give the request back.
func (s *Store) Claimed(prefix, id string, rev int, yes bool, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || !strings.HasPrefix(d.Origins[0].ID, prefix) || d.State != Sending || !d.Claiming || d.Rev != rev {
		return errGone
	}
	if !yes {
		if note = shorten(note, 300); note == "" {
			note = "This request can’t be answered any more."
		}
		return s.unclaim(d, note)
	}
	d.Claiming = false
	if err := s.save(); err != nil {
		// Not on disk that it may go out now: then it must not, or a restart would call it unsent.
		d.Claiming = true
		return err
	}
	return nil
}

func (s *Store) unclaim(d *Draft, why string) error {
	d.Claiming = false
	return s.stop(d, why+" Nothing was sent.")
}

// claim waits for the answer. When it is no, or none, d waits for the owner again.
func (s *Store) claim(d *Draft) (bool, error) {
	stop := time.After(claimWait)
	for {
		s.mu.Lock()
		if d.State != Sending || !d.Claiming {
			yes := d.State == Sending
			s.mu.Unlock()
			return yes, nil
		}
		moved := s.moved
		s.mu.Unlock()
		select {
		case <-moved:
		case <-stop:
			s.mu.Lock()
			defer s.mu.Unlock()
			if d.State != Sending || !d.Claiming { // it came at the last moment
				return d.State == Sending, nil
			}
			log.Printf("%s: no claim within %s", d.ID, claimWait)
			return false, s.unclaim(d, s.cfg.SenderName+" didn’t answer in time.")
		}
	}
}
