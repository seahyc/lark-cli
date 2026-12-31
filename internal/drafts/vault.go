package drafts

import (
	"slices"
	"strings"
	"time"
)

// Vault requests are decided on the vault's own page. Here they are only links
// with a state, as each machine reports it, so that everything that waits for
// the owner is in one list. A state is never consent to anything.

type VaultRequest struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Requester  string `json:"requester"`
	State      string `json:"state"`
	Open       bool   `json:"open"`
	Requested  int64  `json:"requested_at"` // Unix seconds
	Expires    int64  `json:"expires_at"`
	Approved   int64  `json:"approved_at"`
	Operations int    `json:"operations"`
	Granted    int    `json:"approved_operations"`
	Link       string `json:"link"`
	Reason     string `json:"reason,omitempty"`
	Machine    string `json:"machine,omitempty"`
	Changed    int64  `json:"changed,omitempty"` // when this state was first reported
	Thread     string `json:"thread,omitempty"`  // that asked, as the vault names it
}

// VaultPage is what a machine reports: everything it has when Snapshot is set,
// else what changed.
type VaultPage struct {
	Requests []VaultRequest `json:"requests"`
	Snapshot bool           `json:"snapshot"`
}

// Every request is kept, however long ago: the vault itself forgets a finished
// one. The bound is only against a reporter that goes wrong.
const maxVault = 5000 // requests kept for a machine

const recentApprovals = 3 * 24 * time.Hour // listed with everything else; older ones are asked for

func (r *VaultRequest) waits(now time.Time) bool {
	return r.State == "waiting" && (r.Expires == 0 || now.Unix() < r.Expires)
}

// Vault keeps a machine's report.
func (s *Store) Vault(c Client, page VaultPage) error {
	now := s.now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Vault == nil {
		s.data.Vault = map[string][]VaultRequest{}
	}
	had := s.data.Vault[c.Prefix]
	kept := slices.Clone(had)
	if page.Snapshot { // one it no longer has is over, and stays here as a record
		for i, r := range kept {
			if !r.Open || slices.ContainsFunc(page.Requests, func(o VaultRequest) bool { return o.ID == r.ID }) {
				continue
			}
			kept[i].Open, kept[i].Changed = false, now
			if r.State == "waiting" {
				kept[i].State = "ended"
				if r.Expires > 0 && now >= r.Expires {
					kept[i].State, kept[i].Changed = "expired", r.Expires
				}
			}
		}
	}
	for _, r := range page.Requests {
		if r.ID == "" || len(r.ID) > 100 {
			continue
		}
		for _, text := range []*string{&r.Title, &r.Requester, &r.Reason, &r.State, &r.Thread} {
			if *text = shorten(*text, 300); secret.MatchString(*text) {
				*text = "(left out: it looks like a secret)"
			}
		}
		if !s.vaultLink(r.Link) {
			r.Link = ""
		}
		r.Machine, r.Changed = c.Name, now
		if i := slices.IndexFunc(had, func(o VaultRequest) bool { return o.ID == r.ID }); i >= 0 && had[i].State == r.State {
			r.Changed = had[i].Changed
		} else if page.Snapshot {
			r.Changed = max(r.Requested, r.Approved) // it changed while nobody reported
		}
		kept = append(slices.DeleteFunc(kept, func(o VaultRequest) bool { return o.ID == r.ID }), r)
	}
	slices.SortFunc(kept, func(a, b VaultRequest) int { return int(b.Requested - a.Requested) })
	kept = kept[:min(len(kept), maxVault)]
	if slices.Equal(had, kept) {
		return nil
	}
	s.data.Vault[c.Prefix] = kept
	return s.save()
}

// vaultLink says whether a reported link may be offered for approving.
func (s *Store) vaultLink(link string) bool {
	if len(s.cfg.VaultLinks) == 0 {
		return strings.HasPrefix(link, "https://")
	}
	return slices.ContainsFunc(s.cfg.VaultLinks, func(at string) bool { return strings.HasPrefix(link, at+"/") })
}

// threadOf is the thread a request names, with its link when a draft of it gave one.
// The caller holds s.mu.
func (s *Store) threadOf(r VaultRequest) Origin {
	o := Origin{Machine: r.Machine, ID: r.Thread}
	if r.Thread == "" {
		return o
	}
	for _, d := range s.data.Drafts {
		for _, have := range d.Origins {
			if have.ID == r.Thread || strings.HasSuffix(have.ID, ":"+r.Thread) {
				return have
			}
		}
	}
	return o
}

// vaultViews are the requests as the page lists them: open ones, then settled.
func (s *Store) vaultViews() (open, past []view) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, requests := range s.data.Vault {
		for _, r := range requests {
			v := view{ID: "v-" + r.ID, App: "Approvals", To: Place{ID: "vault", Name: r.Title}, Why: r.Requester, Updated: time.Unix(r.Requested, 0),
				Expires: time.Unix(r.Expires, 0), Threads: []Origin{s.threadOf(r)}, State: r.State, Vault: &r}
			if v.To.Name == "" {
				v.To.Name = "Vault access"
			}
			switch {
			case r.waits(now):
				v.Due = v.Expires
			case r.State == "waiting":
				v.State, v.Decided = "expired", v.Expires
			case !r.Open && r.Approved > 0:
				v.Decided = time.Unix(r.Approved, 0)
			case !r.Open:
				v.Decided = time.Unix(max(r.Changed, r.Requested), 0)
			}
			if v.Decided.IsZero() {
				open = append(open, v)
			} else {
				past = append(past, v)
			}
		}
	}
	slices.SortFunc(open, func(a, b view) int { return a.Updated.Compare(b.Updated) })
	slices.SortFunc(past, func(a, b view) int { return b.Decided.Compare(a.Decided) })
	return open, past
}
