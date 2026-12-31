package drafts

import (
	"slices"
	"strings"
)

// Item is anything the page can show, as any of the owner's own machines may
// read it: whose it is and what became of it. Reading is all there is here; to
// answer, change or withdraw something stays with the machine that wrote it.
// The bot's credential and the single-purpose ones cannot read other people's.
type Item struct {
	Kind    string `json:"kind"`             // "message", "decision", "review" or "vault"
	Machine string `json:"machine"`          // whose it is
	Thread  string `json:"thread,omitempty"` // the address of the thread that wrote it
	*Brief  `json:",omitempty"`
	Vault   *VaultItem `json:"vault,omitempty"`
}

// VaultItem is all that is said of a vault request.
type VaultItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Covers string `json:"covers,omitempty"`
	State  string `json:"state"`
	Link   string `json:"link,omitempty"`
}

// Everything lists what the page holds, newest first, or only the one called id.
func (s *Store) Everything(id string) []Item {
	machine := func(origin string) string {
		for _, c := range s.cfg.Clients {
			if strings.HasPrefix(origin, c.Prefix) {
				return c.Name
			}
		}
		return ""
	}
	s.mu.Lock()
	var found []*Draft
	for _, d := range s.data.Drafts {
		if id == "" || d.ID == id {
			found = append(found, clone(d))
		}
	}
	out := []Item{}
	for prefix, all := range s.data.Vault {
		for _, r := range all {
			if (id == "" || r.ID == id) && r.waits(s.now()) {
				out = append(out, Item{Kind: "vault", Machine: machine(prefix), Vault: &VaultItem{ID: r.ID, Title: r.Title, Covers: r.Reason, State: r.State, Link: r.Link}})
			}
		}
	}
	s.mu.Unlock()
	slices.SortFunc(found, func(a, b *Draft) int { return b.Created.Compare(a.Created) })
	slices.SortFunc(out, func(a, b Item) int { return strings.Compare(a.Vault.ID, b.Vault.ID) })
	items := []Item{}
	for _, d := range found {
		got, _ := s.brief(d, nil)
		b := got.(*Brief)
		b.Ref, b.Claiming = "", false // how the bot takes a proposal back: its own affair
		kind := "message"
		if d.Question != nil {
			if kind = "decision"; d.Question.Link != "" {
				kind = "review"
			}
		}
		items = append(items, Item{Kind: kind, Machine: machine(d.Origins[0].ID), Thread: d.Origins[0].URL, Brief: b})
	}
	return append(items, out...)
}
