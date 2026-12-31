package drafts

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The notice is one card in the owner's chat with the bot. It lists what waits,
// each with its own link, and is edited in place: what is dealt with is struck
// through with its outcome, and nothing is left of the list when nothing waits.

const (
	noticeQuiet = 10 * time.Second // let a thread finish writing several drafts
	noticeNear  = 5                // messages from the end of the chat that still count as in sight
	noticeTries = 3
	noticeMost  = 5 // bullets; the rest is a number
)

type notice struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Items []noted   `json:"items,omitempty"` // oldest first; none in a notice from before they were listed
	Shown string    `json:"shown,omitempty"`
	Fails int       `json:"fails,omitempty"`
}

type noted struct {
	ID   string    `json:"id"`
	Done bool      `json:"done,omitempty"` // shown as dealt with; if it waits again, it is news again
	At   time.Time `json:"at"`             // when it began to wait
}

// Remind brings the notice in line with what waits for the owner.
func (s *Store) Remind() error {
	s.mu.Lock()
	have := s.data.Notice
	if have != nil {
		copied := *have
		copied.Items = slices.Clone(have.Items)
		have = &copied
	}
	var news []noted
	var newest time.Time
	for _, d := range s.in(Waiting) {
		if d.Bot { // its own card is in the same chat
			continue
		}
		if have != nil && slices.ContainsFunc(have.Items, func(n noted) bool { return n.ID == d.ID && !n.Done }) {
			continue
		}
		news = append(news, noted{ID: d.ID, At: d.Updated})
		if d.Updated.After(newest) {
			newest = d.Updated
		}
	}
	now := s.now()
	if now.Sub(newest) < noticeQuiet {
		news = nil
	}
	open := have != nil && slices.ContainsFunc(have.Items, func(n noted) bool { d := s.data.Drafts[n.ID]; return !n.Done && d != nil && d.State == Waiting })
	s.mu.Unlock()
	if have == nil && news == nil {
		return nil
	}

	// News goes into the notice that is in sight and still has something open.
	// Else it gets a new one, which also makes the phone ring.
	if news != nil && !(open && s.inSight(have.ID)) {
		for _, n := range s.openItems(have) {
			if !slices.ContainsFunc(news, func(m noted) bool { return m.ID == n.ID }) {
				news = append(news, n)
			}
		}
		slices.SortStableFunc(news, func(a, b noted) int { return a.At.Compare(b.At) })
		next := &notice{At: now, Items: news}
		content := s.noticeCard(next, false)
		sent, err := s.lark.Send(Payload{AppID: s.lark.AppID(), ChatID: s.cfg.OwnerChat, MsgType: "interactive", Content: content}, "notice-"+now.Format("20060102T150405"))
		if err != nil {
			return fmt.Errorf("the notice was not sent: %w", err)
		}
		next.ID, next.Shown = sent.MessageID, content
		if have != nil {
			if have.Items == nil {
				err = s.lark.Recall(have.ID)
			} else {
				err = s.lark.Change(have.ID, s.noticeCard(have, true))
			}
			if err != nil {
				log.Printf("the old notice stays as it is: %v", err)
			}
		}
		return s.keepNotice(next)
	}
	if have.Items == nil { // from before items were listed
		if open || len(news) > 0 {
			return nil
		}
		return errors.Join(s.lark.Recall(have.ID), s.keepNotice(nil))
	}
	for _, n := range news {
		have.Items = append(slices.DeleteFunc(have.Items, func(o noted) bool { return o.ID == n.ID }), n)
	}
	content := s.noticeCard(have, false)
	if content == have.Shown {
		return nil
	}
	if err := s.lark.Change(have.ID, content); err != nil {
		if have, err = s.failedNotice(err); have != nil || err != nil {
			return err
		}
		return nil
	}
	have.Shown, have.Fails = content, 0
	return s.keepNotice(have)
}

// failedNotice gives up on a notice Lark no longer lets the bot change.
func (s *Store) failedNotice(why error) (*notice, error) {
	s.mu.Lock()
	n := s.data.Notice
	if n != nil {
		if n.Fails++; n.Fails >= noticeTries {
			n, s.data.Notice = nil, nil
		}
	}
	err := s.save()
	s.mu.Unlock()
	return n, errors.Join(fmt.Errorf("the notice was not changed: %w", why), err)
}

func (s *Store) keepNotice(n *notice) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Notice = n
	return s.save()
}

func (s *Store) inSight(id string) bool {
	said, err := s.lark.Talk(s.cfg.OwnerChat, "")
	if err != nil {
		return false
	}
	return slices.ContainsFunc(said[max(0, len(said)-noticeNear):], func(m Said) bool { return m.ID == id })
}

func (s *Store) openItems(n *notice) (open []noted) {
	if n == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, i := range n.Items {
		if d := s.data.Drafts[i.ID]; !i.Done && d != nil && d.State == Waiting {
			open = append(open, i)
		}
	}
	return open
}

