package drafts

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVaultRequestsAreOnlyLinks(t *testing.T) {
	w := newWorld(t)
	thinkpad, mac := w.cfg.Clients[0], w.cfg.Clients[1]
	at := func(d time.Duration) int64 { return w.now.Add(d).Unix() }
	waiting := func(id string) VaultRequest {
		return VaultRequest{ID: id, Title: "Read the report key", State: "waiting", Requested: at(-time.Minute), Expires: at(time.Hour), Link: "https://vault.example.com/r/" + id}
	}
	ids := func() string {
		open, _ := w.store.vaultViews()
		var out []string
		for _, v := range open {
			out = append(out, v.ID)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	if _, reported := w.store.vaultViews(); reported {
		t.Fatal("a tab with no machine behind it")
	}
	// Only what waits is kept, whatever a machine sends.
	over := waiting("over")
	over.State = "denied"
	if err := w.store.Vault(thinkpad, VaultPage{Snapshot: true, Requests: []VaultRequest{waiting("one"), over}}); err != nil {
		t.Fatal(err)
	}
	w.store.Vault(mac, VaultPage{Snapshot: true, Requests: []VaultRequest{waiting("m")}})
	if got := ids(); got != "v-m v-one" || len(w.store.data.Vault[thinkpad.Prefix]) != 1 {
		t.Fatal(got)
	}
	// A line with only what changed leaves the rest alone, and one that is over goes.
	w.store.Vault(thinkpad, VaultPage{Requests: []VaultRequest{waiting("two")}})
	done := waiting("one")
	done.State = "approved"
	w.store.Vault(thinkpad, VaultPage{Requests: []VaultRequest{done}})
	if got := ids(); got != "v-m v-two" {
		t.Fatal(got)
	}
	// A new snapshot drops what is no longer in it, on that machine only, and
	// the tab stays when nothing waits.
	w.reopen()
	w.store.Vault(thinkpad, VaultPage{Snapshot: true})
	if got := ids(); got != "v-m" {
		t.Fatal(got)
	}
	w.signIn()
	var page struct {
		Drafts, Decided []view
		Vault           bool
	}
	get := func() {
		t.Helper()
		page.Drafts, page.Decided = nil, nil
		if code := w.call(origin, "GET", "/api/drafts", nil, &page).Code; code != 200 {
			t.Fatal(code)
		}
	}
	if get(); len(page.Drafts) != 1 || !page.Vault {
		t.Fatalf("%+v", page)
	}
	// Nothing on the page can act on one.
	for _, path := range []string{"/api/approve/begin", "/api/reject", "/api/feedback", "/api/answer", "/api/hold"} {
		if code := w.post(path, map[string]any{"id": "v-m", "rev": 0, "text": "x", "choice": 1}, nil); code == 200 {
			t.Errorf("%s did something to a vault request", path)
		}
	}
	// One nobody answered is not left waiting when its machine is away.
	w.now = w.now.Add(2 * time.Hour)
	w.signIn()
	if get(); len(page.Drafts)+len(page.Decided) != 0 || !page.Vault {
		t.Fatalf("%+v", page)
	}
}

func TestTheVaultDoorNeedsAMachine(t *testing.T) {
	w := newWorld(t)
	for token, want := range map[string]int{"nobody": 401, "mac": 200} {
		r := httptest.NewRequest("POST", "/agent/vault", strings.NewReader(`{"requests":[{"id":"x","title":null,"state":"waiting","open":true,"requested_at":1,"approved_at":null,"approved_operations":null,"link":null,"thread":null,"lease_active":true}],"snapshot":true,"server_time":1}`))
		r.Header.Set("Authorization", "Bearer "+token)
		if code := w.do(w.agent, r, nil); code != want {
			t.Errorf("%s got %d", token, code)
		}
	}
}

func TestOnlyTheVaultsOwnLinksAreOffered(t *testing.T) {
	w := newWorld(t)
	w.cfg.VaultLinks = []string{"https://vault.example.com"}
	ask := func(id, link string) VaultRequest {
		return VaultRequest{ID: id, State: "waiting", Requested: w.now.Unix(), Link: link, Thread: "one"}
	}
	w.add("hello") // names the thread
	w.store.Vault(w.cfg.Clients[0], VaultPage{Requests: []VaultRequest{ask("a", "https://vault.example.com/r/1"), ask("b", "https://vault.example.com.evil.test/r/1")}})
	open, _ := w.store.vaultViews()
	links := map[string]string{}
	for _, v := range open {
		links[v.ID] = v.Vault.Link
		if v.Threads[0].Title != w.session.Title || v.Threads[0].URL != w.session.URL {
			t.Errorf("thread %+v", v.Threads[0])
		}
	}
	if links["v-a"] == "" || links["v-b"] != "" {
		t.Fatal(links)
	}
}

func TestThePageFramesOnlyItsOwnVaults(t *testing.T) {
	for _, c := range []struct {
		links []string
		want  string
	}{
		{nil, "https:"},
		{[]string{"https://a.example", "https://a.example/oracle", "https://b.example:8443/x", "http://c.example"}, "https://a.example https://b.example:8443"},
		{[]string{"http://c.example", "https://bad;host"}, "'none'"},
	} {
		if got := frameSources(c.links); got != c.want {
			t.Errorf("%v: got %q, want %q", c.links, got, c.want)
		}
	}
}
