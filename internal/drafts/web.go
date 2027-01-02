package drafts

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed web
var assets embed.FS

const (
	cookieName  = "__Host-drafts"
	sessionLife = 24 * time.Hour // for reading; every send has a passkey of its own
	ticketLife  = 3 * time.Minute
	maxTickets  = 64
)

// approvalTicket is one passkey question that was asked. It is used at most once.
type approvalTicket struct {
	challenge []byte
	statement string // what an approval signs; empty for a sign-in
	id        string
	rev       int
	hash, own string
	at        time.Time // to send it; zero for now
	outside   bool      // a courier sends it
	newest    time.Time // of the conversation, for one that goes out later
	expires   time.Time
	answer    *picked // it signs an answer, and approves no message
}

// picked is an answer on its way to the passkey.
type picked struct {
	choice int
	words  Words
}

// Page is the owner's door.
type Page struct {
	store     *Store
	cfg       *Config
	move      *moving     // under mu
	adding    *pendingKey // under mu
	boot      string
	version   string // of the page's files; a tab that has older ones may show a message incompletely
	mu        sync.Mutex
	closing   <-chan struct{}
	logins    map[string]approvalTicket // anyone may ask to sign in, so these are apart
	approvals map[string]approvalTicket
}

func NewPage(s *Store) *Page {
	return &Page{store: s, cfg: s.cfg, boot: rand.Text()[:8],
		logins: map[string]approvalTicket{}, approvals: map[string]approvalTicket{}}
}