// noticeCard writes the card: a bullet for each item that waits, the most urgent
// first, then what was dealt with. It marks in n which items it shows as dealt
// with. Once nothing waits, or a newer notice replaces this one, one line is left.
func (s *Store) noticeCard(n *notice, replaced bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var waiting []*Draft
	var done []string
	since, asked := map[string]time.Time{}, 0
	for i := range n.Items {
		item := &n.Items[i]
		d := s.data.Drafts[item.ID]
		if d == nil {
			continue
		}
		if d.State == Waiting && !item.Done {
			if d.Question != nil {
				asked++
			}
			waiting, since[d.ID] = append(waiting, d), item.At
			continue
		}
		item.Done = true
		done = append(done, fmt.Sprintf("- ~~%s~~ %s", cardText(d.whom(s.cfg.OwnerName)), d.outcome(s.now())))
	}
	slices.SortStableFunc(waiting, func(a, b *Draft) int {
		if a.Due.IsZero() != b.Due.IsZero() {
			if a.Due.IsZero() {
				return 1
			}
			return -1
		}
		return cmp.Or(a.Due.Compare(b.Due), since[a.ID].Compare(since[b.ID]))
	})
	what := "message"
	if asked > 0 {
		if what = "decision"; asked < len(waiting) {
			what = "item"
		}
	}
	title := "Nothing is waiting for you"
	switch {
	case replaced && len(waiting) > 0:
		title = "The rest is in the newer list below"
	case len(waiting) == 1:
		title = "1 " + what + " is waiting for you"
	case len(waiting) > 1:
		title = fmt.Sprintf("%d %ss are waiting for you", len(waiting), what)
	}
	text := "**" + title + "**"
	if len(waiting) > 0 && !replaced {
		for _, d := range waiting[:min(noticeMost, len(waiting))] {
			due := ""
			if !d.Due.IsZero() {
				due = " (by " + clock(d.Due, s.now()) + ")"
			}
			why := cardText(words(d.Why, 12))
			if d.Stopped != "" {
				why = cardText(d.Stopped)
			}
			text += fmt.Sprintf("\n- **%s**: %s%s [Open](%s/#%s)", cardText(d.whom(s.cfg.OwnerName)), why, due, s.here().Origin, d.ID)
		}
		if more := len(waiting) - noticeMost; more > 0 {
			text += fmt.Sprintf("\n- [+%d more](%s/)", more, s.here().Origin)
		}
		if len(done) > 0 {
			text += "\n" + strings.Join(done[max(0, len(done)-3):], "\n")
		}
	}
	raw, _ := json.Marshal(map[string]any{
		"schema": "2.0", "config": map[string]any{"update_multi": true, "summary": map[string]any{"content": title}},
		"body": map[string]any{"elements": []any{map[string]any{"tag": "markdown", "content": text}}},
	})
	return string(raw)
}

// isOwner knows the owner by the name in the settings, also where Lark adds a family name.
func isOwner(name, owner string) bool {
	return owner != "" && (name == owner || strings.HasPrefix(name, owner+" "))
}

// whom says who a message is for, and where they will read it.
func (d *Draft) whom(owner string) string {
	others := slices.DeleteFunc(slices.Clone(d.To.People), func(name string) bool { return isOwner(name, owner) })
	name := shorten(d.To.Name, 60)
	switch {
	case d.Payload.Outside != nil:
		return name + " (" + d.app() + ")"
	case d.Question != nil || d.To.Direct:
		return name
	case d.Reply != nil && d.Reply.From != "" && d.Reply.From != d.To.Name:
		return shorten(d.Reply.From, 40) + " (" + name + ")"
	case d.To.Members <= 2 && len(others) > 0:
		return shorten(others[0], 40) + " (your group)"
	}
	return name
}

// words cuts a text after so many words.
func words(text string, most int) string {
	if all := strings.Fields(text); len(all) > most {
		return strings.TrimRight(strings.Join(all[:most], " "), ".,;:") + "…"
	}
	return text
}

func clock(at, now time.Time) string {
	if at, now = at.Local(), now.Local(); at.YearDay() == now.YearDay() && at.Year() == now.Year() {
		return at.Format("15:04")
	}
	return at.Format("Mon 15:04")
}

// outcome says in a few words what became of a draft that does not wait for the owner.
func (d *Draft) outcome(now time.Time) string {
	if d.State == Scheduled && !d.atOnce() {
		return "sends " + clock(d.SendAt, now)
	}
	at := d.Decided
	if at.IsZero() {
		at = d.Updated
	}
	what := map[string]string{Changes: "back with the thread", Held: "on hold", Merged: "combined with another", Failed: "Lark refused it", Scheduled: "on its way", Unsure: "unclear if sent, check the chat", Waiting: "back below"}[d.State]
	if what == "" {
		what = d.State
	}
	if a := d.Answer; a != nil && a.Choice > 0 {
		what += ": " + cardText(a.Label)
	}
	if d.State == Waiting {
		return what
	}
	return what + " " + clock(at, now)
}

// cardText keeps Lark from reading markup into a name or a purpose.
var cardMarks = regexp.MustCompile("[\\\\`*_~\\[\\]()<>#&]")

func cardText(text string) string {
	return cardMarks.ReplaceAllStringFunc(strings.Join(strings.Fields(text), " "), func(m string) string { return fmt.Sprintf("&#%d;", m[0]) })
}
