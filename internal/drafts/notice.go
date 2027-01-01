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
	Name string    `json:"name,omitempty"` // of a vault request: it is not kept once it is over
	Done bool      `json:"done,omitempty"` // shown as dealt with; if it waits again, it is news again
	At   time.Time `json:"at"`             // when it began to wait
}

// waits is one thing that waits for the owner, as a notice shows it.
type waits struct {
	ID, Name, Why, Kind string
	At, Due             time.Time
}

// waiting lists the drafts and the vault requests that wait. The caller holds s.mu.
func (s *Store) waiting() (all []waits) {
	for _, d := range s.in(Waiting) {
		w := waits{ID: d.ID, Name: d.whom(s.cfg.OwnerName), Why: words(d.Why, 12), Kind: "message", At: d.Updated, Due: d.Due}
		if d.Stopped != "" {
			w.Why = d.Stopped
		}
		if d.Question != nil {
			w.Kind = "decision"
		}
		all = append(all, w)
	}
	var asked []waits
	now := s.now()
	for _, requests := range s.data.Vault {
		for _, r := range requests {
			id := "v-" + r.ID
			if !r.waits(now) || slices.ContainsFunc(asked, func(w waits) bool { return w.ID == id }) {
				continue
			}
			w := waits{ID: id, Name: cmp.Or(shorten(r.Title, 60), "Vault access"), Why: words(r.Requester, 12), Kind: "request", At: time.Unix(r.Requested, 0)}
			if w.At.After(now) { // that machine's clock is ahead, which must not hold up the rest
				w.At = now.Add(-noticeQuiet)
			}
			if r.Expires > 0 {
				w.Due = time.Unix(r.Expires, 0)
			}
			asked = append(asked, w)
		}
	}
	slices.SortFunc(asked, func(a, b waits) int { return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID)) })
	return append(all, asked...)
}

func newest(all []waits) (at time.Time) {
	for _, w := range all {
		if w.At.After(at) {
			at = w.At
		}
	}
	return at
}

// Remind tells the owner's devices of what is new, then brings the notice in line.
func (s *Store) Remind() error { return errors.Join(s.push(), s.remind()) }

func (s *Store) remind() error {
	s.mu.Lock()
	have := s.data.Notice
	if have != nil {
		copied := *have
		copied.Items = slices.Clone(have.Items)
		have = &copied
	}
	now, all := s.now(), s.waiting()
	var unlisted []waits
	for _, w := range all {
		listed := have != nil && slices.ContainsFunc(have.Items, func(n noted) bool { return n.ID == w.ID && !n.Done })
		if !listed && !s.data.Push.untried(w.ID) && !s.data.Push.covers(w.ID, now) {
			unlisted = append(unlisted, w)
		}
	}
	var news []noted
	if now.Sub(newest(unlisted)) >= noticeQuiet {
		for _, w := range unlisted {
			n := noted{ID: w.ID, At: w.At}
			if w.Kind == "request" {
				n.Name = w.Name
			}
			news = append(news, n)
		}
	}
	open := have != nil && slices.ContainsFunc(have.Items, func(n noted) bool { return n.open(all) })
	proven := s.data.Push.proven()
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
	if proven && len(s.openItems(have)) == 0 { // finished: what is new goes to his devices
		return s.keepNotice(nil)
	}
	have.Shown, have.Fails = content, 0
	return s.keepNotice(have)
}

// open says whether an item of the notice is among those that wait.
func (n noted) open(all []waits) bool {
	return !n.Done && slices.ContainsFunc(all, func(w waits) bool { return w.ID == n.ID })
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
	all := s.waiting()
	for _, i := range n.Items {
		if i.open(all) {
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
	all := s.waiting()
	var waiting []waits
	var done []string
	for i := range n.Items {
		item := &n.Items[i]
		if item.open(all) {
			w := all[slices.IndexFunc(all, func(w waits) bool { return w.ID == item.ID })]
			w.At = item.At
			waiting = append(waiting, w)
			continue
		}
		if d := s.data.Drafts[item.ID]; d != nil {
			item.Done = true
			done = append(done, fmt.Sprintf("- ~~%s~~ %s", cardText(d.whom(s.cfg.OwnerName)), d.outcome(s.now())))
		} else if item.Name != "" {
			item.Done = true
			done = append(done, fmt.Sprintf("- ~~%s~~ closed", cardText(item.Name)))
		}
	}
	slices.SortStableFunc(waiting, func(a, b waits) int {
		if a.Due.IsZero() != b.Due.IsZero() {
			if a.Due.IsZero() {
				return 1
			}
			return -1
		}
		return cmp.Or(a.Due.Compare(b.Due), a.At.Compare(b.At))
	})
	what := "message"
	for i, w := range waiting {
		if i == 0 {
			what = w.Kind
		} else if w.Kind != what {
			what = "item"
		}
	}
	title := "Nothing is waiting for you"
	switch {
	case len(waiting) == 0 && s.data.Push.proven(): // this card is not kept up to date any more
		title = "All dealt with. New ones come as notifications"
	case replaced && len(waiting) > 0:
		title = "The rest is in the newer list below"
	case len(waiting) == 1:
		title = "1 " + what + " is waiting for you"
	case len(waiting) > 1:
		title = fmt.Sprintf("%d %ss are waiting for you", len(waiting), what)
	}
	text := "**" + title + "**"
	if len(waiting) > 0 && !replaced {
		for _, w := range waiting[:min(noticeMost, len(waiting))] {
			due := ""
			if !w.Due.IsZero() {
				due = " (by " + clock(w.Due, s.now()) + ")"
			}
			link := ""
			if itemID.MatchString(w.ID) {
				link = "#" + w.ID
			}
			text += fmt.Sprintf("\n- **%s**: %s%s [Open](%s/%s)", cardText(w.Name), cardText(w.Why), due, s.here().Origin, link)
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