func (p *Page) Handler() http.Handler {
	mux := http.NewServeMux()
	p.version = pageVersion()
	for path, name := range map[string]string{"/{$}": "index.html", "/app.js": "app.js", "/app.css": "app.css", "/icon.svg": "icon.svg", "/board.js": "board.js", "/board.css": "board.css",
		"/sw.js": "sw.js", "/manifest.webmanifest": "manifest.webmanifest", "/icon-180.png": "icon-180.png", "/icon-192.png": "icon-192.png", "/icon-512.png": "icon-512.png"} {
		kind := map[string]string{"html": "text/html", "js": "text/javascript", "css": "text/css", "svg": "image/svg+xml", "webmanifest": "application/manifest+json", "png": "image/png"}[name[strings.LastIndex(name, ".")+1:]]
		body, err := assets.ReadFile("web/" + name)
		if err != nil {
			panic(err)
		}
		if kind != "image/png" {
			kind += "; charset=utf-8"
			body = bytes.ReplaceAll(body, []byte("PAGE_VERSION"), []byte(p.version))
		}
		// The page itself is always sent; its script and style are kept by the
		// browser, which asks each time whether they are still the current ones.
		tag := fmt.Sprintf(`W/"%x"`, sha256.Sum256(body))
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", kind)
			if name != "index.html" && name != "board.html" {
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("ETag", tag)
				if r.Header.Get("If-None-Match") == tag {
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
			squeezed(w, r, func(w http.ResponseWriter) { w.Write(body) })
		})
	}
	mux.HandleFunc("POST /api/login/begin", func(w http.ResponseWriter, r *http.Request) {
		challenge := make([]byte, 32)
		rand.Read(challenge)
		p.ask(w, p.logins, approvalTicket{challenge: challenge})
	})
	mux.HandleFunc("POST /api/login/finish", p.signIn)
	mux.HandleFunc("GET /api/images/{sha}", func(w http.ResponseWriter, r *http.Request) {
		if !p.admit(w, r, nil) {
			return
		}
		raw, kind, err := p.store.image(r.PathValue("sha"))
		if err != nil {
			answer(w, nil, problem(404, "That picture is not here any more."))
			return
		}
		if !slices.Contains(viewable, kind) || r.URL.Query().Has("file") {
			kind = "application/octet-stream" // never opened as a page of this site
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.Header().Set("Content-Type", kind)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(raw)) // Safari plays a video only from ranges
	})
	mux.HandleFunc("GET /api/images/{draft}/{message}/{key}", func(w http.ResponseWriter, r *http.Request) {
		if !p.admit(w, r, nil) {
			return
		}
		raw, kind, err := p.store.picture(r.PathValue("draft"), r.PathValue("message"), r.PathValue("key"))
		if err != nil {
			answer(w, nil, problem(404, "That picture could not be read from Lark."))
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Cache-Control", "private, max-age=86400") // a key always names the same picture
		w.Write(raw)
	})
	mux.HandleFunc("GET /api/drafts", func(w http.ResponseWriter, r *http.Request) {
		if p.admit(w, r, nil) {
			p.wait(w, r)
			squeezed(w, r, func(w http.ResponseWriter) { answer(w, p.list(r.URL.Query().Get("item")), nil) })
		}
	})
	// The page asks this for the message it shows; what is new arrives with the list.
	handle(p, mux, "POST /api/look", func(q Pick) (any, error) {
		p.store.locate(q.ID, talkFresh)
		p.store.listen(q.ID, talkFresh)
		return ok, nil
	})
	handle(p, mux, "POST /api/edit", func(q struct {
		Pick
		Text string `json:"text"`
	}) (any, error) {
		_, err := p.store.Edit(q.ID, q.Rev, q.Text)
		return ok, err
	})
	handle(p, mux, "POST /api/tags", func(q struct {
		Pick
		Tagging
	}) (any, error) {
		_, err := p.store.Tag(q.ID, q.Rev, q.Tagging)
		return ok, err
	})
	handle(p, mux, "POST /api/reject", func(q struct {
		Pick
		Note string `json:"note"`
	}) (any, error) {
		return ok, p.store.Reject(q.ID, q.Rev, q.Note)
	})
	handle(p, mux, "POST /api/hold", func(q struct {
		Pick
		Hold bool `json:"hold"`
	}) (any, error) {
		return ok, p.store.Hold(q.ID, q.Rev, q.Hold)
	})
	handle(p, mux, "POST /api/wait", func(q struct {
		Pick
		Until time.Time `json:"until"`
	}) (any, error) {
		return ok, p.store.Wait(q.ID, q.Rev, q.Until)
	})
	handle(p, mux, "POST /api/cancel", func(q Pick) (any, error) { return ok, p.store.Cancel(q.ID, q.Rev) })
	handle(p, mux, "POST /api/feedback", func(q struct {
		Pick
		Text  string     `json:"text"`
		Notes []Note     `json:"notes"`
		Files []Attached `json:"files"`
	}) (any, error) {
		text, err := p.store.Annotated(q.ID, q.Text, q.Notes, q.Files)
		if err != nil {
			return nil, err
		}
		return ok, p.store.Ask(q.ID, q.Rev, text)
	})
	handle(p, mux, "POST /api/resolve", func(q struct {
		ID       string `json:"id"`
		Comment  string `json:"comment"`
		Resolved bool   `json:"resolved"`
	}) (any, error) {
		return ok, p.store.Resolve(q.ID, q.Comment, "", q.Resolved)
	})
	handle(p, mux, "POST /api/answer", func(q answering) (any, error) {
		words, err := p.store.Annotated(q.ID, q.Words, q.Notes, q.Files)
		if err != nil {
			return nil, err
		}
		return ok, p.store.Answer(q.ID, q.Rev, q.Choice, words, nil)
	})
	mux.HandleFunc("POST /api/answer/begin", p.beginAnswer)
	handle(p, mux, "POST /api/answer/finish", func(q signed) (any, error) {
		t, err := p.redeem(p.approvals, q)
		if err == nil && t.answer == nil {
			err = problem(400, "That was not about an answer.")
		}
		if err != nil {
			return nil, err
		}
		return ok, p.store.Answer(t.id, t.rev, t.answer.choice, t.answer.words, &Proof{Statement: t.statement, Assertion: q.Credential, At: p.store.now()})
	})
	handle(p, mux, "POST /api/replies", func(q struct {
		Pick
		Own string `json:"own"`
	}) (any, error) {
		return ok, p.store.Choose(q.ID, q.Own)
	})
	handle(p, mux, "POST /api/merge", func(q struct {
		Drafts []Pick `json:"drafts"`
	}) (any, error) {
		d, err := p.store.Merge(q.Drafts)
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": d.ID}, nil
	})
	handle(p, mux, "POST /api/split", func(q Pick) (any, error) { return ok, p.store.Split(q.ID, q.Rev) })
	if p.cfg.Move != nil {
		p.routeMove(mux)
	}
	p.routeKeys(mux)
	p.routeAttached(mux)
	p.routeBoard(mux)
	p.routePush(mux)
	mux.HandleFunc("POST /api/approve/begin", p.beginApproval)
	handle(p, mux, "POST /api/approve/finish", p.finishApproval)

	frames := frameSources(p.cfg.VaultLinks)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; media-src 'self'; connect-src 'self'; worker-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; frame-src "+frames)
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		origin, in := p.door(w, r)
		if !in {
			return
		}
		kind, limit := "application/json", int64(128<<10)
		if r.URL.Path == "/api/files" {
			kind, limit = "application/octet-stream", maxAttach
		}
		if r.Method == http.MethodPost && (r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != kind) {
			answer(w, nil, problem(403, "That request did not come from this page."))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/images/") && !strings.HasPrefix(r.URL.Path, "/api/files/") && r.Header.Get("X-Page") != p.version {
			answer(w, nil, problem(http.StatusPreconditionFailed, "This page was updated. Close it and open it again."))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		mux.ServeHTTP(w, r)
	})
}

