package drafts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
)

func TestADraftsOnlyMachineWritesMessagesAndNothingElse(t *testing.T) {
	w := newWorld(t)
	sum := sha256.Sum256([]byte("small"))
	w.cfg.Clients = append(w.cfg.Clients, Client{Name: "Small", Prefix: "small:", Only: "drafts", TokenSHA256: hex.EncodeToString(sum[:])})
	w.cfg.Wakes = &Wakes{URL: "http://127.0.0.1:1", TokenFile: "x"}
	if err := w.cfg.check(); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body, out any) int {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer small")
		return w.do(w.agent, r, out)
	}
	theirs, q := w.add("From the other machine."), w.question()
	mine := Request{Origin: Origin{ID: "small:one"}, To: group, Text: "Hello.", Why: "They asked."}
	var d Brief
	if code := call("POST", "/agent/drafts", mine, &d); code != 200 || d.State != Waiting {
		t.Fatalf("writing: %d %+v", code, d)
	}
	var list struct{ Drafts []Brief }
	if code := call("GET", "/agent/drafts", nil, &list); code != 200 || len(list.Drafts) != 1 || list.Drafts[0].ID != d.ID {
		t.Fatalf("listing: %d %+v", code, list)
	}
	as := mine
	as.Origin.ID = "t3:one"
	for _, verb := range []string{"replace", "withdraw", "hold"} {
		for _, r := range []Request{mine, as} {
			if code := call("POST", "/agent/drafts/"+theirs.ID+"/"+verb, r, nil); code < 400 {
				t.Fatalf("%s of another machine's draft as %s: %d", verb, r.Origin.ID, code)
			}
		}
	}
	if code := call("POST", "/agent/drafts", as, nil); code != 403 {
		t.Fatalf("writing as another machine: %d", code)
	}

	// Every other call the door has, read from its source so that a new one is tried too.
	src, err := os.ReadFile("agent.go")
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for _, m := range regexp.MustCompile(`handle\("((GET|POST) (/agent/[^"]+))"`).FindAllStringSubmatch(string(src), -1) {
		if (Client{Only: draftsOnly}).may(m[1]) {
			continue
		}
		path := regexp.MustCompile(`\{\w+\}`).ReplaceAllString(m[3], q.ID)
		if code := call(m[2], path, struct{}{}, nil); code != 403 {
			t.Errorf("%s answered %d", m[1], code)
		}
		refused++
	}
	if refused < 12 {
		t.Fatalf("only %d other calls were found", refused)
	}

	// The queue is not told of its outcomes; it reads them itself.
	if got := w.store.target("small:one"); got != "" {
		t.Fatalf("its outcome would go to the queue for %q", got)
	}
	w.store.mu.Lock()
	w.store.tell(w.store.data.Drafts[d.ID], Event{State: Rejected})
	w.store.mu.Unlock()
	var got struct{ Events []Event }
	if code := call("GET", "/agent/events", nil, &got); code != 200 || len(got.Events) != 1 || got.Events[0].DraftID != d.ID {
		t.Fatalf("its outcomes: %d %+v", code, got)
	}
	if code := call("POST", fmt.Sprintf("/agent/events/%d/taken", got.Events[0].Seq), nil, nil); code != 200 {
		t.Fatalf("taking it: %d", code)
	}

	for _, bad := range []Client{{Only: "draft"}, {Only: "drafts", Bot: true}} {
		bad.Name, bad.Prefix, bad.TokenSHA256 = "Bad", "bad:", hex.EncodeToString(sum[:])
		cfg := *w.cfg
		cfg.Clients = append(cfg.Clients[:len(cfg.Clients):len(cfg.Clients)], bad)
		if cfg.check() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
