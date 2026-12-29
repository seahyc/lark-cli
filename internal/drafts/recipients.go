package drafts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Whether the owner has ever written to where a message goes, so that a look-alike
// address does not pass as the one he knows. A program of its own reads what he has
// sent and says so here; its credential ("only": "recipients") learns where the
// waiting messages go and can do nothing else. What it says is shown, never part of
// what is approved.

const (
	recipientsOnly = "recipients"
	checkAgain     = time.Hour // he may have written there since
)

// Checked is what was found about one destination, Key.
type Checked struct {
	Key       string    `json:"key"`
	New       []string  `json:"new,omitempty"`  // of those it goes to, whom he has never written to
	Near      []Near    `json:"near,omitempty"` // those of them that look like somebody he does write to
	Unchecked bool      `json:"unchecked,omitempty"`
	At        time.Time `json:"at"`
}

// Near is one recipient and the known one it is nearly the same as.
type Near struct {
	To    string `json:"to"`
	Usual string `json:"usual"`
}

// Going is one destination, as the checker is asked about it.
type Going struct {
	ID    string   `json:"id"`
	Key   string   `json:"key"`
	App   string   `json:"app"`
	Chat  string   `json:"chat,omitempty"` // as its app names it; none for one still to be made
	Name  string   `json:"name"`
	Group bool     `json:"group,omitempty"`
	To    []string `json:"to"` // name and address of everybody who gets it
}

// going says where a message goes, or nothing when there is nobody to check:
// a decision, or the owner's own chat.
func (s *Store) going(d *Draft) *Going {
	if d.Question != nil {
		return nil
	}
	g := &Going{ID: d.ID, App: d.app(), Name: d.To.Name}
	if o := d.Payload.Outside; o != nil {
		g.Chat, g.Group = o.Chat, !d.To.Direct
		g.To = slices.Concat(o.To, o.Cc, o.Bcc)
		if len(g.To) == 1 && g.To[0] == "Only you" {
			return nil
		}
	} else {
		if d.To.Direct {
			return nil
		}
		g.Chat, g.Group = d.Payload.ChatID, d.To.Members > 2
		g.To = slices.DeleteFunc(slices.Clone(d.To.People), s.owner)
		if len(g.To) == 0 {
			return nil
		}
	}
	raw, _ := json.Marshal([]any{g.App, g.Chat, g.To})
	sum := sha256.Sum256(raw)
	g.Key = hex.EncodeToString(sum[:8])
	return g
}

// owner reports whether a name in Lark is his own, which may be longer than the one configured.
func (s *Store) owner(name string) bool {
	has := strings.Fields(strings.ToLower(name))
	own := strings.Fields(strings.ToLower(s.cfg.OwnerName))
	return len(own) > 0 && !slices.ContainsFunc(own, func(w string) bool { return !slices.Contains(has, w) })
}

// address is the part of "name and address" that says where it goes.
func address(to string) string {
	if i := strings.LastIndexAny(to, "<("); i >= 0 && (strings.HasSuffix(to, ">") || strings.HasSuffix(to, ")")) {
		to = to[i+1 : len(to)-1]
	}
	return strings.ToLower(strings.TrimSpace(to))
}

// wrote reports whether the page has itself sent something to this destination,
// and to each of these, before the checker's records have it.
func (s *Store) wrote(g *Going) (there bool, to map[string]bool) {
	to = map[string]bool{}
	for _, d := range s.data.Drafts {
		if d.State != Sent || d.ID == g.ID {
			continue
		}
		was := s.going(d)
		if was == nil || was.App != g.App {
			continue
		}
		there = there || was.Key == g.Key || (g.Chat != "" && g.Chat != "new" && was.Chat == g.Chat)
		if g.App != "Lark" { // a name in Lark is not an address
			for _, one := range was.To {
				to[address(one)] = true
			}
		}
	}
	return there, to
}

// recipient is what the page says beside where a message goes.
type recipient struct {
	State string    `json:"state"`          // "unchecked", "first"
	Since time.Time `json:"since,omitzero"` // set while the checker has had no time yet
	Group bool      `json:"group,omitempty"`
	New   []string  `json:"new,omitempty"`
	Near  []Near    `json:"near,omitempty"`
}

// recipient gives nothing when there is nothing to say. The store is locked.
func (s *Store) recipient(d *Draft) *recipient {
	g := s.going(d)
	if g == nil || !d.open() || !slices.ContainsFunc(s.cfg.Clients, func(c Client) bool { return c.Only == recipientsOnly }) {
		return nil
	}
	there, to := s.wrote(g)
	if there {
		return nil
	}
	c := d.Checked
	switch {
	case c == nil || c.Key != g.Key:
		return &recipient{State: "unchecked", Since: d.Updated}
	case c.Unchecked:
		return &recipient{State: "unchecked"}
	}
	known := func(one string) bool { return to[address(one)] }
	r := &recipient{State: "first", Group: g.Group, New: slices.DeleteFunc(slices.Clone(c.New), known), Near: slices.DeleteFunc(slices.Clone(c.Near), func(n Near) bool { return known(n.To) })}
	if len(r.New) == 0 {
		return nil
	}
	return r
}

// Goings are the destinations still to be looked at.
func (s *Store) Goings() []Going {
	s.mu.Lock()
	out := []Going{}
	people := map[string][]string{} // by draft, the Lark ids behind the names
	for _, d := range s.data.Drafts {
		g := s.going(d)
		if g == nil || !d.open() {
			continue
		}
		if c := d.Checked; c != nil && c.Key == g.Key && !c.Unchecked && s.now().Sub(c.At) < checkAgain {
			continue
		}
		out = append(out, *g)
		if g.App == "Lark" {
			if len(d.People) > 0 {
				people[d.ID] = slices.Clone(d.People)
			} else if d.Person != "" {
				people[d.ID] = []string{d.Person}
			}
		}
	}
	s.mu.Unlock()
	// Lark's addresses are asked for outside the lock.
	for i, g := range out {
		if ids := people[g.ID]; len(ids) > 0 {
			for _, id := range ids {
				name, _ := s.lark.Person(id)
				if n := slices.Index(g.To, name); n >= 0 {
					if at := s.lark.Detail(id); strings.Contains(at, "@") {
						out[i].To[n] = name + " (" + at + ")"
					}
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b Going) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Check is the checker's word on one destination.
type Check struct {
	ID string `json:"id"`
	Checked
}

// Looked keeps what was found. A word on a destination that has changed is dropped.
func (s *Store) Looked(checks []Check) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := false
	for _, c := range checks {
		d := s.data.Drafts[c.ID]
		if d == nil || !d.open() {
			continue
		}
		g := s.going(d)
		if g == nil || g.Key != c.Key {
			continue
		}
		found := c.Checked
		found.At = s.now()
		found.New, found.Near = found.New[:min(len(found.New), 20)], found.Near[:min(len(found.Near), 5)]
		for i := range found.New {
			found.New[i] = shorten(found.New[i], 200)
		}
		for i, n := range found.Near {
			found.Near[i] = Near{shorten(n.To, 200), shorten(n.Usual, 200)}
		}
		was := d.Checked
		moved = moved || was == nil || was.Key != found.Key || was.Unchecked != found.Unchecked || !slices.Equal(was.New, found.New) || !slices.Equal(was.Near, found.Near)
		d.Checked = &found
	}
	if !moved {
		return nil // the next save keeps the time
	}
	return s.save()
}