// door says which origin a request is for, or answers it itself. The page is at
// one address. While it is moving, the new one serves only the files and the
// making of its passkey; afterwards the old one only points to the new.
func (p *Page) door(w http.ResponseWriter, r *http.Request) (origin string, open bool) {
	at, to := p.store.here().Origin, p.cfg.Move
	switch {
	case r.Host == host(at):
		return at, true
	case to != nil && p.store.hasMoved() && r.Host == host(p.cfg.Origin):
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(r.URL.Path, "/api/") {
			http.Redirect(w, r, to.Origin+r.URL.RequestURI(), http.StatusFound)
		} else { // an open tab of the old address: it reloads, and is sent on
			answer(w, nil, problem(http.StatusPreconditionFailed, "This page has moved. Close it and open it again."))
		}
	case to != nil && !p.store.hasMoved() && r.Host == host(to.Origin):
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/enrol/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"error": "This address is not set up yet. Start the move from the old one.", "move_from": p.cfg.Origin})
			return "", false
		}
		return to.Origin, true
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
	return "", false
}

func pageVersion() string {
	h := sha256.New()
	files, _ := assets.ReadDir("web")
	for _, f := range files {
		body, _ := assets.ReadFile("web/" + f.Name())
		h.Write(body)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

var ok = map[string]bool{"ok": true}

// handle adds a call that only a signed-in owner may make.
func handle[Q any](p *Page, mux *http.ServeMux, pattern string, do func(Q) (any, error)) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var q Q
		if !p.admit(w, r, &q) {
			return
		}
		v, err := do(q)
		answer(w, v, err)
	})
}

func (p *Page) admit(w http.ResponseWriter, r *http.Request, q any) bool {
	if !p.signedIn(r) {
		answer(w, nil, problem(401, "Sign in to continue."))
		return false
	}
	if r.Method == http.MethodPost && json.NewDecoder(r.Body).Decode(q) != nil {
		answer(w, nil, problem(400, "The page sent something unreadable. Reload it."))
		return false
	}
	return true
}

func (p *Page) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	return p.store.session(c.Value)
}

// ask keeps a ticket and answers with what the browser's passkey needs.
func (p *Page) ask(w http.ResponseWriter, in map[string]approvalTicket, t approvalTicket) {
	name := rand.Text()
	t.expires = p.store.now().Add(ticketLife)
	p.mu.Lock()
	oldest := ""
	for id, have := range in {
		if !p.store.now().Before(have.expires) {
			delete(in, id)
		} else if oldest == "" || have.expires.Before(in[oldest].expires) {
			oldest = id
		}
	}
	if len(in) >= maxTickets {
		delete(in, oldest)
	}
	in[name] = t
	p.mu.Unlock()
	at := p.store.here()
	keys := []map[string]string{}
	for _, k := range at.Keys {
		keys = append(keys, map[string]string{"type": "public-key", "id": k.ID})
	}
	answer(w, map[string]any{"ticket": name, "options": map[string]any{
		"challenge": b64.EncodeToString(t.challenge), "rpId": at.RPID, "allowCredentials": keys,
		"userVerification": "required", "timeout": ticketLife.Milliseconds(),
	}}, nil)
}

