package drafts

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVaultRequestsAreOnlyLinks(t *testing.T) {
	w := newWorld(t)
	at := func(d time.Duration) int64 { return w.now.Add(d).Unix() }
	mac, thinkpad := w.cfg.Clients[1], w.cfg.Clients[0]
	one := VaultRequest{ID: "one", Title: "Read the report key", State: "waiting", Open: true, Requested: at(-time.Minute), Expires: at(time.Hour), Link: "https://vault.example.com/r/1"}
	two := VaultRequest{ID: "two", Title: "Old", State: "denied", Requested: at(-time.Hour), Expires: at(0), Link: "javascript:alert(1)"}
	if err := w.store.Vault(thinkpad, VaultPage{Snapshot: true, Requests: []VaultRequest{one, two}}); err != nil {
		t.Fatal(err)
	}
	w.store.Vault(mac, VaultPage{Snapshot: true, Requests: []VaultRequest{{ID: "m", State: "approved", Open: true, Requested: at(0), Expires: at(time.Hour)}}})
	open, past := w.store.vaultViews()
	if len(open) != 2 || open[0].Vault.Link != one.Link || open[0].Threads[0].Machine != "ThinkPad" || open[0].Due.IsZero() || len(past) != 1 || past[0].Vault.Link != "" {
		t.Fatalf("%+v %+v", open, past)
	}
	// A line with only what changed leaves the rest alone; a new snapshot does not touch the other machine.
	one.State, one.Open, one.Link = "claimed", false, ""
	w.store.Vault(thinkpad, VaultPage{Requests: []VaultRequest{one}})
	if open, past = w.store.vaultViews(); len(open) != 1 || len(past) != 2 {
		t.Fatalf("%+v %+v", open, past)
	}
	w.reopen()
	w.store.Vault(thinkpad, VaultPage{Snapshot: true})
	if open, past = w.store.vaultViews(); len(open) != 1 || len(past) != 0 {
		t.Fatalf("%+v %+v", open, past)
	}
	// One nobody answered is not left waiting when its machine is away.
	one.State, one.Open = "waiting", true
	w.store.Vault(thinkpad, VaultPage{Requests: []VaultRequest{one}})
	w.now = w.now.Add(2 * time.Hour)
	if _, past = w.store.vaultViews(); len(past) != 1 || past[0].State != "expired" {
		t.Fatalf("%+v", past)
	}
	// Nothing on the page can act on one.
	w.signIn()
	for _, path := range []string{"/api/approve/begin", "/api/reject", "/api/feedback", "/api/answer", "/api/hold"} {
		if code := w.post(path, map[string]any{"id": "v-one", "rev": 0, "text": "x", "choice": 1}, nil); code == 200 {
			t.Errorf("%s did something to a vault request", path)
		}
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
