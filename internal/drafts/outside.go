package drafts

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A message in another app is written, shown and approved like the others, but
// this service has no login for that app. The machine that wrote it has one. It
// runs a courier (courier.go), which reads the conversation, checks the owner's
// signature itself, and sends exactly what was approved.

// Outside says where such a message goes and as whom. The approval covers all of it.
type Outside struct {
	App       string   `json:"app"`
	Account   string   `json:"account"` // the owner's, as he knows it
	AccountID string   `json:"account_id"`
	Chat      string   `json:"chat"` // as the courier names it
	To        []string `json:"to"`   // everybody who gets it: name and address
	Cc        []string `json:"cc,omitempty"`
	Bcc       []string `json:"bcc,omitempty"`
	Subject   string   `json:"subject,omitempty"`
	Files     []string `json:"files,omitempty"` // SHA-256 and name, in order
}

// Described is what a courier says of a place: what will be approved, how to show
// it, and what was said there.
type Described struct {
	Outside
	Name   string `json:"name"`
	Group  bool   `json:"group,omitempty"`
	Self   bool   `json:"self,omitempty"` // the owner's notes to himself
	Reply  *Quote `json:"reply,omitempty"`
	Said   []Said `json:"said"`
	Unread bool   `json:"unread,omitempty"` // it could not be read just now
}

const (
	courierGone = 90 * time.Second // without a word from it, its machine is offline
	courierSlow = 10 * time.Minute // a send without an outcome after this is unsure
)

func (d *Draft) app() string {
	if d.Payload.Outside != nil {
		return d.Payload.Outside.App
	}
	return "Lark"
}

// composeOutside is compose for another app: the courier has said where it goes.
func (s *Store) composeOutside(d *Draft, text string, at *Described) error {
	if err := checkText(text); err != nil {
		return err
	}
	if at != nil {
		o := at.Outside
		switch {
		case d.Card || strings.Contains(text, imageMark):
			return problem(400, "In %s, pictures go below the text, and there are no cards.", o.App)
		case o.App == "" || o.App == "Lark" || o.Account == "" || o.AccountID == "" || o.Chat == "" || len(o.To) == 0 || at.Name == "":
			return problem(400, "This machine did not say where the message goes.")
		case o.Subject == "" && len(d.Images) > 1:
			return problem(400, "In %s, a message takes one picture or video.", o.App)
		case len(o.Subject) > 400 || strings.ContainsAny(o.Subject, "\r\n") || secret.MatchString(o.Subject):
			return problem(400, "That subject cannot be used.")
		case len(o.App) > 40 || len(o.To)+len(o.Cc)+len(o.Bcc) > 1100:
			return problem(400, "That is too many recipients.")
		}
		for _, list := range [][]string{o.To, o.Cc, o.Bcc} {
			slices.Sort(list)
		}
		o.Files = nil
		for _, i := range d.Images {
			o.Files = append(o.Files, i.SHA+" "+i.Name)
		}
		d.Payload = Payload{ChatID: o.Chat, ParentID: d.Payload.ParentID, MsgType: "text", Outside: &o}
		everybody := append(append(slices.Clone(o.To), o.Cc...), o.Bcc...)
		d.To = Place{ID: o.App + ":" + o.Chat + mailTo(o), Name: shorten(at.Name, 120), People: everybody, Members: len(everybody), Direct: !at.Group}
		d.Reply, d.Warnings = at.Reply, nil
		if d.Reply != nil {
			d.Reply.Text = shorten(d.Reply.Text, 280)
		}
	}
	d.Text = text
	content, _ := json.Marshal(map[string]string{"text": text})
	d.Payload.Content = string(content)
	return nil
}

// mailTo tells new emails to different people apart; they have no chat yet.
func mailTo(o Outside) string {
	if o.Subject == "" || len(o.To) == 0 {
		return ""
	}
	return ":" + o.To[0]
}

// hear keeps what a courier read around a draft.
func (s *Store) hear(id string, said []Said, unread bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(said) > 60 {
		said = said[len(said)-60:]
	}
	for i := range said {
		if said[i].Pictures = nil; !strings.HasPrefix(said[i].Link, "https://mail.google.com/mail/") {
			said[i].Link = "" // the only other app with an address for a message
		}
	}
	old := s.heard[id]
	if unread && old != nil {
		said = old.said
	}
	s.heard[id] = &talk{said: said, at: s.now(), failed: unread}
	if t := s.talks[id]; t != nil {
		t.at = time.Time{} // look again at once
	}
}