type signed struct {
	Ticket     string    `json:"ticket"`
	Credential Assertion `json:"credential"`
}

// redeem uses a ticket up and checks the passkey's answer to it.
func (p *Page) redeem(in map[string]approvalTicket, q signed) (approvalTicket, error) {
	p.mu.Lock()
	t, found := in[q.Ticket]
	delete(in, q.Ticket)
	p.mu.Unlock()
	if !found || !p.store.now().Before(t.expires) {
		return t, problem(400, "That took too long. Try again.")
	}
	at := p.store.here()
	if err := verifyAssertion(q.Credential, at.Keys, at.RPID, at.Origin, t.challenge); err != nil {
		return t, problem(403, "The passkey could not be verified. Nothing was sent.")
	}
	return t, nil
}

func (p *Page) signIn(w http.ResponseWriter, r *http.Request) {
	var q signed
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		answer(w, nil, problem(400, "The page sent something unreadable. Reload it."))
		return
	}
	if _, err := p.redeem(p.logins, q); err != nil {
		answer(w, nil, err)
		return
	}
	token := rand.Text() + rand.Text()
	if err := p.store.keepSession(token); err != nil {
		answer(w, nil, err)
		return
	}
	setSession(w, token)
	answer(w, ok, nil)
}

func setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLife.Seconds())})
}

type answering struct {
	Pick
	Choice int        `json:"choice"`
	Words  string     `json:"words"`
	Notes  []Note     `json:"notes"`
	Files  []Attached `json:"files"`
}

// beginAnswer asks for the passkey over a choice about an exact text.
func (p *Page) beginAnswer(w http.ResponseWriter, r *http.Request) {
	var q answering
	if !p.admit(w, r, &q) {
		return
	}
	words, err := p.store.Annotated(q.ID, q.Words, q.Notes, q.Files)
	statement := ""
	if err == nil && q.Rev == 0 {
		err = problem(400, "Say which version you read.")
	}
	if err == nil {
		statement, err = p.store.Statement(q.ID, q.Rev, q.Choice, words, rand.Text())
	}
	if err != nil {
		answer(w, nil, err)
		return
	}
	digest := sha256.Sum256([]byte(statement))
	p.ask(w, p.approvals, approvalTicket{challenge: digest[:], statement: statement, id: q.ID, rev: q.Rev, answer: &picked{q.Choice, words}})
}

type approval struct {
	Pick
	Hash string    `json:"hash"`
	Own  string    `json:"own"`
	Seen string    `json:"seen"` // the last message of the conversation on the page
	At   time.Time `json:"send_at,omitzero"`
}

func (p *Page) beginApproval(w http.ResponseWriter, r *http.Request) {
	var q approval
	if !p.admit(w, r, &q) {
		return
	}
	if err := p.store.Check(q.ID, q.Rev, q.Hash, q.Own); err != nil {
		answer(w, nil, err)
		return
	}
	var newest time.Time
	where := p.store.locate(q.ID, 0)
	outside := p.store.outside(q.ID)
	err, when := p.store.checkAt(q.At), "now"
	switch {
	case err != nil:
	case q.At.IsZero() && !outside:
		err = p.store.Overtaken(q.ID, q.Seen)
	case q.At.IsZero():
		newest, err = p.store.Baseline(q.ID, q.Seen)
	default:
		when = q.At.UTC().Format(time.RFC3339Nano)
		newest, err = p.store.Baseline(q.ID, q.Seen)
	}
	if err == nil { // the chat was read again as well: its people may have changed
		await(where)
		err = p.store.Check(q.ID, q.Rev, q.Hash, q.Own)
	}
	if err != nil {
		answer(w, nil, err)
		return
	}
	// The passkey signs a digest of exactly what is approved.
	statement, _ := json.Marshal(map[string]any{"approve": q.ID, "rev": q.Rev, "message_sha256": q.Hash, "replies": q.Own, "send_at": when, "nonce": rand.Text()})
	digest := sha256.Sum256(statement)
	p.ask(w, p.approvals, approvalTicket{challenge: digest[:], statement: string(statement), id: q.ID, rev: q.Rev, hash: q.Hash, own: q.Own, at: q.At, newest: newest, outside: outside})
}

