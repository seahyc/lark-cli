// Package drafts keeps messages that wait for their owner's approval, shows
// them on a web page, and sends exactly what was approved.
//
// Two doors lead to it. Programs that write drafts use the agent door
// (agent.go): they add, replace and withdraw, and learn the outcome. The owner
// uses the page (web.go): signing in and every approval need a passkey, and an
// approval is for one exact message. The agent door has no way to approve.
package drafts

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	Lifetime   = 3 * 24 * time.Hour
	holdFor    = 30 * 24 * time.Hour
	keepFor    = 30 * 24 * time.Hour // decided drafts, as a record
	maxText    = 8000
	maxWhy     = 600
	maxWaiting = 100
)

// States. Only waiting drafts can be approved. Sending is written before anything
// is sent, so an interrupted send ends as unsure and is never sent again.
const (
	Waiting   = "waiting"
	Changes   = "changes wanted" // the owner asked for another version; only a new one can be sent
	Held      = "on hold"        // the owner put it aside; it can be sent once he takes it back
	Merged    = "merged"         // part of another draft, which waits in its place
	Scheduled = "scheduled"      // approved for a time; see later.go
	Sending   = "sending"
	Sent      = "sent"
	Failed    = "failed" // Lark refused it: it did not go out
	Unsure    = "unsure" // it may have gone out
	Rejected  = "rejected"
	Withdrawn = "withdrawn"
	Expired   = "expired"
)

// Origin is the session that asked for a message.
type Origin struct {
	ID      string `json:"id"`
	Title   string `json:"title,omitempty"`
	URL     string `json:"url,omitempty"`
	Machine string `json:"machine,omitempty"`
}

// Place is a chat as Lark describes it, never as the drafter does.
type Place struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Members  int      `json:"members"`
	People   []string `json:"people"`
	External bool     `json:"external,omitempty"`
	Direct   bool     `json:"direct,omitempty"`
	Avatar   string   `json:"avatar,omitempty"` // SHA-256 of a kept picture
	New      bool     `json:"new,omitempty"`    // made when the draft is approved; ID is the person's until then
}

// Group is a private group of the owner, one person and the bot.
type Group struct {
	Name   string   `json:"name"`
	People []string `json:"people"` // open_ids
}

// Quote is the message a draft replies to.
type Quote struct {
	From string `json:"from"`
	Text string `json:"text"`
}

// Payload is what goes to Lark. Its hash is what an approval is for.
type Payload struct {
	AppID    string   `json:"app_id"`
	ChatID   string   `json:"chat_id"`
	ParentID string   `json:"parent_id"`
	MsgType  string   `json:"msg_type"`
	Content  string   `json:"content"`             // pictures by the SHA-256 of their bytes
	Group    *Group   `json:"new_group,omitempty"` // to make first, when ChatID is empty
	Members  []string `json:"members,omitempty"`   // open_ids of everybody in the private group, when it exists already
	Outside  *Outside `json:"outside,omitempty"`   // another app; then MsgType is text

	AlsoToGroup bool `json:"also_to_group,omitempty"` // forward the thread reply to ChatID as well
}

