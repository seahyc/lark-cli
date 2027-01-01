package drafts

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"time"
)

// Send later: the owner's passkey approves one text for one time. When the time
// comes the conversation is read once more. The message goes out only when
// nobody wrote there since he approved it; else, or when it is much too late, it
// waits for him again.

const (
	lateMost = 30 * time.Minute // later than this it is not sent, and he is asked again
	farthest = 30 * 24 * time.Hour
	lateLook = 5 * time.Second
)

// checkAt accepts a time to send at; none at all means now.
func (s *Store) checkAt(at time.Time) error {
	switch now := s.now(); {
	case at.IsZero():
		return nil
	case !at.After(now):
		return problem(400, "That time has passed. Choose a later one.")
	case at.Sub(now) > farthest:
		return problem(400, "Choose a time within the next 30 days.")
	}
	return nil
}

// Baseline reads the conversation at the moment of an approval for later. What
// comes after the newest message in it stops the send. Without it nothing can be
// scheduled, because nobody could say later what is new.
func (s *Store) Baseline(id, seen string) (newest time.Time, err error) {
	s.mu.Lock()
	d := s.data.Drafts[id]
	if d == nil {
		s.mu.Unlock()
		return newest, errGone
	}
	d = clone(d)
	s.mu.Unlock()
	if d.Payload.ChatID == "" {
		return newest, nil // the group does not exist yet
	}
	said, err := s.talkOf(d)
	if err != nil && d.Payload.Outside != nil {
		if machine := s.offline(d); machine != "" {
			return newest, problem(503, "The %s is offline, and only it can send this. It stays here until then.", machine)
		}
		return newest, problem(503, "%s can’t be read just now. Try again in a moment.", d.app())
	}
	if err != nil {
		log.Printf("%s: its conversation could not be read", id)
		return newest, problem(503, "%s can’t be read just now, so this can’t be scheduled. Try again, or send it now.", d.app())
	}
	if err := d.overtaken(said, seen); err != nil {
		return newest, err
	}
	for _, m := range said {
		if m.At.After(newest) {
			newest = m.At
		}
	}
	return newest, nil
}

// Schedule keeps an approved draft until its time. Only the page calls it, with a
// verified proof that names the time.
func (s *Store) Schedule(id string, rev int, hash, own string, at, newest time.Time, proof Proof) (*Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.check(id, rev, hash, own)
	if err != nil {
		return nil, err
	}
	if d.Bot {
		return nil, problem(400, "A reply that %s proposed goes out at once or not at all.", s.cfg.SenderName)
	}
	if d.Payload.Outside != nil && at.IsZero() {
		at = proof.At // its courier takes it at once
	} else if err := s.checkAt(at); err != nil {
		return nil, err
	}
	was := *d
	d.Away = nil
	for _, t := range s.tags(&was) {
		if t.Away { // he saw that
			d.Away = append(d.Away, t.ID)
		}
	}
	d.State, d.SendAt, d.Newest, d.Own, d.Proof, d.Stopped = Scheduled, at, newest, own, &proof, ""
	if err := s.save(); err != nil {
		*d = was
		return nil, err
	}
	log.Printf("%s %s", d.ID, Scheduled)
	return clone(d), nil
}

// unapprove makes a scheduled draft one that nobody has approved. Its time stays
// as a proposal.
func (d *Draft) unapprove() {
	d.State, d.Proof, d.Own, d.Newest = Waiting, nil, "", time.Time{}
}

// Cancel takes the owner's approval back. He knows it waits again, so the notice
// lists it without making his phone ring.
func (s *Store) Cancel(id string, rev int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || d.State != Scheduled {
		return errGone
	}
	if d.Rev != rev {
		return errChanged
	}
	d.unapprove()
	d.SendAt, d.Expires = time.Time{}, s.now().Add(Lifetime)
	d.Rev++
	if n := s.data.Notice; n != nil && n.Items != nil {
		n.Items = append(slices.DeleteFunc(slices.Clone(n.Items), func(o noted) bool { return o.ID == id }), noted{ID: id, At: s.now()})
	}
	s.knows(id)
	return s.save()
}

// stop asks the owner again instead of sending. The notice tells him once.
func (s *Store) stop(d *Draft, why string) error {
	d.unapprove()
	d.Stopped, d.Expires = why, s.now().Add(Lifetime)
	s.untell(d.ID)
	d.Rev++
	log.Printf("%s stopped", d.ID)
	return s.save()
}

// wroteFirst stops a scheduled draft when somebody, whoever it is, wrote in its
// conversation after the approval.
func (s *Store) wroteFirst(d *Draft, said []Said) (bool, error) {
	i := slices.IndexFunc(said, func(m Said) bool { return m.At.After(d.Newest) })
	if i < 0 {
		return false, nil
	}
	who := said[i].From
	if isOwner(who, s.cfg.OwnerName) {
		who = "You"
	}
	return true, s.stop(d, fmt.Sprintf("%s wrote there first, so this does not go out at %s.", who, clock(d.SendAt, s.now())))
}

// SendDue sends the scheduled drafts whose time has come.
func (s *Store) SendDue() (err error) {
	s.mu.Lock()
	var due []*Draft
	for _, d := range s.in(Scheduled) {
		if !s.now().Before(d.SendAt) && d.Payload.Outside == nil {
			due = append(due, clone(d))
		}
	}
	s.mu.Unlock()
	for _, d := range due {
		err = errors.Join(err, s.sendDue(d))
	}
	return err
}

func (s *Store) sendDue(was *Draft) error {
	var said []Said
	var unread error
	if was.Payload.ChatID != "" {
		where := s.locate(was.ID, talkEvery)
		said, unread = s.talkOf(was)
		await(where)
	}
	s.mu.Lock()
	d := s.data.Drafts[was.ID]
	if d == nil || d.State != Scheduled || d.Rev != was.Rev || d.Proof == nil || d.Proof.Statement != was.Proof.Statement {
		s.mu.Unlock()
		return nil // he or its thread changed it meanwhile
	}
	if late, err := s.tooLate(d); late {
		s.mu.Unlock()
		return err
	}
	if unread != nil {
		s.mu.Unlock()
		return nil // asked again in a moment, until it is too late
	}
	if stopped, err := s.wroteFirst(d, said); stopped {
		s.mu.Unlock()
		return err
	}
	if who := s.left(d); who != "" {
		defer s.mu.Unlock()
		return s.stop(d, who+" is tagged and has left the chat since you approved it.")
	}
	d.State = Sending
	if err := s.save(); err != nil {
		d.State = Scheduled
		s.mu.Unlock()
		return err
	}
	approved := clone(d)
	s.mu.Unlock()
	_, err := s.post(d, approved, true)
	return err
}