func (p *Page) finishApproval(q signed) (any, error) {
	t, err := p.redeem(p.approvals, q)
	if err == nil && t.answer != nil {
		err = problem(400, "That was about an answer, not a message.")
	}
	if err != nil {
		return nil, err
	}
	proof := Proof{Statement: t.statement, Assertion: q.Credential, At: p.store.now()}
	if t.outside || !t.at.IsZero() {
		d, err := p.store.Schedule(t.id, t.rev, t.hash, t.own, t.at, t.newest, proof)
		if err != nil {
			return nil, err
		}
		if t.at.IsZero() {
			if d = p.store.Settle(d.ID, 25*time.Second); d == nil {
				return nil, errGone
			}
			switch d.State {
			case Waiting:
				return map[string]string{"state": d.State, "warning": d.Stopped}, nil
			case Unsure:
				return map[string]string{"state": d.State, "warning": "It is not clear whether the message to " + d.To.Name + " was sent. Check the chat. It will not be sent again."}, nil
			}
		}
		return map[string]string{"state": d.State, "warning": ""}, nil
	}
	d, err := p.store.Send(t.id, t.rev, t.hash, t.own, proof)
	if err != nil {
		return nil, err
	}
	warning := ""
	switch d.State {
	case Waiting: // the bot's request was not given, or Lark refused the answer
		warning = d.Stopped
	case Sent: // the copy to the whole group may have failed
		warning = d.Note
	case Failed:
		warning = "Lark refused the message, so it was not sent. The thread knows. Lark said: " + d.Note
	case Unsure:
		warning = "It is not clear whether the message to " + d.To.Name + " was sent. Check the chat. It will not be sent again."
	}
	return map[string]string{"state": d.State, "warning": warning}, nil
}

// ---- what the page shows ----

// Segment is a piece of a line, taken from the content that will be sent.
type Segment struct {
	Text   string `json:"text"`
	Href   string `json:"href,omitempty"`
	At     string `json:"at,omitempty"`
	Who    string `json:"who,omitempty"` // the open_id of At
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Image  string `json:"image,omitempty"` // SHA-256
	Cover  string `json:"cover,omitempty"` // of a video; Image is then the video
	File   string `json:"file,omitempty"`  // SHA-256 of a file to download; Text is its name
	Size   int    `json:"size,omitempty"`
}

// lines reads back Lark content, so the page shows what goes out and not what
// somebody meant to write.
func lines(p Payload, names map[string]string) [][]Segment {
	out := [][]Segment{}
	if p.MsgType == "text" {
		var c struct{ Text string }
		json.Unmarshal([]byte(p.Content), &c)
		for _, line := range strings.Split(atNames(c.Text), "\n") {
			out = append(out, []Segment{{Text: line}})
		}
		return out
	}
	if p.MsgType == "interactive" {
		return cardLines(p.Content, names)
	}
	var post map[string]struct {
		Content [][]struct {
			Tag, Text, Href string
			UserID          string `json:"user_id"`
			ImageKey        string `json:"image_key"`
			FileKey         string `json:"file_key"`
			Style           []string
		}
	}
	json.Unmarshal([]byte(p.Content), &post)
	for _, line := range post["en_us"].Content {
		segments := []Segment{}
		for _, e := range line {
			switch s := (Segment{Text: e.Text}); e.Tag {
			case "at":
				name := names[e.UserID]
				if name == "" {
					name = e.UserID
				}
				segments = append(segments, Segment{At: name, Who: e.UserID})
			case "img":
				segments = append(segments, Segment{Image: strings.TrimPrefix(e.ImageKey, imageRef)})
			case "media":
				segments = append(segments, Segment{Image: strings.TrimPrefix(e.FileKey, imageRef), Cover: strings.TrimPrefix(e.ImageKey, imageRef)})
			case "a":
				s.Href = e.Href
				segments = append(segments, s)
			default:
				for _, style := range e.Style {
					s.Bold, s.Italic = s.Bold || style == "bold", s.Italic || style == "italic"
				}
				segments = append(segments, s)
			}
		}
		out = append(out, segments)
	}
	return out
}