func (p Payload) Hash() string {
	b, _ := json.Marshal(p)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Proof is the owner's signature on one approval, kept with the draft. The
// challenge he signed is the SHA-256 of Statement.
type Proof struct {
	Statement string    `json:"statement"`
	Assertion Assertion `json:"assertion"`
	At        time.Time `json:"at"`
}

// Feedback is what the owner wrote about a draft for its session. Taken is
// when the session's machine handed it over.
type Feedback struct {
	Text  string     `json:"text"`          // as the session gets it
	Own   string     `json:"own,omitempty"` // as the owner reads it again, when that is shorter
	Notes []Note     `json:"notes,omitempty"`
	Files []Attached `json:"files,omitempty"`
	At    time.Time  `json:"at"`
	Seq   int64      `json:"seq"`
	Taken time.Time  `json:"taken,omitzero"`
}

type Draft struct {
	ID        string            `json:"id"`
	Rev       int               `json:"rev"`
	State     string            `json:"state"`
	Origins   []Origin          `json:"origins"`
	Why       string            `json:"why"`
	Text      string            `json:"text"` // mentions as @{ou_…}
	Card      bool              `json:"card,omitempty"`
	Payload   Payload           `json:"payload"`
	Names     map[string]string `json:"names,omitempty"`  // open_id to name, for the mentions
	Person    string            `json:"person,omitempty"` // open_id, when it goes to the private group with one person (old drafts)
	People    []string          `json:"people,omitempty"` // open_ids, when it goes to a private group with several people
	Away      []string          `json:"away,omitempty"`   // open_ids of the tagged who were not in the chat when it was written
	Plain     []string          `json:"plain,omitempty"`  // names written with an @ that the owner wants as plain text
	Images    []Image           `json:"images,omitempty"` // in the order of the {{image}} marks in Text
	To        Place             `json:"to"`
	Reply     *Quote            `json:"reply,omitempty"`
	Warnings  []string          `json:"warnings,omitempty"`
	Linked    []Said            `json:"linked,omitempty"` // messages its links point to, as they were when it was written
	Edited    bool              `json:"edited,omitempty"` // by the owner
	Sources   []string          `json:"sources,omitempty"`
	Feedback  []Feedback        `json:"feedback,omitempty"`
	Before    string            `json:"before,omitempty"` // the text the last feedback was about
	Comments  []Comment         `json:"comments,omitempty"`
	Versions  []Version         `json:"versions,omitempty"`
	Changed   string            `json:"changed,omitempty"` // what its session says is new since then
	Due       time.Time         `json:"due,omitzero"`      // when it stops being useful, as its session says
	Until     string            `json:"until,omitempty"`   // what must happen before it goes out; why it is or was on hold
	Check     time.Time         `json:"check,omitzero"`    // when to look at what its thread has to do; see checks.go
	Told      bool              `json:"told,omitempty"`    // the thread was told that the time came
	Missed    int               `json:"missed,omitempty"`
	Moved     int               `json:"moved,omitempty"`
	Progress  string            `json:"progress,omitempty"`  // what moved, at the last new time
	Recommend string            `json:"recommend,omitempty"` // what its thread would do
	Stuck     *Stuck            `json:"stuck,omitempty"`     // it came back to the owner to decide
	SendAt    time.Time         `json:"send_at,omitzero"`    // when it goes out: approved once it is scheduled, a proposal before
	Stopped   string            `json:"stopped,omitempty"`   // why it did not go out at the approved time
	Created   time.Time         `json:"created"`
	Updated   time.Time         `json:"updated"` // when its session last wrote it
	Expires   time.Time         `json:"expires"`

	Own       string    `json:"own,omitempty"`     // origin that may handle the replies, once approved
	Replies   *string   `json:"replies,omitempty"` // who the owner chose for them so far: an origin, or "" for the bot
	Proof     *Proof    `json:"proof,omitempty"`
	Newest    time.Time `json:"newest,omitzero"`    // of its conversation, when he approved it for later
	Claimed   time.Time `json:"claimed,omitzero"`   // when a courier began to send it
	Bot       bool      `json:"bot,omitempty"`      // the bot's own proposal; see claims.go
	Ref       string    `json:"ref,omitempty"`      // the bot's name for this version of it
	Claiming  bool      `json:"claiming,omitempty"` // approved, and nothing sent yet: its request is being asked for
	Decided   time.Time `json:"decided,omitzero"`
	Note      string    `json:"note,omitempty"`
	MessageID string    `json:"message_id,omitempty"`
	RootID    string    `json:"root_id,omitempty"`

	Question *Question `json:"question,omitempty"` // then there is no message; To.Name is its title
	Answer   *Answer   `json:"answer,omitempty"`

	Checked *Checked `json:"checked,omitempty"` // see recipients.go
}

// Event tells one origin what became of its draft.
type Event struct {
	Seq        int64  `json:"seq"`
	DraftID    string `json:"draft_id"`
	Origin     string `json:"origin"`
	State      string `json:"state"` // the draft's; "changes wanted" carries feedback in Note
	To         Place  `json:"to"`
	MessageID  string `json:"message_id,omitempty"`
	RootID     string `json:"root_id,omitempty"`
	Own        bool   `json:"own"`
	OwnDefault bool   `json:"own_default,omitempty"` // it was on from the start and approved so, not chosen by hand
	Note       string `json:"note,omitempty"`
	Why        string `json:"why,omitempty"`
	Text       string `json:"text"`             // the final text, mentions by name
	Changed    bool   `json:"changed"`          // the owner edited or merged it
	Merged     int    `json:"merged,omitempty"` // how many drafts went into it

	Answer   *Answer `json:"answer,omitempty"`   // to a question
	Comments []Told  `json:"comments,omitempty"` // what was shared, to answer each under its id

	Posted time.Time `json:"posted,omitzero"` // to the queue its machine reads; see wakes.go
}

type file struct {
	Sessions map[string]time.Time      `json:"sessions,omitempty"` // hash of a page cookie to when it ends
	Drafts   map[string]*Draft         `json:"drafts"`
	Events   []Event                   `json:"events"`
	Seq      int64                     `json:"seq"`
	Notice   *notice                   `json:"notice,omitempty"`
	Vault    map[string][]VaultRequest `json:"vault,omitempty"`  // by client prefix
	Groups   map[string]string         `json:"groups,omitempty"` // person to the private group made for them
	Moved    *Moved                    `json:"moved,omitempty"`  // see move.go
	Keys     []KeyChange               `json:"keys,omitempty"`   // see keys.go
	Push     *pushing                  `json:"push,omitempty"`   // see phone.go
}

// Problem is an error whose text is meant for whoever asked.
type Problem struct {
	Status int
	Text   string
}

func (p *Problem) Error() string { return p.Text }

func problem(status int, format string, args ...any) error {
	return &Problem{status, fmt.Sprintf(format, args...)}
}

var (
	errGone     = problem(404, "That draft is not waiting any more.")
	errChanged  = problem(409, "The message changed since you opened it. Read it again, then approve.")
	errQuestion = problem(400, "That is a question, not a message.")
	errOrigin   = problem(403, "Another thread wrote that draft.")
)

// ErrUnsure marks a send whose outcome is unknown.
var ErrUnsure = errors.New("no clear answer from Lark")

type SentMessage struct{ MessageID, RootID string }

// Messenger is what drafts need from Lark, always as the bot.
type Messenger interface {
	AppID() string
	// Place describes a chat the bot is in; names maps its members' open_ids.
	Place(chatID string) (place Place, names map[string]string, err error)
	// Quote reads a message; senderID may be an app's.
	Quote(messageID string) (chatID, senderID, text string, err error)
	// Talk is the end of the conversation a message would join, oldest first: the
	// thread of parentID, or the chat when that is empty.
	Talk(chatID, parentID string) ([]Said, error)
	Picture(messageID, key string) ([]byte, error)
	// Person is a colleague's full name.
	Person(openID string) (string, error)
	// Detail is a word that tells a person from another one with the same name, or "".
	Detail(openID string) string
	// Groups finds the bot's chats with exactly this name.
	Groups(name string) ([]string, error)
	// CreateGroup makes a private group. The key makes a repeat harmless.
	CreateGroup(g Group, key string) (chatID string, err error)
	// Avatar is the picture of a person, or of a chat when openID is empty.
	Avatar(chatID, openID string) ([]byte, error)
	// Upload hands Lark a picture. Nobody sees it until a message shows it.
	Upload(path string) (imageKey string, err error)
	UploadVideo(path string) (fileKey string, err error)
	// Build turns text with @{ou_…} mentions into Lark content. Each {{image}}
	// becomes the next of images.
	Build(text string, images []string) (msgType, content string, err error)
	// Send posts the payload. The key makes a repeat within the hour harmless.
	Send(p Payload, key string) (SentMessage, error)
	// Forward posts a copy of a message to a chat. A repeat within the hour is harmless.
	Forward(messageID, chatID string) error
	Recall(messageID string) error
	// Change replaces the content of a card the bot posted.
	Change(messageID, content string) error
}

type Store struct {
	path   string
	at     atomic.Pointer[Owner] // the page's address and passkeys now; see move.go
	from   atomic.Pointer[Owner] // the same before the passkeys added and removed
	cfg    *Config
	lark   Messenger
	pusher *http.Client // to the push services
	now    func() time.Time
	mu     sync.Mutex
	data   file
	fresh  chan struct{} // closed and replaced when an event arrives

	version  int64         // of what the page shows, since the start
	moved    chan struct{} // closed and replaced when version changes
	talks    map[string]*talk
	wheres   map[string]*around   // the chat of each draft
	heard    map[string]*talk     // what couriers read, by draft
	couriers map[string]time.Time // when each machine's was last there, by client prefix
}

func Open(path string, cfg *Config, lark Messenger) (*Store, error) {
	s := &Store{path: path, cfg: cfg, lark: lark, pusher: newPusher(), now: time.Now, fresh: make(chan struct{}), moved: make(chan struct{}), talks: map[string]*talk{}, wheres: map[string]*around{}, heard: map[string]*talk{}, couriers: map[string]time.Time{}}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		// Never start over from nothing: the file says what has already gone out.
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("%s cannot be read: %w", path, err)
		}
	}
	if s.data.Drafts == nil {
		s.data.Drafts = map[string]*Draft{}
	}
	s.settleAddress()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.data.Drafts {
		if d.State == Sending && d.Claiming {
			if err := s.unclaim(d, "The service restarted."); err != nil {
				return nil, err
			}
		} else if d.State == Sending && d.Payload.AlsoToGroup && d.MessageID != "" {
			s.finish(d, Sent, "It is in the thread. The service stopped while copying it to the whole group, so check the group. "+d.copyAgain())
		} else if d.State == Sending && d.Payload.Outside == nil {
			s.finish(d, Unsure, "The service stopped while sending it.")
		}
	}
	return s, s.save()
}

