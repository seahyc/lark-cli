package drafts

import (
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
// through with its outcome.

const (
	noticeQuiet = 10 * time.Second // let a thread finish writing several drafts
	noticeNear  = 5                // messages from the end of the chat that still count as in sight
	noticeTries = 3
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

// noticeCard writes the card, and marks in n which items it shows as dealt with.
// A notice that a newer one replaces keeps only those.
func (s *Store) noticeCard(n *notice, replaced bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting, asked, lines := 0, 0, []string{}
	for i := range n.Items {
		item := &n.Items[i]
		d := s.data.Drafts[item.ID]
		if d == nil {
			continue
		}
		link := fmt.Sprintf("[%s](%s/#%s)", cardText(shorten(d.To.Name, 60)), s.cfg.Origin, d.ID)
		if d.State == Waiting && !item.Done {
			if d.Question != nil {
				asked++
			}
			if waiting++; !replaced {
				lines = append(lines, fmt.Sprintf("**%s** %s\n%s", link, clock(item.At, s.now()), cardText(shorten(d.Why, 160))))
			}
			continue
		}
		item.Done = true
		lines = append(lines, fmt.Sprintf("~~%s~~ %s", link, d.outcome(s.now())))
	}
	what := "message"
	if asked > 0 {
		if what = "decision"; asked < waiting {
			what = "item"
		}
	}
	title := "Nothing waiting"
	switch {
	case replaced && waiting > 0:
		title = "The rest is in the newer list below"
	case waiting == 1:
		title = "1 " + what + " waits for you"
	case waiting > 1:
		title = fmt.Sprintf("%d %ss wait for you", waiting, what)
	}
	elements := []any{map[string]any{"tag": "markdown", "content": "**" + title + "**"}}
	for _, line := range lines {
		elements = append(elements, map[string]any{"tag": "markdown", "content": line})
	}
	raw, _ := json.Marshal(map[string]any{
		"schema": "2.0", "config": map[string]any{"update_multi": true, "summary": map[string]any{"content": title}},
		"body": map[string]any{"elements": elements},
	})
	return string(raw)
}

func clock(at, now time.Time) string {
	if at, now = at.Local(), now.Local(); at.YearDay() == now.YearDay() && at.Year() == now.Year() {
		return at.Format("15:04")
	}
	return at.Format("Mon 15:04")
}

// outcome says in a few words what became of a draft that does not wait for the owner.
func (d *Draft) outcome(now time.Time) string {
	at := d.Decided
	if at.IsZero() {
		at = d.Updated
	}
	what := map[string]string{Changes: "back with the thread", Held: "on hold", Merged: "combined with another", Failed: "Lark refused it", Unsure: "unclear if sent, check the chat", Waiting: "back below"}[d.State]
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