type view struct {
	ID        string        `json:"id"`
	Rev       int           `json:"rev"`
	Hash      string        `json:"hash"`
	To        Place         `json:"to"`
	Reply     *Quote        `json:"reply,omitempty"`
	Why       string        `json:"why"`
	Lines     [][]Segment   `json:"lines"`
	Text      string        `json:"text"`
	Images    []Image       `json:"images,omitempty"`
	Sender    string        `json:"sender"`
	Threads   []Origin      `json:"threads"`
	Expires   time.Time     `json:"expires"`
	Warnings  []string      `json:"warnings,omitempty"`
	Linked    []Said        `json:"linked,omitempty"`
	Edited    bool          `json:"edited,omitempty"`
	Merged    bool          `json:"merged,omitempty"`
	Parts     []string      `json:"parts,omitempty"`   // the drafts in a combined one
	Changes   bool          `json:"changes,omitempty"` // waits for the thread, not for the owner
	Feedback  []Feedback    `json:"feedback,omitempty"`
	Before    string        `json:"before,omitempty"`
	Comments  []Comment     `json:"comments,omitempty"`
	Versions  []Version     `json:"versions,omitempty"`
	Changed   string        `json:"changed,omitempty"`
	Held      bool          `json:"held,omitempty"`
	Due       time.Time     `json:"due,omitzero"`
	Updated   time.Time     `json:"updated"`
	Chat      string        `json:"chat,omitempty"` // opens it in Lark
	Decided   time.Time     `json:"decided,omitzero"`
	State     string        `json:"state,omitempty"` // how a decided one ended
	Note      string        `json:"note,omitempty"`
	App       string        `json:"app"`
	Kind      string        `json:"kind"`
	Until     string        `json:"until,omitempty"`
	CheckAt   time.Time     `json:"check_at,omitzero"`
	Stuck     *Stuck        `json:"stuck,omitempty"`
	Missed    int           `json:"missed,omitempty"`
	Moved     int           `json:"moved,omitempty"`
	Progress  string        `json:"progress,omitempty"`
	Recommend string        `json:"recommend,omitempty"`
	SendAt    time.Time     `json:"send_at,omitzero"`
	Stopped   string        `json:"stopped,omitempty"`
	Later     bool          `json:"scheduled,omitempty"` // approved for SendAt; before that SendAt is a proposal
	Replies   string        `json:"replies"`             // who answers them; "" for the bot
	Said      []Said        `json:"said,omitempty"`      // the conversation it joins
	Unread    bool          `json:"unread,omitempty"`    // Lark could not be asked just now
	Parent    string        `json:"parent,omitempty"`    // the message it answers
	Tags      []Tag         `json:"tags,omitempty"`      // who it mentions
	Loose     []Loose       `json:"loose,omitempty"`     // names to settle before it can go out
	People    []Tag         `json:"people,omitempty"`    // who can be tagged
	Lost      bool          `json:"lost,omitempty"`      // Lark did not say just now what chat this is
	Known     time.Time     `json:"known,omitzero"`      // when Lark last said what chat this is and who is in it
	Looked    bool          `json:"looked,omitempty"`    // Lark was asked about the thread
	Newer     int           `json:"newer,omitempty"`     // how many of those came after it was written
	Stale     string        `json:"stale,omitempty"`     // why it may no longer fit
	Question  *Question     `json:"question,omitempty"`
	Answer    *Answer       `json:"answer,omitempty"`
	Vault     *VaultRequest `json:"vault,omitempty"`
	Outside   *Outside      `json:"outside,omitempty"`
	Offline   string        `json:"offline,omitempty"` // the machine it waits for
	Bot       bool          `json:"bot,omitempty"`     // the bot's own proposal
	Check     *recipient    `json:"recipient,omitempty"`

	Also bool `json:"also_to_group,omitempty"` // a copy of the reply goes to the whole group
}