func (s *Store) save() error {
	raw, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".drafts-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), s.path); err != nil {
		return err
	}
	s.touch()
	return nil
}

// touch tells open pages that there is something new.
func (s *Store) touch() {
	s.version++
	close(s.moved)
	s.moved = make(chan struct{})
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "d-" + hex.EncodeToString(b)
}

// ---- writing a draft ----

type Request struct {
	Origin    Origin     `json:"origin"`
	To        string     `json:"to"`
	ParentID  string     `json:"parent_id,omitempty"`
	Text      string     `json:"text"`
	Card      bool       `json:"card,omitempty"`
	Why       string     `json:"why"`
	Images    []Image    `json:"images,omitempty"`
	Changed   string     `json:"changed,omitempty"`
	Due       time.Time  `json:"due,omitzero"`
	Until     string     `json:"until,omitempty"` // only to put it on hold
	Check     time.Time  `json:"check,omitzero"`  // when to look again at what is on hold
	Moved     string     `json:"moved,omitempty"` // what moved, when the check time moves
	Recommend string     `json:"recommend,omitempty"`
	Outside   *Described `json:"outside,omitempty"` // a place in another app, instead of To
	SendAt    time.Time  `json:"send_at,omitzero"`  // proposed; the owner approves it with the text
	Linked    []Said     `json:"linked,omitempty"`  // what the Lark links in Text and Why point to
	Ref       string     `json:"ref,omitempty"`     // of the bot's own proposal; see claims.go
	bot       bool

	AlsoToGroup bool `json:"also_to_group,omitempty"`
}

