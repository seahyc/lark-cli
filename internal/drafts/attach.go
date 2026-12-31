package drafts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

// What the owner attaches to his feedback, comments and answers. It is apart from
// the pictures of a draft: none of it is ever sent to a chat.
const (
	maxAttach   = 20 << 20
	maxAttached = 10      // in one send
	maxStored   = 1 << 30 // on the server, all together
	// An unsent comment stays in the owner's browser this long, and so does its file.
	unsentFor = 30 * 24 * time.Hour
)

// Attached is one file, named by its hash.
type Attached struct {
	SHA   string `json:"sha256"`
	Name  string `json:"name"`
	Size  int    `json:"size"`
	Image bool   `json:"image,omitempty"` // a picture the page shows; anything else it offers to download
}

func (s *Store) attachPath(sha string) string {
	return filepath.Join(filepath.Dir(s.path), "attached", sha)
}

// fileName keeps the last part of a name, without what could mislead a reader or a path.
func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || !unicode.IsPrint(r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	if r := []rune(name); len(r) > 100 {
		name = string(r[len(r)-100:]) // the end has the extension
	}
	if strings.Trim(name, "._ ") == "" {
		return "file"
	}
	return name
}

func shown(kind string) bool { return kind != mp4 && slices.Contains(viewable, kind) }

// Attach stores one file. It is named by a send, or forgotten.
func (s *Store) Attach(name string, raw []byte) (*Attached, error) {
	if len(raw) == 0 || len(raw) > maxAttach {
		return nil, problem(413, "A file can be at most 20 MB, and not empty.")
	}
	dir := filepath.Dir(s.attachPath("x"))
	stored := 0
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if info, err := f.Info(); err == nil {
			stored += int(info.Size())
		}
	}
	if stored+len(raw) > maxStored {
		return nil, problem(507, "The page has no room for more files.")
	}
	sum := sha256.Sum256(raw)
	a := &Attached{SHA: hex.EncodeToString(sum[:]), Name: fileName(name), Size: len(raw), Image: shown(http.DetectContentType(raw))}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return nil, err
	}
	return a, os.Rename(f.Name(), s.attachPath(a.SHA))
}

func (s *Store) attachment(name string) ([]byte, error) {
	if !sha.MatchString(name) {
		return nil, fmt.Errorf("not a file: %q", name)
	}
	raw, err := os.ReadFile(s.attachPath(name))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != name {
		return nil, fmt.Errorf("file %s has changed", name)
	}
	return raw, nil
}

// attached takes from the page only which file it is and what to call it.
func (s *Store) attached(files []Attached) ([]Attached, error) {
	var out []Attached
	for _, f := range files {
		raw, err := s.attachment(f.SHA)
		if err != nil {
			return nil, problem(400, "%s is not on the server any more. Attach it again.", fileName(f.Name))
		}
		out = append(out, Attached{SHA: f.SHA, Name: fileName(f.Name), Size: len(raw), Image: shown(http.DetectContentType(raw))})
	}
	return out, nil
}

func size(n int) string {
	if n < 1e6 {
		return fmt.Sprintf("%d KB", max(1, (n+500)/1000))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

// named is one line for each file, as people and sessions read it.
func named(files []Attached) string {
	var lines []string
	for _, f := range files {
		lines = append(lines, fmt.Sprintf("[attached: %s, %s]", f.Name, size(f.Size)))
	}
	return strings.Join(lines, "\n")
}

// files are all the files of an item, each once.
func (d *Draft) files() (out []Attached) {
	add := func(files []Attached) {
		for _, f := range files {
			if !slices.ContainsFunc(out, func(o Attached) bool { return o.SHA == f.SHA }) {
				out = append(out, f)
			}
		}
	}
	for _, c := range d.Comments {
		add(c.Files)
		for _, r := range c.Replies {
			add(r.Files)
		}
	}
	for _, f := range d.Feedback {
		add(f.Files)
		for _, n := range f.Notes {
			add(n.Files)
		}
	}
	if a := d.Answer; a != nil {
		add(a.Files)
		for _, n := range a.Notes {
			add(n.Files)
		}
	}
	return out
}

// sweepAttached deletes files no listed item names: an unsent one after a month.
func (s *Store) sweepAttached() {
	used, gone := map[string]bool{}, map[string]bool{}
	for _, d := range s.data.Drafts {
		old := !d.Decided.IsZero() && s.now().Sub(d.Decided) >= Lifetime
		for _, f := range d.files() {
			if old {
				gone[f.SHA] = true
			} else {
				used[f.SHA] = true
			}
		}
	}
	files, _ := os.ReadDir(filepath.Dir(s.attachPath("x")))
	for _, f := range files {
		info, err := f.Info()
		if err != nil || used[f.Name()] {
			continue
		}
		if gone[f.Name()] || s.now().Sub(info.ModTime()) > unsentFor {
			if err := os.Remove(s.attachPath(f.Name())); err != nil {
				log.Printf("a file stays: %v", err)
			}
		}
	}
}

func (p *Page) routeAttached(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/files", func(w http.ResponseWriter, r *http.Request) {
		if !p.signedIn(r) {
			answer(w, nil, problem(401, "Sign in to continue."))
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			answer(w, nil, problem(413, "A file can be at most 20 MB."))
			return
		}
		a, err := p.store.Attach(r.URL.Query().Get("name"), raw)
		answer(w, a, err)
	})
	mux.HandleFunc("GET /api/files/{sha}", func(w http.ResponseWriter, r *http.Request) {
		if !p.admit(w, r, nil) {
			return
		}
		raw, err := p.store.attachment(r.PathValue("sha"))
		if err != nil {
			answer(w, nil, problem(404, "That file is not here any more."))
			return
		}
		kind := http.DetectContentType(raw)
		if !shown(kind) || r.URL.Query().Has("name") {
			kind = "application/octet-stream" // never opened as a page of this site
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName(r.URL.Query().Get("name"))}))
		}
		w.Header().Set("Content-Type", kind)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(raw))
	})
}