func (d *Draft) kind() string {
	switch {
	case d.Payload.Outside != nil && d.Payload.Outside.Subject != "":
		return "Email"
	case d.Payload.Outside != nil && d.To.Direct:
		return "Private chat"
	case d.Payload.Outside != nil:
		return "Group"
	case d.To.Direct:
		return "Your chat"
	case d.Payload.ParentID != "":
		return "Thread reply"
	case d.To.Members <= 2: // the bot is not counted
		return "Private group"
	}
	return "Group"
}

// wait holds a request until the page's version is not the newest any more.
func (p *Page) wait(w http.ResponseWriter, r *http.Request) {
	http.NewResponseController(w).SetReadDeadline(time.Time{}) // else the wait looks like a slow request
	stop := time.After(25 * time.Second)
	for {
		p.store.mu.Lock()
		now, moved := p.stamp(), p.store.moved
		p.store.mu.Unlock()
		if r.URL.Query().Get("after") != now {
			return
		}
		select {
		case <-moved:
		case <-stop:
			return
		case <-p.closing:
			return
		case <-r.Context().Done():
			return
		}
	}
}

// stamp names the state the page shows. Another process starts another row.
func (p *Page) stamp() string { return fmt.Sprintf("%s-%d", p.boot, p.store.version) }

func (p *Page) view(d *Draft, around *talk) view {
	v := view{ID: d.ID, Rev: d.Rev, Hash: d.Payload.Hash(), To: d.To, Reply: d.Reply, Why: atNames(d.Why),
		Lines: lines(d.Payload, d.Names), Text: d.Readable(), Images: d.Images, Sender: p.cfg.SenderName, Threads: d.Origins,
		Expires: d.Expires, Warnings: d.Warnings, Edited: d.Edited, Merged: len(d.Sources) > 0, Parts: d.Sources,
		Changes: d.State == Changes, Held: d.State == Held, Feedback: d.Feedback, Before: d.Before, Changed: d.Changed, Versions: d.Versions, Comments: p.store.Comments(d),
		Due: d.Due, Updated: d.Updated, Decided: d.Decided, Note: d.Note, App: d.app(), Outside: d.Payload.Outside, Offline: p.store.offline(d), Kind: d.kind(), Until: d.Until,
		CheckAt: d.Check, Stuck: d.Stuck, Missed: d.Missed, Moved: d.Moved, Progress: d.Progress, Recommend: d.Recommend,
		SendAt: d.SendAt, Stopped: d.Stopped, Later: d.State == Scheduled, Also: d.Payload.AlsoToGroup, Bot: d.Bot, Check: p.store.recipient(d)}
	if d.Payload.Outside != nil {
		v.Sender = "You"
		if v.Lines = lines(d.Payload, nil); len(d.Images) > 0 {
			for _, i := range d.Images {
				if i.File {
					v.Lines = append(v.Lines, []Segment{{File: i.SHA, Text: i.Name, Size: i.Size}})
					continue
				}
				v.Lines = append(v.Lines, []Segment{{Image: i.SHA, Cover: i.Cover}})
			}
		}
	}
	if d.Question != nil {
		v.App, v.Kind, v.Question, v.Answer = "Decisions", "", d.Question, d.Answer
		if d.Question.Link != "" {
			v.App = "To read"
		}
	}
	if d.open() && d.Question == nil {
		if around != nil {
			v.Said, v.Unread = unmarkedSaid(around.said), around.failed
		}
		v.Parent = d.Payload.ParentID
		after := d.since(v.Said)
		v.Newer = len(after)
		switch old := p.store.now().Sub(d.Updated); {
		case d.State == Scheduled: // it stops by itself
		case len(after) > 0 && d.close():
			v.Stale = after[len(after)-1].From + " wrote there after this was written"
		case old > oldAfter:
			v.Stale = fmt.Sprintf("Written %d days ago", max(1, int(old.Hours()/24)))
			if old < 2*oldAfter {
				v.Stale = "Written more than a day ago"
			}
		}
	}
	v.Linked = unmarkedSaid(p.linked(d))
	if d.Reply != nil {
		v.Reply = &Quote{From: d.Reply.From, Text: unmarked(d.Reply.Text)}
	}
	if d.Question == nil && d.Payload.Outside == nil {
		p.address(&v, d, around)
	}
	if d.pending() && d.Question == nil && d.Payload.Outside == nil {
		v.Replies = d.replier()
	} else if d.State == Scheduled {
		v.Replies = d.Own
	}
	if !d.To.New && d.Question == nil && d.Payload.Outside == nil {
		v.Chat = "https://applink.larksuite.com/client/chat/open?openChatId=" + url.QueryEscape(d.To.ID)
	}
	if !d.Decided.IsZero() || d.State == Sending {
		v.State = d.State
	}
	return v
}

