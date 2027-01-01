package drafts

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Enrol serves one page that makes the first passkey of a page at a new address,
// so that it never rests on the old address or whoever serves it. It stands in
// for the service: only the holder of the link can add a key, once, and done is
// given the public half to put in the settings.
func Enrol(at Address, ownerName string, life time.Duration, done func(Key)) (http.Handler, string, error) {
	if err := at.check(); err != nil {
		return nil, "", err
	}
	bare := &Store{cfg: &Config{Origin: at.Origin, RPID: at.RPID, OwnerName: ownerName}, now: time.Now}
	bare.at.Store(&Owner{Origin: at.Origin, RPID: at.RPID}) // nobody yet
	page := NewPage(bare).Handler()
	ticket, expires := "first-"+rand.Text(), time.Now().Add(life)
	var mu sync.Mutex
	var challenge []byte
	used := false
	open := func(w http.ResponseWriter, given string) bool {
		if given != ticket || used || !time.Now().Before(expires) {
			answer(w, nil, problem(403, "This link has been used or is too old. Ask for a new one."))
			return false
		}
		return true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if r.URL.Path == "/done" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				io.WriteString(w, "Passkey added. You can close this.\n")
				return
			}
			page.ServeHTTP(w, r)
			return
		}
		var q struct {
			Ticket string `json:"ticket"`
			created
		}
		if r.Method != http.MethodPost || (r.URL.Path != "/api/enrol/begin" && r.URL.Path != "/api/enrol/finish") {
			answer(w, nil, problem(401, "This page only adds a passkey."))
			return
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q) != nil {
			answer(w, nil, problem(400, "The page sent something unreadable. Reload it."))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if !open(w, q.Ticket) {
			return
		}
		if r.URL.Path == "/api/enrol/begin" {
			challenge = make([]byte, 32)
			rand.Read(challenge)
			answer(w, map[string]any{"options": creation(at.RPID, ownerName, challenge)}, nil)
			return
		}
		key, err := q.created.verify(&at, challenge)
		if err != nil || challenge == nil {
			answer(w, nil, problem(403, "That passkey could not be added. Reload and try again."))
			return
		}
		used = true
		answer(w, map[string]string{"url": at.Origin + "/done"}, nil)
		done(key)
	}), at.Origin + "/#enrol=" + ticket, nil
}
