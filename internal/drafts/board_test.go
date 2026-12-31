package drafts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestTheBoard(t *testing.T) {
	w := newWorld(t)
	sum := sha256.Sum256([]byte("checker"))
	w.cfg.Clients = append(w.cfg.Clients, Client{Name: "Checker", Prefix: "recipients:", Only: "recipients", TokenSHA256: hex.EncodeToString(sum[:])})
	send := func(token string, body any) int {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/agent/board", bytes.NewReader(raw))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		return w.do(w.agent, r, nil)
	}
	posted := Board{Items: []BoardItem{
		{Group: "you", Line: "key ghp_abcdefghijklmnopqrstuvwxyz0123456789", URL: "javascript:alert(1)", Thread: &BoardThread{Name: "n", URL: "https://t3.example.com/a"}},
		{Group: "nonsense", Line: "dropped"},
	}}
	for token, want := range map[string]int{"": 401, "wrong": 401, "chris": 403, "mac": 403, "checker": 403, "thinkpad": 200} {
		if code := send(token, posted); code != want {
			t.Fatalf("%q posted: %d, want %d", token, code, want)
		}
	}
	read := func() (int, Board) {
		var b Board
		r := httptest.NewRequest("GET", origin+"/api/board", nil)
		r.Header.Set("X-Page", pageVersion())
		return w.do(w.page, r, &b), b
	}
	view := func() int { return w.do(w.page, httptest.NewRequest("GET", origin+"/board", nil), nil) }
	if code, _ := read(); code != 401 {
		t.Fatalf("a stranger read the board: %d", code)
	}
	if code := view(); code != 303 {
		t.Fatalf("a stranger opened the view: %d", code)
	}
	w.signIn()
	if code := view(); code != 200 {
		t.Fatalf("the owner could not open the view: %d", code)
	}
	code, b := read()
	if code != 200 || len(b.Items) != 1 || strings.Contains(b.Items[0].Line, "ghp_") || b.Items[0].URL != "" || b.Items[0].Thread.URL == "" {
		t.Fatalf("board answered %d %+v", code, b.Items)
	}

	// Too big is refused and leaves what was there; a bad file spoils only itself.
	big := Board{Items: []BoardItem{{Group: "you", Line: strings.Repeat("a ", 1<<20)}}}
	if code := send("thinkpad", big); code != 400 {
		t.Fatalf("an over-size board: %d", code)
	}
	if code, b := read(); code != 200 || len(b.Items) != 1 {
		t.Fatalf("after an over-size post: %d, %d items", code, len(b.Items))
	}
	d := w.add("Still here.")
	for _, bad := range []string{"{not json", strings.Repeat(" ", maxBoardBytes+1)} {
		if err := os.WriteFile(w.store.boardPath(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, _ := read(); code != 500 {
			t.Fatalf("a bad board file: %d", code)
		}
		w.reopen()
		r := httptest.NewRequest("GET", origin+"/api/drafts", nil)
		r.Header.Set("X-Page", pageVersion())
		w.signIn()
		var list struct{ Drafts []struct{ ID string } }
		if code := w.do(w.page, r, &list); code != 200 || len(list.Drafts) != 1 || list.Drafts[0].ID != d.ID {
			t.Fatalf("the page with a bad board file: %d %+v", code, list)
		}
	}
	if err := os.Remove(w.store.boardPath()); err != nil {
		t.Fatal(err)
	}
	if code, b := read(); code != 200 || len(b.Items) != 0 {
		t.Fatalf("with no board file: %d", code)
	}
}