// heardOf is the conversation around an outside draft, as its machine last told it.
func (s *Store) heardOf(id string) ([]Said, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.heard[id]
	if t == nil || t.failed || s.now().Sub(t.at) > courierGone {
		return nil, fmt.Errorf("its machine has not read it lately")
	}
	return slices.Clone(t.said), nil
}

// offline names the machine an outside draft waits for, when it is not there.
func (s *Store) offline(d *Draft) string {
	if d.Payload.Outside == nil || !d.open() {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.cfg.Clients {
		if strings.HasPrefix(d.Origins[0].ID, c.Prefix) && s.now().Sub(s.couriers[c.Prefix]) > courierGone {
			return c.Name
		}
	}
	return ""
}

// Delivery is one approved message for a courier, with the owner's signature.
type Delivery struct {
	ID      string      `json:"id"`
	Rev     int         `json:"rev"`
	Payload Payload     `json:"payload"`
	Images  []Image     `json:"images,omitempty"`
	Proof   Proof       `json:"proof"`
	SendAt  time.Time   `json:"send_at"`
	Moved   *Moved      `json:"moved,omitempty"` // when the passkey that signed Proof came with a move
	Keys    []KeyChange `json:"keys,omitempty"`  // the passkeys added and removed since
}

type Watched struct {
	ID       string `json:"id"`
	ParentID string `json:"parent_id,omitempty"`
	Outside
}

// Errand is what a machine's courier should do now.
type Errand struct {
	Read []Watched   `json:"read"`
	Send []Delivery  `json:"send"`
	Keys []KeyChange `json:"keys,omitempty"` // so a courier hears of a removed passkey at once
}

// Errands also notes that the courier is there.
func (s *Store) Errands(prefix string) (e Errand, moved <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now().Sub(s.couriers[prefix]) > courierGone {
		s.touch() // the page says it is offline
	}
	s.couriers[prefix] = s.now()
	e = Errand{Read: []Watched{}, Send: []Delivery{}, Keys: s.data.Keys}
	for _, d := range s.in(Waiting, Held, Changes, Scheduled) {
		if d.Payload.Outside == nil || !strings.HasPrefix(d.Origins[0].ID, prefix) {
			continue
		}
		e.Read = append(e.Read, Watched{d.ID, d.Payload.ParentID, *d.Payload.Outside})
		if d.State == Scheduled && d.Proof != nil && !s.now().Before(d.SendAt) {
			e.Send = append(e.Send, Delivery{d.ID, d.Rev, d.Payload, d.Images, *d.Proof, d.SendAt, s.data.Moved, s.data.Keys})
		}
	}
	return e, s.moved
}

// Claim lets a courier send an approved draft, once. It is asked right before,
// with the conversation as it is then.
func (s *Store) Claim(prefix, id string, rev int, said []Said) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.courierDraft(prefix, id)
	if err != nil {
		return err
	}
	if d.State != Scheduled || d.Rev != rev || s.now().Before(d.SendAt) {
		return errGone
	}
	if late, err := s.tooLate(d); late {
		return cmpErr(err, problem(409, "It is too late for that message."))
	}
	if !d.atOnce() || d.close() {
		if stopped, err := s.wroteFirst(d, said); stopped {
			return cmpErr(err, problem(409, "Somebody wrote there first."))
		}
	}
	d.State, d.Claimed = Sending, s.now()
	if err := s.save(); err != nil {
		d.State = Scheduled
		return err
	}
	return nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// atOnce says that the owner approved it to go out right away.
func (d *Draft) atOnce() bool { return d.Proof != nil && d.SendAt.Equal(d.Proof.At) }

func (s *Store) courierDraft(prefix, id string) (*Draft, error) {
	d := s.data.Drafts[id]
	if d == nil || d.Payload.Outside == nil || !strings.HasPrefix(d.Origins[0].ID, prefix) {
		return nil, errGone
	}
	return d, nil
}

// Delivered keeps what became of a message a courier handled. Failed means that it
// certainly did not go out.
func (s *Store) Delivered(prefix, id string, rev int, state, message, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.courierDraft(prefix, id)
	if err != nil {
		return err
	}
	if d.Rev != rev || d.State != Sending && (d.State != Scheduled || state != Failed) {
		return errGone
	}
	switch state {
	case Sent:
		d.MessageID = shorten(message, 200)
		s.finish(d, Sent, "")
	case Failed:
		return s.stop(d, fmt.Sprintf("This was not sent at %s: %s", clock(d.SendAt, s.now()), shorten(note, 300)))
	default:
		s.finish(d, Unsure, d.app()+" gave no clear answer.")
	}
	return s.save()
}

// tooLate stops a scheduled draft whose time is long past.
func (s *Store) tooLate(d *Draft) (bool, error) {
	if s.now().Sub(d.SendAt) <= lateMost {
		return false, nil
	}
	return true, s.stop(d, fmt.Sprintf("This could not be sent at %s, and it is now more than 30 minutes late.", clock(d.SendAt, s.now())))
}

// sweepOutside ends what no courier came for, and what one began and never ended.
func (s *Store) sweepOutside() (err error) {
	for _, d := range s.in(Scheduled, Sending) {
		switch {
		case d.Payload.Outside == nil:
		case d.State == Scheduled:
			_, err = s.tooLate(d)
		case s.now().Sub(d.Claimed) > courierSlow:
			s.finish(d, Unsure, "Its machine did not say whether it was sent.")
			err = s.save()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Settle waits a moment for a courier to send what was just approved.
func (s *Store) Settle(id string, most time.Duration) *Draft {
	stop := time.After(most)
	for {
		s.mu.Lock()
		d, moved := s.data.Drafts[id], s.moved
		if d == nil {
			s.mu.Unlock()
			return nil
		}
		now := clone(d)
		s.mu.Unlock()
		if now.State != Scheduled && now.State != Sending {
			return now
		}
		select {
		case <-moved:
		case <-stop:
			return now
		}
	}
}

// Verify is the courier's own check of the owner's approval: his passkey signed
// this message, for this time. It does not take the service's word for it.
func (d *Delivery) Verify(o *Owner, now time.Time) error {
	var said struct {
		Approve string `json:"approve"`
		Rev     int    `json:"rev"`
		Hash    string `json:"message_sha256"`
		SendAt  string `json:"send_at"`
	}
	digest := sha256.Sum256([]byte(d.Proof.Statement))
	mine := o.keyed(d.Keys)
	err := verifyAssertion(d.Proof.Assertion, mine.Keys, mine.RPID, mine.Origin, digest[:])
	if err != nil && d.Moved != nil {
		if next, moved := d.Moved.next(o); moved == nil {
			next = next.keyed(d.Keys)
			err = verifyAssertion(d.Proof.Assertion, next.Keys, next.RPID, next.Origin, digest[:])
		}
	}
	if err != nil {
		return err
	}
	if json.Unmarshal([]byte(d.Proof.Statement), &said) != nil || said.Approve != d.ID || said.Rev != d.Rev || said.Hash != d.Payload.Hash() || d.Payload.Outside == nil {
		return fmt.Errorf("the owner approved something else")
	}
	if said.SendAt != "now" {
		at, err := time.Parse(time.RFC3339Nano, said.SendAt)
		if err != nil || now.Before(at.Add(-time.Minute)) || now.Sub(at) > lateMost+time.Minute {
			return fmt.Errorf("the owner approved it for another time")
		}
	}
	var files []string
	for _, i := range d.Images {
		files = append(files, i.SHA+" "+i.Name)
	}
	if !slices.Equal(files, d.Payload.Outside.Files) {
		return fmt.Errorf("the files are not the approved ones")
	}
	return nil
}

// Owner is what a courier knows of the owner: kept on its machine, not asked for.
type Owner struct {
	Origin string `json:"origin"`
	RPID   string `json:"rp_id"`
	Keys   []Key  `json:"keys"`
}

// Same says whether a place is still what was approved: the account and everybody
// who gets the message.
func (o Outside) Same(now Outside) bool {
	for _, list := range [][]string{now.To, now.Cc, now.Bcc} {
		slices.Sort(list)
	}
	return o.App == now.App && o.AccountID == now.AccountID && o.Account == now.Account && o.Chat == now.Chat && o.Subject == now.Subject &&
		slices.Equal(o.To, now.To) && slices.Equal(o.Cc, now.Cc) && slices.Equal(o.Bcc, now.Bcc)
}
