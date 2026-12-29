package drafts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestOutcomesGoToTheQueueUntilTheSessionWasTold(t *testing.T) {
	w := newWorld(t)
	type got struct{ target, id, kind, state, note string }
	var posts []got
	results := map[string]string{}
	down := true
	queue := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if down || r.Header.Get("Authorization") != "Bearer tok" {
			rw.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Method == "POST" {
			var b struct{ ID, Kind, State, Note string }
			json.NewDecoder(r.Body).Decode(&b)
			posts = append(posts, got{r.URL.Path, b.ID, b.Kind, b.State, b.Note})
			if results[b.ID] == "" {
				results[b.ID] = `{"state":"pending"}`
			}
			rw.Write([]byte(`{"seq":1}`))
			return
		}
		if results[r.FormValue("id")] == "" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		rw.Write([]byte(results[r.FormValue("id")]))
	}))
	defer queue.Close()
	token := filepath.Join(t.TempDir(), "tok")
	os.WriteFile(token, []byte("tok\n"), 0o600)
	w.cfg.Wakes = &Wakes{queue.URL, token}
	ctx := context.Background()

	d := w.add("hello")
	w.store.Ask(d.ID, 1, plain("shorter"))
	if _, err := w.store.passOn(ctx); err == nil {
		t.Fatal("a queue that is down went unnoticed")
	}
	down = false
	w.reopen() // a restart forgets nothing
	for range 2 {
		if left, err := w.store.passOn(ctx); !left || err != nil {
			t.Fatal(left, err)
		}
	}
	if len(posts) != 1 || posts[0].target != "/wakes/t3" || posts[0].kind != "draft.outcome" || posts[0].state != Changes || posts[0].note != "shorter" {
		t.Fatalf("%+v", posts)
	}
	if len(w.events("t3:")) != 0 {
		t.Fatal("it is on the old feed as well, so the session would hear it twice")
	}
	if !w.store.data.Drafts[d.ID].Feedback[0].Taken.IsZero() {
		t.Fatal("the page says it arrived before it did")
	}
	id := posts[0].id
	results[id] = "" // the queue lost it
	w.store.passOn(ctx)
	w.store.passOn(ctx)
	if len(posts) != 2 || posts[1].id != id {
		t.Fatalf("a lost one was not posted again under its id: %+v", posts)
	}
	results[id] = `{"state":"done","result":{"delivered":true}}`
	w.store.passOn(ctx)
	if w.store.data.Drafts[d.ID].Feedback[0].Taken.IsZero() {
		t.Fatal("the page does not know it arrived")
	}
	if left, _ := w.store.passOn(ctx); left {
		t.Fatal("something is still on its way")
	}
	// Told in vain: the page must not claim it arrived.
	w.store.Ask(d.ID, w.store.data.Drafts[d.ID].Rev, plain("again"))
	w.store.passOn(ctx)
	if posts[2].id == id {
		t.Fatal("two outcomes share an id")
	}
	results[posts[2].id] = `{"state":"done","result":{"delivered":false}}`
	w.store.passOn(ctx)
	if f := w.store.data.Drafts[d.ID].Feedback[1]; !f.Taken.IsZero() || len(w.store.data.Events) != 0 {
		t.Fatalf("%+v", f)
	}
}
