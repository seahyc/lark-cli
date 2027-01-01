package drafts

import (
	"fmt"
	"strings"
	"time"
)

// A draft that waits for its thread, on hold or for a new version, has a time to
// be looked at again. At that time the thread is told to act. After a second
// check that it missed or moved, the decision goes back to the owner, who can
// send it as it is, drop it, or wait until a date. Nothing is sent or dropped by
// itself. The bot's own proposals are left to the bot.

const (
	checkChanges = 30 * time.Minute // for a new version, and for what had no time before
	checkGrace   = 30 * time.Minute // after the thread was told, before the check counts as missed
	checkMost    = holdFor
	checkLimit   = 2 // missed and moved checks, and then the owner decides

	CheckDue = "check due" // events, not states: the draft stays as it is
	Returned = "stuck"     // it is the owner's to decide again
)

var zone = time.FixedZone("SGT", 8*60*60)

// Stuck is why a draft came back to the owner.
type Stuck struct {
	At  time.Time `json:"at"`
	Was string    `json:"was"` // what it waited for
}

// waitsForThread says that somebody other than the owner has to act: a thread
// put it on hold, or has to write a new version.
func (d *Draft) waitsForThread() bool {
	return !d.Bot && (d.State == Held && d.Until != "" || d.State == Changes)
}

// fresh starts the count again, after the owner has said something about it.
func (d *Draft) freshCheck() {
	d.Check, d.Told, d.Missed, d.Moved, d.Progress, d.Recommend, d.Stuck = time.Time{}, false, 0, 0, "", "", nil
}

// waitedFor is what the draft waits for, in words.
func (d *Draft) waitedFor() string {
	if d.State == Changes {
		return "a new version with the changes you asked for"
	}
	return d.Until
}

