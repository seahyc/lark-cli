package drafts

import (
	"net/http/httptest"
	"testing"
)

func TestAnyMachineOfHisReadsEverythingAndChangesNothing(t *testing.T) {
	w := newWorld(t)
	d := w.add("It moves on Thursday.")
	w.store.data.Drafts[d.ID].Ref = "the-bots-name-for-it"
	if err := w.store.Vault(w.cfg.Clients[0], VaultPage{Requests: []VaultRequest{{ID: "v1", Title: "Read a key", Reason: "To rotate it", State: "waiting", Link: "https://vault.example.com/x", Requester: "somebody"}}}); err != nil {
		t.Fatal(err)
	}
	get := func(token, path string, out any) int {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		return w.do(w.agent, r, out)
	}
	var one Item
	if code := get("mac", "/agent/items/"+d.ID, &one); code != 200 || one.Kind != "message" || one.Machine != "ThinkPad" || one.Thread != w.session.URL || one.Brief.ID != d.ID || one.Ref != "" {
		t.Fatalf("%d %+v", code, one)
	}
	var vault Item
	if code := get("mac", "/agent/items/v1", &vault); code != 200 || vault.Vault == nil || vault.Vault.Covers != "To rotate it" || vault.Brief != nil {
		t.Fatalf("%d %+v", code, vault)
	}
	var all struct{ Items []Item }
	if code := get("mac", "/agent/items", &all); code != 200 || len(all.Items) != 2 {
		t.Fatalf("%d %+v", code, all)
	}
	if code := get("mac", "/agent/items/d-nothing", nil); code != 404 {
		t.Fatalf("nothing answered %d", code)
	}
	for _, path := range []string{"/agent/items", "/agent/items/" + d.ID, "/agent/items/v1"} {
		if code := get("chris", path, nil); code != 403 {
			t.Fatalf("the bot read %s: %d", path, code)
		}
	}
	w.store.data.Drafts[d.ID].State = Withdrawn
	if code := get("mac", "/agent/items/"+d.ID, &one); code != 200 || one.State != Withdrawn {
		t.Fatalf("settled: %d %+v", code, one.Brief)
	}
}
