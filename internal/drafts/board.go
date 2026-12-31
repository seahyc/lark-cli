package drafts

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The board is what waits, and on whom: a machine of the owner's reads its
// threads, scheduled tasks and promises, and posts the list. The page only shows
// it; nothing here changes a thread or a task.

const (
	maxBoard      = 1500 // items
	maxBoardBytes = 1 << 20
	// boardFrom is the one machine whose credential may post the board, by the
	// name the config gives it. Moving the collector is a change of this line.
	boardFrom = "ThinkPad"
)

type Board struct {
	At       time.Time      `json:"at,omitzero"`
	Machines []BoardMachine `json:"machines"`
	Items    []BoardItem    `json:"items"`
}

type BoardMachine struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type BoardThread struct {
	Name    string `json:"name,omitempty"`
	ID      string `json:"id,omitempty"`
	Full    string `json:"full,omitempty"`
	URL     string `json:"url,omitempty"`
	Machine string `json:"machine,omitempty"`
}

type BoardItem struct {
	Group   string       `json:"g"`
	Kind    string       `json:"kind"`
	Key     string       `json:"k"`
	Line    string       `json:"line"`
	Who     string       `json:"who,omitempty"`
	Channel string       `json:"channel,omitempty"`
	Thread  *BoardThread `json:"thread,omitempty"`
	Machine string       `json:"machine,omitempty"`
	Since   string       `json:"since,omitempty"`
	Due     string       `json:"due,omitempty"`
	At      string       `json:"at,omitempty"`
	Every   string       `json:"every,omitempty"`
	URL     string       `json:"url,omitempty"`
}

var boardGroups = []string{"you", "agent", "others", "stuck", "scheduled", "done"}

// tidy takes out what should never have been sent: a credential, or a link
// that is not a web page.
func (b *Board) tidy() {
	text := func(s *string) { *s = secret.ReplaceAllString(*s, "[hidden]") }
	link := func(s *string) {
		if !strings.HasPrefix(*s, "https://") || secret.MatchString(*s) {
			*s = ""
		}
	}
	for i := range b.Machines {
		text(&b.Machines[i].Name)
		text(&b.Machines[i].Error)
	}
	b.Items = slices.DeleteFunc(b.Items, func(i BoardItem) bool { return !slices.Contains(boardGroups, i.Group) })
	for n := range b.Items {
		i := &b.Items[n]
		text(&i.Line)
		text(&i.Who)
		link(&i.URL)
		if i.Thread != nil {
			text(&i.Thread.Name)
			link(&i.Thread.URL)
		}
	}
}

func (s *Store) boardPath() string { return filepath.Join(filepath.Dir(s.path), "board.json") }

// keepBoard replaces the board with what a machine just read.
func (s *Store) keepBoard(b Board) error {
	if len(b.Items) > maxBoard {
		return problem(400, "The board has more than %d items.", maxBoard)
	}
	b.tidy()
	b.At = s.now().UTC()
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if len(raw) > maxBoardBytes {
		return problem(400, "The board is too big.")
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".board-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), s.boardPath())
}

func (s *Store) board() (Board, error) {
	b := Board{Machines: []BoardMachine{}, Items: []BoardItem{}}
	f, err := os.Open(s.boardPath())
	if os.IsNotExist(err) {
		return b, nil
	}
	var raw []byte
	if err == nil {
		defer f.Close()
		raw, err = io.ReadAll(io.LimitReader(f, maxBoardBytes+1))
	}
	if err != nil || len(raw) > maxBoardBytes || json.Unmarshal(raw, &b) != nil {
		return Board{}, problem(500, "The saved board can’t be read. The next one replaces it.")
	}
	return b, nil
}

// routeBoard serves the board and its view, both only to a signed-in owner.
func (p *Page) routeBoard(mux *http.ServeMux) {
	view, err := assets.ReadFile("web/board.html")
	if err != nil {
		panic(err)
	}
	mux.HandleFunc("GET /board", func(w http.ResponseWriter, r *http.Request) {
		if !p.signedIn(r) { // sign in on the page, which comes back here
			http.Redirect(w, r, "/?to=board", http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(view)
	})
	mux.HandleFunc("GET /api/board", func(w http.ResponseWriter, r *http.Request) {
		if p.admit(w, r, nil) {
			b, err := p.store.board()
			answer(w, b, err)
		}
	})
}