// Chase gives every draft that waits for its thread a check time, tells the
// threads whose time has come, and hands back to the owner what stayed stuck.
func (s *Store) Chase() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, changed := s.now(), false
	for _, d := range s.in(Held, Changes) {
		switch {
		case !d.waitsForThread():
			continue
		case d.Check.IsZero():
			d.Check, d.Told = now.Add(checkChanges), false
		case now.Before(d.Check):
			continue
		case !d.Told:
			d.Told = true
			s.tellAt(d, d.Origins[0].ID, CheckDue, d.dueNote())
		case now.Before(d.Check.Add(checkGrace)):
			continue
		default:
			if d.Missed++; d.Missed+d.Moved >= checkLimit {
				s.handBack(d)
			} else {
				d.Check = now
				s.tellAt(d, d.Origins[0].ID, CheckDue, d.dueNote())
			}
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return s.save()
}

// tellAt queues an event about t for one session.
func (s *Store) tellAt(t *Draft, origin, state, note string) {
	s.tell(t, Event{State: state, To: t.To, Note: note, Text: t.Readable()})
	s.data.Events[len(s.data.Events)-1].Origin = origin
}

func (d *Draft) dueNote() string {
	again := "lark draft replace " + d.ID + ` --text "…"`
	if d.Question != nil {
		again = "lark draft ask --replaces " + d.ID + " …"
	}
	release := ""
	if d.State == Held {
		release = fmt.Sprintf("\n- what it waited for has happened: lark draft release %s --why \"…\" (the owner still approves it)", d.ID)
	}
	return fmt.Sprintf(`The check time is here. It is waiting for: %s. Act now, one of:%s
- write the new version: %s
- it is not needed any more: lark draft withdraw %s
- it needs more time: lark draft hold %s --check "YYYY-MM-DD HH:MM" --moved "what moved since" [--recommend "what you would do"]
After a second missed or moved check it goes back to the owner to decide. (Missed %d, moved %d so far.)`, d.waitedFor(), release, again, d.ID, d.ID, d.Missed, d.Moved)
}

// handBack puts a stuck draft in front of the owner again.
func (s *Store) handBack(d *Draft) {
	was := d.waitedFor()
	d.Stuck = &Stuck{At: s.now(), Was: was}
	d.State, d.Until, d.Check, d.Told, d.Expires = Waiting, "", time.Time{}, false, s.now().Add(holdFor)
	d.Rev++
	note := fmt.Sprintf(`It is back with the owner to decide: send it as it is, drop it, or wait until a date. It was waiting for: %s. Checks missed %d, moved %d.
Say what you would do, and why, in one or two sentences: lark draft recommend %s --text "…"
Do not send it, drop it or put it on hold again yourself.`, was, d.Missed, d.Moved, d.ID)
	s.tellAt(d, d.Origins[0].ID, Returned, note)
	if lead := s.cfg.Lead; lead != "" && lead != d.Origins[0].ID {
		s.tellAt(d, lead, Returned, fmt.Sprintf("A decision is stuck; the thread that wrote it is %q (%s). Find out what blocks it and help it to a conclusion.\n%s", d.Origins[0].Title, d.Origins[0].ID, note))
	}
}

func checkWords(what, text string) (string, error) {
	text = shorten(text, 300)
	if secret.MatchString(text) {
		return "", problem(400, "The %s seems to contain a password, key or token.", what)
	}
	return text, nil
}

func (s *Store) checkTime(at time.Time) error {
	if at.IsZero() {
		return problem(400, "Say when to look at it again: --check \"2026-01-31 16:00\" (lark update, if this one has no --check).")
	}
	if !at.After(s.now()) || at.After(s.now().Add(checkMost)) {
		return problem(400, "The check time must be in the future, and within %d days.", int(checkMost.Hours()/24))
	}
	return nil
}

// SetAside is a session holding its own draft until something has happened, with
// a time to look again. Giving a new time needs what moved since. A new version
// stays on hold.
func (s *Store) SetAside(id, origin, until string, check time.Time, moved, recommend string) (*Draft, error) {
	until, e1 := checkWords("condition", until)
	moved, e2 := checkWords("note on what moved", moved)
	recommend, e3 := checkWords("recommendation", recommend)
	for _, err := range []error{e1, e2, e3, s.checkTime(check)} {
		if err != nil {
			return nil, err
		}
	}
	stuck := false
	if _, err := s.change(id, 0, by(origin), func(d *Draft) error {
		if d.Stuck != nil {
			return problem(409, "It is back with the owner to decide. Say what you would do: lark draft recommend %s --text \"…\"", d.ID)
		}
		// A session that has to write a new version may put it on hold instead; that is not a moved check.
		again := d.State == Held && d.Until != "" || d.State == Changes && until == ""
		if again && moved == "" {
			return problem(400, "It has a check time already. Say what moved: --moved \"…\".")
		}
		if !again && until == "" {
			return problem(400, "Say what must happen before it can go out: --until \"…\".")
		}
		if again {
			d.Moved, d.Progress = d.Moved+1, moved
		}
		if until != "" {
			d.State, d.Until, d.Expires = Held, until, s.now().Add(holdFor)
		}
		if recommend != "" {
			d.Recommend = recommend
		}
		d.Check, d.Told = check, false
		stuck = !d.Bot && d.Moved+d.Missed >= checkLimit
		return nil
	}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if stuck && d.waitsForThread() {
		s.handBack(d)
	}
	return clone(d), s.save()
}

// Release is a session saying that what its draft waited for has happened. The
// draft waits for the owner again; nothing is sent.
func (s *Store) Release(id, origin, why string) (*Draft, error) {
	why, err := checkWords("reason", why)
	if err != nil {
		return nil, err
	}
	if why == "" {
		return nil, problem(400, "Say what happened: --why \"…\".")
	}
	return s.change(id, 0, by(origin), func(d *Draft) error {
		if d.State != Held || d.Until == "" {
			return problem(409, "Only a draft that its thread put on hold can be released by it.")
		}
		d.Warnings = append(d.Warnings, fmt.Sprintf("Released by its thread: %s (it was waiting for: %s)", why, d.Until))
		d.State, d.Until, d.Check, d.Told, d.Expires = Waiting, "", time.Time{}, false, s.now().Add(d.life())
		return nil
	})
}

// Recommend is what its thread, or the lead, would do with a draft that is back
// with the owner.
func (s *Store) Recommend(id, origin, text string) (*Draft, error) {
	text, err := checkWords("recommendation", text)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		return nil, problem(400, "Say what you would do: --text \"…\".")
	}
	return s.change(id, 0, func(d *Draft) error {
		if s.cfg.Lead != "" && origin == s.cfg.Lead {
			return nil
		}
		return by(origin)(d)
	}, func(d *Draft) error {
		if d.Stuck == nil && !d.waitsForThread() {
			return problem(409, "It is not stuck: nothing to recommend.")
		}
		d.Recommend = text
		return nil
	})
}

// Wait is the owner's choice for a stuck draft: nothing happens before a date,
// and then its thread is told to act.
func (s *Store) Wait(id string, rev int, until time.Time) error {
	if err := s.checkTime(until); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || d.State != Waiting || d.Stuck == nil {
		return errGone
	}
	if d.Rev != rev {
		return errChanged
	}
	d.freshCheck()
	d.State, d.Check, d.Expires = Held, until, s.now().Add(holdFor)
	d.Until = "the date you chose, " + until.In(zone).Format("Mon 2 Jan 15:04") + " Singapore time"
	d.Rev++
	s.tell(d, Event{State: Held, To: d.To, Text: d.Readable(), Note: "The owner chose to wait until " + until.In(zone).Format("Mon 2 Jan 15:04") + " Singapore time. You will be told to act then."})
	return s.save()
}
