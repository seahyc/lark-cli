package drafts

import (
	"net/url"
	"slices"
	"strings"
	"time"
)

// Vault requests are decided on the vault's own page. Here they are only links
// to the ones that wait, as each machine reports them, so that everything that
// waits for the owner is in one list. A state is never consent to anything, and
// a request that is over is not kept: the vault has that record.

type VaultRequest struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Requester  string `json:"requester"`
	State      string `json:"state"`
	Requested  int64  `json:"requested_at"` // Unix seconds
	Expires    int64  `json:"expires_at"`
	Operations int    `json:"operations"`
	Link       string `json:"link"`
	Reason     string `json:"reason,omitempty"`
	Machine    string `json:"machine,omitempty"`
	Thread     string `json:"thread,omitempty"` // that asked, as the vault names it
}

// VaultPage is what a machine reports: everything that waits when Snapshot is
// set, else what changed.
type VaultPage struct {
	Requests []VaultRequest `json:"requests"`
	Snapshot bool           `json:"snapshot"`
}

const maxVault = 500 // requests kept for a machine; only against a reporter that goes wrong

func (r *VaultRequest) waits(now time.Time) bool {
	return r.State == "waiting" && (r.Expires == 0 || now.Unix() < r.Expires)
}

// Vault keeps a machine's report.
func (s *Store) Vault(c Client, page VaultPage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Vault == nil {
		s.data.Vault = map[string][]VaultRequest{}
	}
	now := s.now()
	had, known := s.data.Vault[c.Prefix]
	kept := []VaultRequest{}
	if !page.Snapshot {
		kept = append(kept, had...)
	}
	for _, r := range page.Requests {
		if r.ID == "" || len(r.ID) > 100 {
			continue
		}
		kept = slices.DeleteFunc(kept, func(o VaultRequest) bool { return o.ID == r.ID })
		for _, text := range []*string{&r.Title, &r.Requester, &r.Reason, &r.State, &r.Thread} {
			if *text = shorten(*text, 300); secret.MatchString(*text) {
				*text = "(left out: it looks like a secret)"
			}
		}
		if !s.vaultLink(r.Link) {
			r.Link = ""
		}
		r.Machine = c.Name
		kept = append(kept, r)
	}
	kept = slices.DeleteFunc(kept, func(r VaultRequest) bool { return !r.waits(now) })
	slices.SortFunc(kept, func(a, b VaultRequest) int { return int(b.Requested - a.Requested) })
	kept = kept[:min(len(kept), maxVault)]
	if known && slices.Equal(had, kept) {
		return nil
	}
	s.data.Vault[c.Prefix] = kept // stays when empty: this machine reports, so the page has its tab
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

// frameSources are the only places the page may frame: the vaults whose links
// it offers, each showing its own approval page.
func frameSources(links []string) string {
	if len(links) == 0 {
		return "https:" // any https link is offered then
	}
	var out []string
	for _, link := range links {
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(u.Host, "; ,'*") {
			continue
		}
		if at := "https://" + u.Host; !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	if len(out) == 0 {
		return "'none'"
	}
	return strings.Join(out, " ")
}

// vaultViews are the requests that wait, oldest first, and whether any machine
// reports its vault at all.
func (s *Store) vaultViews() (open []view, reported bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, requests := range s.data.Vault {
		for _, r := range requests {
			if !r.waits(now) {
				continue
			}
			v := view{ID: "v-" + r.ID, App: "Approvals", To: Place{ID: "vault", Name: r.Title}, Why: r.Requester, Updated: time.Unix(r.Requested, 0),
				Threads: []Origin{s.threadOf(r)}, State: r.State, Vault: &r}
			if r.Expires > 0 {
				v.Expires = time.Unix(r.Expires, 0)
				v.Due = v.Expires
			}
			if v.To.Name == "" {
				v.To.Name = "Vault access"
			}
			open = append(open, v)
		}
	}
	slices.SortFunc(open, func(a, b view) int { return a.Updated.Compare(b.Updated) })
	return open, len(s.data.Vault) > 0
}