// address says exactly where a message goes and whom it mentions.
func (p *Page) address(v *view, d *Draft, around *talk) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	v.Tags = p.store.tags(d)
	if !d.open() {
		return
	}
	v.Loose, v.Looked, v.Known = p.store.loose(d), around != nil || d.To.New, d.Updated
	if w := p.store.where(d); w != nil {
		if v.Lost = w.lost; !w.at.IsZero() {
			avatar := v.To.Avatar
			v.To, v.Known = w.place, w.at
			v.To.Avatar = avatar
		}
	}
	names := p.store.people(d)
	for id := range names {
		v.People = append(v.People, p.store.tag(id, d, names))
	}
	slices.SortFunc(v.People, func(a, b Tag) int { return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID) })
}

// linked are the messages the links in a draft point to, each once, without those
// the conversation above it already shows.
func (p *Page) linked(d *Draft) (out []Said) {
	for _, m := range d.Linked {
		if !strings.HasPrefix(m.Link, "https://") || !strings.Contains(d.Text+" "+d.Why, m.Link) || slices.ContainsFunc(out, func(o Said) bool { return o.Link == m.Link }) {
			continue
		}
		if m.ID != "" && m.From == "" {
			m.From = p.cfg.SenderName
		}
		out = append(out, m)
	}
	return out
}

// list is everything the page shows: what is not decided, what was in the last
// days, and the item its address names, however long ago that was settled.
func (p *Page) list(item string) any {
	open, past := []view{}, []view{}
	p.store.mu.Lock()
	now := p.stamp()
	talks := map[string]*talk{}
	for id, t := range p.store.talks {
		talks[id] = t
	}
	p.store.mu.Unlock()
	waiting, decided := p.store.Lists()
	for _, d := range waiting {
		open = append(open, p.view(d, talks[d.ID]))
	}
	for _, d := range decided[:min(len(decided), 60)] {
		past = append(past, p.view(d, nil))
	}
	asked, vault := p.store.vaultViews()
	open = append(open, asked...)
	out := map[string]any{"drafts": open, "decided": past, "version": now, "vault": vault}
	if p.cfg.Move != nil && !p.store.hasMoved() {
		out["move"] = p.cfg.Move.Origin
	}
	if d := p.store.Linked(item); d != nil {
		if d.ID != item {
			out["instead"] = d.ID
		}
		if !d.open() && !slices.ContainsFunc(past, func(v view) bool { return v.ID == d.ID }) {
			out["decided"] = append(past, p.view(d, nil))
		}
	}
	return out
}

func sessionKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// session reports whether a cookie is a signed-in owner's. Sessions outlive a restart.
func (s *Store) session(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.data.Sessions[sessionKey(token)])
}

func (s *Store) keepSession(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Sessions == nil {
		s.data.Sessions = map[string]time.Time{}
	}
	for id, until := range s.data.Sessions {
		if !s.now().Before(until) {
			delete(s.data.Sessions, id)
		}
	}
	s.data.Sessions[sessionKey(token)] = s.now().Add(sessionLife)
	return s.save()
}

func (s *Store) outside(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	return d != nil && d.Payload.Outside != nil
}
