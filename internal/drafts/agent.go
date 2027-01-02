package drafts

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// AgentHandler is the door for programs that write drafts. A credential covers
// one machine's sessions. There is deliberately no call here that approves,
// edits as the owner, or sends.
func (s *Store) AgentHandler() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, do func(c Client, r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			c, ok := s.client(r)
			if !ok {
				answer(w, nil, problem(401, "This machine's credential is not accepted."))
				return
			}
			if (c.Only != "" || strings.HasSuffix(pattern, " /agent/recipients")) && !strings.HasSuffix(pattern, " /agent/"+c.Only) {
				answer(w, nil, problem(403, "This credential is not for that."))
				return
			}
			limit := int64(256 << 10)
			if pattern == "POST /agent/images" { // or a file
				limit = maxVideo + 1
			}
			if pattern == "POST /agent/board" {
				limit = 1 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			got, err := do(c, r)
			answer(w, got, err)
		})
	}
	// read decodes a request and checks that its session is this machine's.
	read := func(c Client, r *http.Request) (Request, error) {
		var q Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return q, problem(400, "The request is not valid JSON.")
		}
		if err := q.Origin.on(c); err != nil {
			return q, err
		}
		q.bot = c.Bot
		return q, nil
	}
	handle("POST /agent/drafts", func(c Client, r *http.Request) (any, error) {
		q, err := read(c, r)
		if err != nil {
			return nil, err
		}
		return s.brief(s.Add(q))
	})
	handle("POST /agent/questions", func(c Client, r *http.Request) (any, error) {
		var q QuestionRequest
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return nil, problem(400, "The request is not valid JSON.")
		}
		if err := q.Origin.on(c); err != nil {
			return nil, err
		}
		return s.brief(s.Question(q))
	})
	// An answer the owner typed to a session. The machine reads the message in its
	// own tool; any session there may record it, also for another session's question.
	handle("POST /agent/questions/{id}/answer", func(c Client, r *http.Request) (any, error) {
		if c.NoAnswers {
			return nil, problem(403, "This machine may file questions, not answer them. The owner answers on the page.")
		}
		var q struct {
			Choice int    `json:"choice"`
			Words  string `json:"words"`
			Said   Spoken `json:"said"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return nil, problem(400, "The request is not valid JSON.")
		}
		if err := q.Said.Recorded.on(c); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(q.Said.URL, "https://") {
			q.Said.URL = ""
		}
		return s.brief(s.Record(r.PathValue("id"), q.Choice, q.Words, q.Said))
	})
	// What the machine's vault waits for, as `agent-vault phone requests --follow` prints it.
	handle("POST /agent/vault", func(c Client, r *http.Request) (any, error) {
		var page VaultPage
		if json.NewDecoder(r.Body).Decode(&page) != nil {
			return nil, problem(400, "The request is not valid JSON.")
		}
		return ok, s.Vault(c, page)
	})
	handle("POST /agent/board", func(c Client, r *http.Request) (any, error) {
		var b Board
		if c.Name != boardFrom || c.Bot {
			return nil, problem(403, "This machine does not send the board.")
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			return nil, problem(400, "The request is not a board.")
		}
		return ok, s.keepBoard(b)
	})
	handle("GET /agent/recipients", func(c Client, r *http.Request) (any, error) { return s.Goings(), nil })
	handle("POST /agent/recipients", func(c Client, r *http.Request) (any, error) {
		var q struct {
			Checks []Check `json:"checks"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return nil, problem(400, "The request is not valid JSON.")
		}
		return struct{}{}, s.Looked(q.Checks)
	})
	handle("POST /agent/images", func(c Client, r *http.Request) (any, error) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, errBigImage
		}
		if r.URL.Query().Has("file") {
			return s.KeepFile(raw)
		}
		return s.KeepImage(raw)
	})
	handle("POST /agent/drafts/{id}/replace", func(c Client, r *http.Request) (any, error) {
		q, err := read(c, r)
		if err != nil {
			return nil, err
		}
		return s.brief(s.Replace(r.PathValue("id"), q))
	})
	handle("POST /agent/drafts/{id}/withdraw", func(c Client, r *http.Request) (any, error) {
		q, err := read(c, r)
		if err != nil {
			return nil, err
		}
		return s.brief(s.Withdraw(r.PathValue("id"), q.Origin.ID))
	})
	handle("POST /agent/drafts/{id}/comments/{comment}/reply", func(c Client, r *http.Request) (any, error) {
		q, err := read(c, r)
		if err != nil {
			return nil, err
		}
		return ok, s.Reply(r.PathValue("id"), r.PathValue("comment"), q.Origin.ID, q.Text)
	})
	for name, resolved := range map[string]bool{"resolve": true, "reopen": false} {
		handle("POST /agent/drafts/{id}/comments/{comment}/"+name, func(c Client, r *http.Request) (any, error) {
			if !c.Bot {
				return nil, problem(403, "The owner resolves comments, or the bot on its own proposals.")
			}
			q, err := read(c, r)
			if err != nil {
				return nil, err
			}
			return ok, s.Resolve(r.PathValue("id"), r.PathValue("comment"), q.Origin.ID, resolved)
		})
	}
	handle("POST /agent/drafts/{id}/hold", func(c Client, r *http.Request) (any, error) {
		q, err := read(c, r)
		if err != nil {
			return nil, err
		}
		return s.brief(s.SetAside(r.PathValue("id"), q.Origin.ID, q.Until, q.Check, q.Moved, q.Recommend))
	})
	handle("POST /agent/drafts/{id}/release", func(c Client, r *http.Request) (any, error) {
		q, err := read(c, r)
		if err != nil {
			return nil, err
		}
		return s.brief(s.Release(r.PathValue("id"), q.Origin.ID, q.Why))
	})
	handle("POST /agent/drafts/{id}/recommend", func(c Client, r *http.Request) (any, error) {
		q, err := read(c, r)
		if err != nil {
			return nil, err
		}
		return s.brief(s.Recommend(r.PathValue("id"), q.Origin.ID, q.Text))
	})
	handle("GET /agent/drafts", func(c Client, r *http.Request) (any, error) {
		out := []Brief{}
		for _, d := range s.Mine(c.Prefix) {
			b, _ := s.brief(d, nil)
			out = append(out, *b.(*Brief))
		}
		// Of other machines only how many wait, so a list is not taken for the whole page.
		waiting, _ := s.Lists()
		others := 0
		for _, d := range waiting {
			if !strings.HasPrefix(d.Origins[0].ID, c.Prefix) {
				others++
			}
		}
		return map[string]any{"drafts": out, "page": s.here().Origin, "waiting_on_other_machines": others}, nil
	})
	// Everything on the page, to read, for a machine of the owner's own sessions.
	reader := func(c Client, id string) (any, error) {
		if c.Bot || c.Only != "" {
			return nil, problem(403, "This credential reads only its own.")
		}
		all := s.Everything(id)
		if id != "" {
			if len(all) == 0 {
				return nil, problem(404, "The page has no item %s. Settled ones are kept for a month, answers for a year.", id)
			}
			return all[0], nil
		}
		return map[string]any{"items": all, "page": s.here().Origin}, nil
	}
	handle("GET /agent/items", func(c Client, r *http.Request) (any, error) { return reader(c, "") })
	handle("GET /agent/items/{id}", func(c Client, r *http.Request) (any, error) { return reader(c, r.PathValue("id")) })
	// The courier of a machine: what to read and send for the owner in other apps.
	handle("GET /agent/errands", func(c Client, r *http.Request) (any, error) {
		seconds, _ := strconv.Atoi(r.URL.Query().Get("wait"))
		deadline := time.After(time.Duration(min(max(seconds, 0), 30)) * time.Second)
		for {
			e, moved := s.Errands(c.Prefix)
			if len(e.Send) > 0 {
				return e, nil
			}
			select {
			case <-moved:
			case <-time.After(5 * time.Second): // one may be due
			case <-deadline:
				return e, nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
	})
	courier := func(do func(c Client, id string, q courierWord) error) func(c Client, r *http.Request) (any, error) {
		return func(c Client, r *http.Request) (any, error) {
			var q courierWord
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				return nil, problem(400, "The request is not valid JSON.")
			}
			return ok, do(c, r.PathValue("id"), q)
		}
	}
	handle("POST /agent/errands/{id}/said", courier(func(c Client, id string, q courierWord) error {
		s.mu.Lock()
		_, err := s.courierDraft(c.Prefix, id)
		s.mu.Unlock()
		if err == nil {
			s.hear(id, q.Said, q.Unread)
		}
		return err
	}))
	handle("POST /agent/errands/{id}/claim", courier(func(c Client, id string, q courierWord) error { return s.Claim(c.Prefix, id, q.Rev, q.Said) }))
	handle("POST /agent/errands/{id}/done", courier(func(c Client, id string, q courierWord) error {
		return s.Delivered(c.Prefix, id, q.Rev, q.State, q.MessageID, q.Note)
	}))
	// The bot's program: the requests the page wants before it sends an answer to them.
	handle("GET /agent/claims", func(c Client, r *http.Request) (any, error) {
		seconds, _ := strconv.Atoi(r.URL.Query().Get("wait"))
		deadline := time.After(time.Duration(min(max(seconds, 0), 30)) * time.Second)
		for {
			claims, moved := s.Claims(c.Prefix)
			if len(claims) > 0 {
				return map[string]any{"claims": claims}, nil
			}
			select {
			case <-moved:
			case <-deadline:
				return map[string]any{"claims": claims}, nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
	})
	handle("POST /agent/claims/{id}", func(c Client, r *http.Request) (any, error) {
		var q struct {
			Rev  int    `json:"rev"`
			Yes  bool   `json:"yes"`
			Note string `json:"note"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return nil, problem(400, "The request is not valid JSON.")
		}
		return ok, s.Claimed(c.Prefix, r.PathValue("id"), q.Rev, q.Yes, q.Note)
	})
	handle("GET /agent/images/{sha}", func(c Client, r *http.Request) (any, error) {
		raw, _, err := s.image(r.PathValue("sha"))
		if err != nil {
			return nil, problem(404, "That picture is not here.")
		}
		return map[string][]byte{"data": raw}, nil
	})
	handle("GET /agent/files/{sha}", func(c Client, r *http.Request) (any, error) {
		raw, err := s.attachment(r.PathValue("sha"))
		if err != nil {
			return nil, problem(404, "That file is not here any more.")
		}
		return map[string][]byte{"data": raw}, nil
	})
	handle("GET /agent/events", func(c Client, r *http.Request) (any, error) {
		seconds, _ := strconv.Atoi(r.URL.Query().Get("wait"))
		deadline := time.After(time.Duration(min(max(seconds, 0), 50)) * time.Second)
		for {
			events, more := s.Events(c.Prefix)
			if len(events) > 0 {
				return map[string]any{"events": events}, nil
			}
			select {
			case <-more:
			case <-deadline:
				return map[string]any{"events": events}, nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
	})
	handle("POST /agent/events/{seq}/taken", func(c Client, r *http.Request) (any, error) {
		seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
		if err != nil {
			return nil, problem(400, "Not an event number.")
		}
		return map[string]any{"ok": true}, s.Taken(c.Prefix, seq)
	})
	return mux
}

type courierWord struct {
	Rev       int    `json:"rev"`
	Said      []Said `json:"said,omitempty"`
	Unread    bool   `json:"unread,omitempty"`
	State     string `json:"state,omitempty"`
	MessageID string `json:"message_id,omitempty"`
	Note      string `json:"note,omitempty"`
}

// on checks that a session is one of c's machine, and tidies what it says of itself.
func (o *Origin) on(c Client) error {
	if !strings.HasPrefix(o.ID, c.Prefix) || len(o.ID) == len(c.Prefix) {
		return problem(403, "A draft must come from a session on this machine.")
	}
	o.Machine, o.Title = c.Name, shorten(o.Title, 200)
	if !strings.HasPrefix(o.URL, "https://") {
		o.URL = ""
	}
	return nil
}

// Brief is a draft as its author sees it.
type Brief struct {
	ID        string     `json:"id"`
	State     string     `json:"state"`
	Origin    string     `json:"origin"`
	Title     string     `json:"title,omitempty"`
	To        Place      `json:"to"`
	Reply     *Quote     `json:"reply,omitempty"`
	Why       string     `json:"why"`
	Text      string     `json:"text"`
	Images    []Image    `json:"images,omitempty"`
	Files     []Attached `json:"files,omitempty"` // what the owner attached
	Comments  []Comment  `json:"comments,omitempty"`
	Warnings  []string   `json:"warnings,omitempty"`
	Note      string     `json:"note,omitempty"`
	Until     string     `json:"until,omitempty"`
	Check     time.Time  `json:"check,omitzero"`
	Stuck     *Stuck     `json:"stuck,omitempty"`
	SendAt    time.Time  `json:"send_at,omitzero"` // approved once the state is scheduled, a proposal before
	Stopped   string     `json:"stopped,omitempty"`
	Feedback  []string   `json:"feedback,omitempty"`
	MessageID string     `json:"message_id,omitempty"`
	Expires   time.Time  `json:"expires"`
	Page      string     `json:"page"`
	Question  *Question  `json:"question,omitempty"`
	Answer    *Answer    `json:"answer,omitempty"`
	Outside   *Outside   `json:"outside,omitempty"`
	ReplyTo   string     `json:"parent_id,omitempty"`
	Rev       int        `json:"rev"`
	Ref       string     `json:"ref,omitempty"`
	Claiming  bool       `json:"claiming,omitempty"`
	Tags      []string   `json:"tags,omitempty"`      // who it mentions
	Unsettled []string   `json:"unsettled,omitempty"` // names that tag nobody: it cannot be sent until they are settled

	AlsoToGroup bool `json:"also_to_group,omitempty"`
}

// Waits says that the draft is not decided and sent yet. A merged one waits as
// part of another.
func (b Brief) Waits() bool {
	return slices.Contains([]string{Waiting, Changes, Held, Scheduled, Merged}, b.State)
}

func (s *Store) brief(d *Draft, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	var feedback []string
	for _, f := range d.Feedback {
		feedback = append(feedback, f.Text)
	}
	var tags, unsettled []string
	s.mu.Lock()
	for _, t := range s.tags(d) {
		tags = append(tags, t.Name)
	}
	if d.open() {
		for _, l := range s.loose(d) {
			if l.ID != "" {
				unsettled = append(unsettled, l.ID+" is tagged, but Lark does not say who that is")
			} else {
				unsettled = append(unsettled, "@"+l.Name+" is plain text; to tag somebody write @{their full name} or @{ou_…}")
			}
		}
	}
	comments := s.comments(d)
	s.mu.Unlock()
	return &Brief{Comments: comments, Tags: tags, Unsettled: unsettled, Question: d.Question, Answer: d.Answer, Feedback: feedback, ID: d.ID, State: d.State, Origin: d.Origins[0].ID, Title: d.Origins[0].Title, To: d.To, Reply: d.Reply, Why: d.Why,
		Text: d.Readable(), Images: d.Images, Files: d.files(), Warnings: d.Warnings, Note: d.Note, Until: d.Until, Check: d.Check, Stuck: d.Stuck, SendAt: d.SendAt, Stopped: d.Stopped, MessageID: d.MessageID, Expires: d.Expires,
		Outside: d.Payload.Outside, ReplyTo: d.Payload.ParentID, AlsoToGroup: d.Payload.AlsoToGroup, Rev: d.Rev, Ref: d.Ref, Claiming: d.Claiming, Page: s.here().Origin + "/#" + d.ID}, nil
}

func (s *Store) client(r *http.Request) (Client, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	sum := sha256.Sum256([]byte(token))
	got := hex.EncodeToString(sum[:])
	for _, c := range s.cfg.Clients {
		if ok && subtle.ConstantTimeCompare([]byte(got), []byte(strings.ToLower(c.TokenSHA256))) == 1 {
			return c, true
		}
	}
	return Client{}, false
}

func answer(w http.ResponseWriter, v any, err error) {
	status := http.StatusOK
	if err != nil {
		var p *Problem
		if !errors.As(err, &p) {
			if !errors.Is(err, context.Canceled) { // the caller hung up on a wait
				log.Printf("error: %v", err)
			}
			p = &Problem{500, "The service had a problem. Try again."}
		}
		status, v = p.Status, map[string]string{"error": p.Text}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