// What looks like a credential is refused: a draft is stored and shown.
var secret = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY|\bAKIA[0-9A-Z]{16}\b|\bLTAI[0-9A-Za-z]{12,}|\bgl(?:pat|dt|rt)-[\w-]{16,}|\bgh[pousr]_\w{30,}|\bgithub_pat_\w{30,}|\bxox[abprs]-[\w-]{10,}|\bsk-[\w-]{24,}|\beyJ[\w-]{10,}\.eyJ[\w-]{10,}\.`)

func checkText(text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return problem(400, "The message is empty.")
	case utf8.RuneCountInString(text) > maxText:
		return problem(400, "The message is longer than %d characters.", maxText)
	case secret.MatchString(text):
		return problem(400, "The message seems to contain a password, key or token. Share it through the vault instead.")
	}
	return nil
}

var (
	personID  = regexp.MustCompile(`^ou_[0-9a-zA-Z]{2,64}$`)
	chatID    = regexp.MustCompile(`^oc_[0-9a-zA-Z]{16,64}$`)
	messageID = regexp.MustCompile(`^om_[0-9A-Za-z_-]{8,80}$`)
	mention   = regexp.MustCompile(`@\{([^}]*)\}`)
)

// Add checks a request against Lark and keeps it for the owner.
func (s *Store) Add(r Request) (*Draft, error) {
	r.Why = strings.TrimSpace(r.Why)
	if r.Why == "" || utf8.RuneCountInString(r.Why) > maxWhy {
		return nil, problem(400, "Say why it is sent, in one or two sentences (at most %d characters).", maxWhy)
	}
	if secret.MatchString(r.Why) {
		return nil, problem(400, "The reason seems to contain a password, key or token.")
	}
	if r.To == "me" {
		r.To = s.cfg.OwnerChat
	}
	person := ""
	var people []string
	if r.Outside != nil {
		r.Card, r.To = false, r.Outside.Chat
	} else if personID.MatchString(r.To) {
		person, r.To = r.To, ""
	} else if strings.Contains(r.To, ",") {
		for _, id := range strings.Split(r.To, ",") {
			id = strings.TrimSpace(id)
			if !personID.MatchString(id) {
				return nil, problem(400, "Each person must be an open id (ou_…): %q", id)
			}
			if !slices.Contains(people, id) {
				people = append(people, id)
			}
		}
		if len(people) < 2 {
			return nil, problem(400, "Give at least two different people's open ids (ou_…), separated by commas.")
		}
		r.To = ""
	} else if !chatID.MatchString(r.To) {
		return nil, problem(400, "Give a chat id (oc_…), a person's open id (ou_…) for the private group with them, or several open ids separated by commas for a group with them.")
	}
	if r.AlsoToGroup && (r.ParentID == "" || r.Outside != nil) {
		return nil, problem(400, "Only a reply in a Lark thread can also go to the group. Name the message it answers.")
	}
	if err := s.checkAt(r.SendAt); err != nil {
		return nil, err
	}
	images, err := s.checkImages(r.Images, r.Outside != nil && r.Outside.Subject != "")
	if err != nil {
		return nil, err
	}
	d := &Draft{ID: newID(), Rev: 1, State: Waiting, Origins: []Origin{r.Origin}, Why: r.Why, Card: r.Card, Person: person, People: people, Images: images, Linked: r.Linked, Bot: r.bot, Due: r.Due, SendAt: r.SendAt, Created: s.now(), Updated: s.now(), Expires: s.now().Add(Lifetime)}
	if d.Bot {
		d.Ref, d.SendAt = shorten(r.Ref, 64), time.Time{}
	}
	d.Payload = Payload{AppID: s.lark.AppID(), ChatID: r.To, ParentID: r.ParentID, AlsoToGroup: r.AlsoToGroup}
	var err2 error
	if r.Outside != nil {
		err2 = s.composeOutside(d, r.Text, r.Outside)
	} else {
		err2 = s.compose(d, withMarks(r.Text, len(images)))
	}
	if err2 != nil {
		return nil, err2
	}
	if r.Outside != nil {
		s.hear(d.ID, r.Outside.Said, r.Outside.Unread)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.in(Waiting, Changes, Held, Scheduled)) >= maxWaiting {
		return nil, problem(429, "%d messages already wait for approval.", maxWaiting)
	}
	s.data.Drafts[d.ID] = d
	return clone(d), s.save()
}

// compose sets everything shown and sent for text, from what Lark says now.
// It works on a draft nobody else can see yet.
func (s *Store) compose(d *Draft, text string) error {
	if d.Payload.Outside != nil {
		return s.composeOutside(d, text, nil)
	}
	text, carried := asMentions(text)
	if err := checkText(text); err != nil {
		return err
	}
	if n := strings.Count(text, imageMark); n != len(d.Images) {
		return problem(400, "The message has %d pictures and %d %s marks. Keep one mark for each picture.", len(d.Images), n, imageMark)
	}
	place, names, err := s.destination(d)
	if err != nil {
		return err
	}
	if place.Direct {
		if place.ID != s.cfg.OwnerChat {
			return problem(400, "The bot does not write to people one to one. Use the private group of three with them.")
		}
		if d.Payload.AlsoToGroup {
			return problem(400, "That chat is not a group, so there is no group to copy the reply to.")
		}
	}
	place.Avatar = s.avatar(d, place, names)
	d.To, d.Warnings, d.Names, d.Away, d.Reply = place, nil, map[string]string{}, nil, nil
	if place.External {
		d.Warnings = append(d.Warnings, "People outside the company are in this chat.")
	}
	if p := d.Payload.ParentID; p != "" {
		if !messageID.MatchString(p) {
			return problem(400, "The message to reply to must be a message id (om_…).")
		}
		chat, sender, said, err := s.lark.Quote(p)
		if err != nil {
			return problem(400, "The message to reply to cannot be read: %v", err)
		}
		if chat != d.Payload.ChatID {
			return problem(400, "The message to reply to is in another chat.")
		}
		from := names[sender]
		if sender == s.lark.AppID() {
			from = s.cfg.SenderName
		} else if from == "" {
			if from, _ = s.lark.Person(sender); from == "" {
				from = "someone"
			}
		}
		d.Reply = &Quote{From: from, Text: shorten(atNames(said), 280)}
	}
	// The owner writes mentions by name; Lark needs ids.
	var bad error
	text = mention.ReplaceAllStringFunc(text, func(m string) string {
		who := strings.TrimSpace(m[2 : len(m)-1])
		if who == "all" {
			d.Names[who] = "everyone"
			return "@{all}"
		}
		if strings.HasPrefix(who, "ou_") {
			name := names[who]
			if name == "" {
				if !slices.Contains(d.Away, who) {
					d.Away = append(d.Away, who)
				}
				if name, _ = s.lark.Person(who); name == "" {
					name = cmp.Or(carried[who], who)
				}
			}
			d.Names[who] = name
			return m
		}
		var found []string
		for id, name := range names {
			if strings.EqualFold(name, who) {
				found = append(found, id)
			}
		}
		if len(found) != 1 {
			bad = problem(400, "%q does not match exactly one person in this chat.", who)
			return m
		}
		d.Names[found[0]] = names[found[0]]
		return "@{" + found[0] + "}"
	})
	if bad != nil {
		return bad
	}
	d.Text = text
	if d.Card {
		if len(d.Images) > 0 {
			return problem(400, "A card cannot carry pictures.")
		}
		d.Payload.MsgType = "interactive"
		d.Payload.Content, err = cardContent(text)
		return err
	}
	if d.Payload.MsgType, d.Payload.Content, err = s.lark.Build(text, imageRefs(d.Images)); err != nil {
		return problem(400, "%v", err)
	}
	if d.Payload.Content, err = asVideos(d.Payload.Content, d.Images); err != nil {
		return err
	}
	return nil
}

func shorten(text string, n int) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}

// recipients are the other people in a private group the draft will create.
// Person keeps old one-person drafts readable; new drafts use People.
func (d *Draft) recipients() []string {
	if len(d.People) > 0 {
		return d.People
	}
	if d.Person != "" {
		return []string{d.Person}
	}
	return nil
}

func groupCacheKey(people []string) string {
	return strings.Join(people, ",")
}

// Readable is text with the mentions by name, as the owner edits it. A name
// two mentioned people share stays an id.
func (d *Draft) Readable() string {
	return mention.ReplaceAllStringFunc(byName(atNames(d.Text)), func(m string) string {
		id := m[2 : len(m)-1]
		name, same := d.Names[id], 0
		for _, other := range d.Names {
			if strings.EqualFold(other, name) {
				same++
			}
		}
		if id == "all" || name == "" || same != 1 {
			return m
		}
		return "@{" + name + "}"
	})
}

// change replaces a waiting draft with an edited copy. Lark is asked outside
// the lock, so the revision is checked again before the copy is kept.
func (s *Store) change(id string, rev int, allowed func(*Draft) error, edit func(*Draft) error) (*Draft, error) {
	s.mu.Lock()
	d, ok := s.data.Drafts[id]
	if !ok || !d.open() {
		s.mu.Unlock()
		return nil, errGone
	}
	if rev == 0 {
		rev = d.Rev
	}
	if err := allowed(d); err != nil || d.Rev != rev {
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return nil, errChanged
	}
	next := clone(d)
	s.mu.Unlock()
	if next.State == Scheduled {
		next.unapprove()
	}
	if err := edit(next); err != nil {
		return nil, err
	}
	next.Rev++
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.data.Drafts[id]; now == nil || !now.open() || now.Rev != rev {
		return nil, errChanged
	}
	s.data.Drafts[id] = next
	return clone(next), s.save()
}

func clone(d *Draft) *Draft {
	c := *d
	c.Origins, c.Warnings, c.Sources = slices.Clone(d.Origins), slices.Clone(d.Warnings), slices.Clone(d.Sources)
	c.Feedback = slices.Clone(d.Feedback)
	return &c
}

// life is how long it waits for the owner. A question does not go stale as a message does.
func (d *Draft) life() time.Duration {
	if d.Question != nil {
		return holdFor
	}
	return Lifetime
}

func (d *Draft) pending() bool { return d.State == Waiting || d.State == Changes || d.State == Held }

// open says that it was not sent and nobody ended it: it is pending, or approved for later.
func (d *Draft) open() bool { return d.pending() || d.State == Scheduled }

func waitingOnly(d *Draft) error {
	if d.State != Waiting {
		return errGone
	}
	return nil
}

func by(origin string) func(*Draft) error {
	return func(d *Draft) error {
		if len(d.Origins) != 1 || d.Origins[0].ID != origin {
			return errOrigin
		}
		return nil
	}
}

// Replace is the asking session's own correction.
// Without new images it keeps the ones it has.
func (s *Store) Replace(id string, r Request) (*Draft, error) {
	origin, text, why, images := r.Origin.ID, r.Text, strings.TrimSpace(r.Why), r.Images
	changed := shorten(r.Changed, 200)
	if secret.MatchString(changed) {
		return nil, problem(400, "The note on what changed seems to contain a password, key or token.")
	}
	images, err := s.checkImages(images, r.Outside != nil && r.Outside.Subject != "")
	if err != nil {
		return nil, err
	}
	if why != "" && (utf8.RuneCountInString(why) > maxWhy || secret.MatchString(why)) {
		return nil, problem(400, "Say why it is sent in at most %d characters, without secrets.", maxWhy)
	}
	if err := s.dissolve(id, origin); err != nil {
		return nil, err
	}
	if err := s.checkAt(r.SendAt); err != nil {
		return nil, err
	}
	return s.change(id, 0, func(d *Draft) error {
		if err := by(origin)(d); err != nil {
			return err
		}
		if d.State == Scheduled && !r.SendAt.IsZero() {
			return problem(409, "The owner has approved the time, so it is not yours to change. Leave out --send-at. The new version needs a new approval.")
		}
		return nil
	}, func(d *Draft) error {
		if d.Question != nil {
			return problem(400, "That is a question. Ask it again with --replaces.")
		}
		edited := d.Edited
		was, asked := Version{Rev: d.Rev, Text: d.Readable(), At: d.Updated}, d.State == Changes
		defer func() {
			if d.Readable() != was.Text {
				d.Versions = append(d.Versions, was)
				d.Versions = d.Versions[max(0, len(d.Versions)-maxVersions):]
			}
			if d.Bot && asked {
				d.answered(s.cfg.SenderName, changed, s.now())
			}
		}()
		if len(images) > 0 {
			d.Images = images
		} else if named, kept := fromNames(text, d.Images); len(kept) > 0 {
			text, d.Images = named, kept
		}
		if why != "" {
			d.Why = why
		}
		if d.Bot {
			d.Ref = shorten(r.Ref, 64)
		}
		d.Linked = append(slices.Clone(r.Linked), d.Linked...) // those not in it any more are not shown
		if d.State == Waiting {
			d.Before = "" // nothing was asked about the text this replaces
		}
		switch { // what is on hold stays there, also after feedback, until the owner takes it back
		case d.Until != "":
			if d.State != Held { // it was back for a new version, and stays on hold
				d.Check, d.Told = s.now().Add(24*time.Hour), false
			}
			d.State, d.Expires = Held, s.now().Add(holdFor)
		case d.State != Held:
			d.State, d.Expires = Waiting, s.now().Add(Lifetime)
			d.freshCheck()
		}
		if !r.Due.IsZero() {
			d.Due = r.Due
		}
		if !r.SendAt.IsZero() {
			d.SendAt = r.SendAt
		}
		d.Stopped, d.Plain = "", nil // both were about the text before
		d.Changed, d.Edited, d.Updated = changed, false, s.now()
		if (d.Payload.Outside == nil) != (r.Outside == nil) {
			return problem(400, "A new version goes to the same app.")
		}
		if r.Outside != nil {
			if d.Payload.Outside.App != r.Outside.App || d.Payload.Outside.Chat != r.Outside.Chat {
				return problem(400, "A new version goes to the same chat.")
			}
			if err := s.composeOutside(d, text, r.Outside); err != nil {
				return err
			}
			s.hear(d.ID, r.Outside.Said, r.Outside.Unread)
		} else if err := s.compose(d, withMarks(text, len(d.Images))); err != nil {
			return err
		}
		if edited {
			d.Warnings = append(d.Warnings, "The thread changed this after you edited it.")
		}
		return nil
	})
}

// Withdraw takes a draft back before it is decided.
func (s *Store) Withdraw(id, origin string) (*Draft, error) {
	if err := s.dissolve(id, origin); err != nil {
		return nil, err
	}
	return s.change(id, 0, by(origin), func(d *Draft) error {
		d.State, d.Decided = Withdrawn, s.now()
		return nil
	})
}

// dissolve undoes the merge a source is part of, when its session changes it:
// the merged text would no longer say what the session asked for.
func (s *Store) dissolve(id, origin string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || d.State != Merged {
		return nil
	}
	if err := by(origin)(d); err != nil {
		return err
	}
	for _, m := range s.data.Drafts {
		if (m.State == Waiting || m.State == Held || m.State == Scheduled) && slices.Contains(m.Sources, id) {
			s.restore(m)
			return s.save()
		}
	}
	return errGone
}

// ---- the owner's choices ----

func (s *Store) Edit(id string, rev int, text string) (*Draft, error) {
	return s.change(id, rev, waitingOnly, func(d *Draft) error {
		if d.Question != nil {
			return errQuestion
		}
		d.Edited = true
		text, d.Images = fromNames(text, d.Images)
		return s.compose(d, text)
	})
}

type Pick struct {
	ID  string `json:"id"`
	Rev int    `json:"rev"`
}

// Merge puts several drafts for one chat into a new one, which waits instead.
func (s *Store) Merge(picks []Pick) (*Draft, error) {
	s.mu.Lock()
	from, err := s.picked(picks)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	m := &Draft{ID: newID(), Rev: 1, State: Waiting, Payload: from[0].Payload, Person: from[0].Person, People: slices.Clone(from[0].People), Created: s.now(), Updated: s.now(), Expires: from[0].Expires}
	var texts, whys []string
	for _, d := range from {
		m.Payload.AlsoToGroup = m.Payload.AlsoToGroup || d.Payload.AlsoToGroup
		if d.Payload.ParentID != m.Payload.ParentID {
			m.Payload.ParentID = "" // different threads: a message of its own
		}
		if d.Expires.Before(m.Expires) {
			m.Expires = d.Expires
		}
		if d.SendAt.After(m.SendAt) {
			m.SendAt = d.SendAt
		}
		texts, whys = append(texts, d.Text), append(whys, d.Why)
		m.Images = append(m.Images, d.Images...)
		m.Sources = append(m.Sources, d.ID)
		for _, o := range d.Origins {
			if !slices.ContainsFunc(m.Origins, func(have Origin) bool { return have.ID == o.ID }) {
				m.Origins = append(m.Origins, o)
			}
		}
	}
	m.Payload.AlsoToGroup = m.Payload.AlsoToGroup && m.Payload.ParentID != ""
	m.Why = strings.Join(whys, " ")
	if !slices.ContainsFunc(from, func(d *Draft) bool { return d.replier() != "" }) {
		m.Replies = new(string) // he had said no for each of them
	}
	s.mu.Unlock()
	if err := s.compose(m, strings.Join(texts, "\n\n")); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if from, err = s.picked(picks); err != nil {
		return nil, err
	}
	for _, d := range from {
		d.State = Merged
	}
	s.data.Drafts[m.ID] = m
	s.knows(m.ID)
	return clone(m), s.save()
}

func (s *Store) picked(picks []Pick) ([]*Draft, error) {
	var from []*Draft
	for _, p := range picks {
		d := s.data.Drafts[p.ID]
		if d == nil || d.State != Waiting || slices.Contains(from, d) {
			return nil, errGone
		}
		if d.Rev != p.Rev {
			return nil, errChanged
		}
		if len(d.Sources) > 0 {
			return nil, problem(400, "One of these is already a merged message. Undo that merge first.")
		}
		if d.Bot {
			return nil, problem(400, "A reply that %s proposed answers one request, so it stays by itself.", s.cfg.SenderName)
		}
		if d.To.ID != s.data.Drafts[picks[0].ID].To.ID {
			return nil, problem(400, "Only messages for the same chat can be merged.")
		}
		if d.Question != nil {
			return nil, errQuestion
		}
		if d.Payload.Outside != nil {
			return nil, problem(400, "Only Lark messages can be combined.")
		}
		if d.Card {
			return nil, problem(400, "A card goes out on its own.")
		}
		from = append(from, d)
	}
	if len(from) < 2 {
		return nil, problem(400, "Choose at least two messages.")
	}
	return from, nil
}

// Split undoes a merge: the original drafts wait again.
func (s *Store) Split(id string, rev int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || d.State != Waiting || len(d.Sources) == 0 {
		return errGone
	}
	if d.Rev != rev {
		return errChanged
	}
	s.restore(d)
	for _, id := range d.Sources {
		s.knows(id)
	}
	return s.save()
}

func (s *Store) restore(m *Draft) {
	for _, id := range m.Sources {
		if d := s.data.Drafts[id]; d != nil && d.State == Merged {
			d.State = Waiting
		}
	}
	delete(s.data.Drafts, m.ID)
}

// replier is who handles the replies unless the owner says otherwise: the session
// that wrote the draft, or the first of several.
func (d *Draft) replier() string {
	if d.Bot {
		return ""
	}
	if d.Replies != nil && (*d.Replies == "" || slices.ContainsFunc(d.Origins, func(o Origin) bool { return o.ID == *d.Replies })) {
		return *d.Replies
	}
	return d.Origins[0].ID
}

// Choose keeps who the owner wants to handle the replies, also for later versions.
func (s *Store) Choose(id, own string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || !d.pending() || d.Question != nil || d.Bot {
		return errGone
	}
	if own != "" && !slices.ContainsFunc(d.Origins, func(o Origin) bool { return o.ID == own }) {
		return problem(400, "That thread did not write this message.")
	}
	d.Replies = &own
	return s.save()
}

// Hold puts a draft aside, or takes it back.
func (s *Store) Hold(id string, rev int, hold bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	from, to, life := Waiting, Held, holdFor
	if !hold {
		from, to, life = Held, Waiting, Lifetime
	}
	d := s.data.Drafts[id]
	if d == nil || d.State != from {
		return errGone
	}
	if d.Rev != rev {
		return errChanged
	}
	d.State, d.Expires = to, s.now().Add(max(life, d.life()))
	d.freshCheck()
	if !hold {
		s.knows(id)
	}
	if d.Until != "" && !hold {
		d.Warnings, d.Until = append(d.Warnings, "You took this off hold. It was waiting until: "+d.Until), ""
	}
	d.Rev++
	if len(d.Sources) == 0 {
		s.tell(d, Event{State: to, To: d.To, Text: d.Readable()})
	}
	return s.save()
}

func (s *Store) Reject(id string, rev int, note string) error {
	if utf8.RuneCountInString(note) > maxText {
		return problem(400, "The note is too long.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || !d.pending() {
		return errGone
	}
	if d.Rev != rev {
		return errChanged
	}
	s.finish(d, Rejected, strings.TrimSpace(note))
	return s.save()
}

// Ask sends the owner's words back to the session and holds the draft until the
// session writes a new version. It never approves anything. Feedback on a merged
// message goes to each session in it, and the merge is undone.
func (s *Store) Ask(id string, rev int, w Words) error {
	text, own := strings.TrimSpace(w.Full), strings.TrimSpace(w.Own)
	if own == text {
		own = ""
	}
	if text == "" || utf8.RuneCountInString(text) > maxText {
		return problem(400, "Write your feedback first (at most %d characters).", maxText)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil || !d.pending() {
		return errGone
	}
	if d.Rev != rev {
		return errChanged
	}
	about, merged, tell := d.Readable(), len(d.Sources), []*Draft{d}
	if merged > 0 {
		tell = nil
		for _, source := range d.Sources {
			if one := s.data.Drafts[source]; one != nil {
				tell = append(tell, one)
			}
		}
		s.restore(d)
	}
	for _, t := range tell {
		if t.State != Changes {
			t.Before = t.Readable()
		}
		t.State, t.Expires = Changes, s.now().Add(t.life())
		t.freshCheck()
		if !t.Bot {
			t.Check = s.now().Add(checkChanges)
		}
		told := t.keep(w, s.now())
		t.Rev++
		s.tell(t, Event{State: Changes, To: t.To, Note: text + replyHint(t.ID, told), Text: about, Changed: d.Edited || merged > 0, Merged: merged, Comments: told})
		t.Feedback = append(t.Feedback, Feedback{Text: text, Own: own, Notes: w.Notes, Files: w.Files, At: s.now(), Seq: s.data.Seq})
	}
	return s.save()
}

// tell queues an event for the session that wrote t.
func (s *Store) tell(t *Draft, e Event) {
	if t.Bot && e.State != Changes {
		return // its program looks at the draft itself
	}
	s.data.Seq++
	e.Seq, e.DraftID, e.Origin, e.Why = s.data.Seq, t.ID, t.Origins[0].ID, t.Why
	s.data.Events = append(s.data.Events, e)
	close(s.fresh)
	s.fresh = make(chan struct{})
}

// check returns a waiting or scheduled draft exactly as the owner saw it.
func (s *Store) check(id string, rev int, hash, own string) (*Draft, error) {
	d := s.data.Drafts[id]
	if d == nil || d.State != Scheduled && (d.State != Waiting || !s.now().Before(d.Expires)) {
		return nil, errGone
	}
	if d.Question != nil {
		return nil, errQuestion
	}
	if d.Rev != rev || d.Payload.Hash() != hash {
		return nil, errChanged
	}
	if own != "" && (d.Bot || !slices.ContainsFunc(d.Origins, func(o Origin) bool { return o.ID == own })) {
		return nil, problem(400, "That thread did not write this message.")
	}
	if err := s.settled(d); err != nil {
		return nil, err
	}
	return d, nil
}

func (s *Store) Check(id string, rev int, hash, own string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.check(id, rev, hash, own)
	return err
}

// Send posts an approved draft. Only the page calls it, with a verified proof.
func (s *Store) Send(id string, rev int, hash, own string, proof Proof) (*Draft, error) {
	s.mu.Lock()
	d, err := s.check(id, rev, hash, own)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	was := *d
	d.State, d.Own, d.Proof, d.SendAt, d.Stopped, d.Claiming = Sending, own, &proof, time.Time{}, "", d.Bot
	if err := s.save(); err != nil {
		*d = was
		s.mu.Unlock()
		return nil, err
	}
	approved := clone(d)
	s.mu.Unlock()
	if d.Bot {
		if yes, err := s.claim(d); !yes || err != nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			return clone(d), err
		}
	}
	return s.post(d, approved, false)
}

// post sends a draft whose state is already sending, and keeps what came of it.
// When Lark refuses one that was approved for later, the owner is not there to see
// it, so it waits for him again.
func (s *Store) post(d, approved *Draft, later bool) (*Draft, error) {
	chat, sent, err := s.deliver(approved)

	s.mu.Lock()
	defer s.mu.Unlock()
	if d.To.New && chat != "" {
		d.To.ID, d.To.New = chat, false
		if s.data.Groups == nil {
			s.data.Groups = map[string]string{}
		}
		s.data.Groups[groupCacheKey(d.recipients())] = chat
	}
	switch {
	case err == nil:
		d.MessageID, d.RootID = sent.MessageID, sent.RootID
		s.finish(d, Sent, s.copyToGroup(d))
	case errors.Is(err, ErrUnsure):
		s.finish(d, Unsure, "Lark gave no clear answer.")
	case d.Bot: // its request is open again as well
		err = s.stop(d, "Lark refused this: "+shorten(err.Error(), 300))
		return clone(d), err
	case later:
		return clone(d), s.stop(d, fmt.Sprintf("Lark refused this at %s: %s", clock(d.SendAt, s.now()), shorten(err.Error(), 300)))
	default:
		s.finish(d, Failed, shorten(err.Error(), 300))
	}
	return clone(d), s.save()
}

// copyToGroup forwards a thread reply that was approved for the whole group too, and
// says what went wrong. The reply is saved as sent first, so that a stop in between
// never sends it again. It is called, and returns, with the lock held.
func (s *Store) copyToGroup(d *Draft) string {
	if !d.Payload.AlsoToGroup {
		return ""
	}
	err := s.save()
	if err == nil {
		message, chat := d.MessageID, d.Payload.ChatID
		s.mu.Unlock()
		err = s.lark.Forward(message, chat)
		s.mu.Lock()
	}
	if err == nil {
		return ""
	}
	return "It is in the thread, but the copy to the whole group failed: " + shorten(err.Error(), 200) + ". Check the group. " + d.copyAgain()
}

func (d *Draft) copyAgain() string {
	return fmt.Sprintf("Do not send the reply again. If the copy is missing: lark msg forward --message-id %s --to %s --as bot", d.MessageID, d.Payload.ChatID)
}

// finish decides a draft and tells every session that wrote part of it.
func (s *Store) finish(d *Draft, state, note string) {
	d.State, d.Note, d.Decided = state, note, s.now()
	log.Printf("%s %s %s", d.ID, state, d.MessageID) // never the text
	tell := []*Draft{d}
	if len(d.Sources) > 0 {
		tell = nil
		for _, id := range d.Sources {
			if source := s.data.Drafts[id]; source != nil {
				source.State, source.Decided, source.MessageID = state, d.Decided, d.MessageID
				tell = append(tell, source)
			}
		}
	}
	for _, t := range tell {
		s.tell(t, Event{State: state, To: d.To, MessageID: d.MessageID, RootID: d.RootID, Own: d.Own == t.Origins[0].ID, OwnDefault: d.Own == t.Origins[0].ID && d.Replies == nil,
			Note: note, Text: d.Readable(), Changed: d.Edited || t.Edited || len(d.Sources) > 0, Merged: len(d.Sources)})
	}
}

// ---- reading ----

func (s *Store) in(states ...string) []*Draft {
	var out []*Draft
	for _, d := range s.data.Drafts {
		if slices.Contains(states, d.State) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b *Draft) int { return a.Created.Compare(b.Created) })
	return out
}

// Lists returns copies of the drafts not decided yet, oldest first, and of those
// decided in the last three days, newest first.
func (s *Store) Lists() (waiting, decided []*Draft) {
	s.mu.Lock()
	defer s.mu.Unlock()
	merged := map[string]bool{}
	for _, d := range s.data.Drafts {
		for _, id := range d.Sources {
			merged[id] = true
		}
	}
	for _, d := range s.in(Waiting, Changes, Held, Scheduled) {
		waiting = append(waiting, clone(d))
	}
	for _, d := range s.data.Drafts {
		if !d.Decided.IsZero() && !merged[d.ID] && s.now().Sub(d.Decided) < Lifetime {
			decided = append(decided, clone(d))
		}
	}
	slices.SortFunc(decided, func(a, b *Draft) int { return b.Decided.Compare(a.Decided) })
	return waiting, decided
}

// Linked is the item an address names. For one that was combined with others it
// is the combined message.
func (s *Store) Linked(id string) *Draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data.Drafts[id]
	if d == nil {
		return nil
	}
	for _, m := range s.data.Drafts {
		if slices.Contains(m.Sources, id) {
			d = m
		}
	}
	return clone(d)
}

// Mine returns copies of the drafts whose origin starts with prefix.
func (s *Store) Mine(prefix string) []*Draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*Draft{}
	for _, d := range s.data.Drafts {
		if len(d.Sources) == 0 && strings.HasPrefix(d.Origins[0].ID, prefix) {
			out = append(out, clone(d))
		}
	}
	slices.SortFunc(out, func(a, b *Draft) int { return b.Created.Compare(a.Created) })
	return out
}

// Events returns what prefix's sessions have not taken yet, and a channel that
// closes when there is more.
func (s *Store) Events(prefix string) ([]Event, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Event{}
	for _, e := range s.data.Events {
		if strings.HasPrefix(e.Origin, prefix) && (s.cfg.Wakes == nil || s.isBot(prefix)) {
			out = append(out, e)
		}
	}
	return out, s.fresh
}

// Taken drops an event its machine has handled.
func (s *Store) Taken(prefix string, seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Events = slices.DeleteFunc(s.data.Events, func(e Event) bool {
		if e.Seq != seq || !strings.HasPrefix(e.Origin, prefix) {
			return false
		}
		if d := s.data.Drafts[e.DraftID]; d != nil {
			for i := range d.Feedback {
				if d.Feedback[i].Seq == seq {
					d.Feedback[i].Taken = s.now()
				}
			}
		}
		return true
	})
	return s.save()
}

// Sweep expires old drafts and forgets decided ones after a month.
func (s *Store) Sweep() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.sweepOutside(); err != nil {
		return err
	}
	for id := range s.heard {
		if d := s.data.Drafts[id]; d == nil || !d.open() {
			delete(s.heard, id)
		}
	}
	changed := false
	for id, d := range s.data.Drafts {
		switch {
		case d.pending() && !s.now().Before(d.Expires):
			s.finish(d, Expired, "")
			changed = true
		case !d.Decided.IsZero() && s.now().Sub(d.Decided) > keepFor && (d.Answer == nil || s.now().Sub(d.Decided) > recordsFor):
			delete(s.data.Drafts, id)
			changed = true
		}
	}
	s.sweepImages()
	s.sweepAttached()
	if !changed {
		return nil
	}
	return s.save()
}
