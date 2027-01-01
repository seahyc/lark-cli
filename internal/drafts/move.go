package drafts

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"time"
)

// The page can move to a new address with a passkey of its own. The new passkey
// is made there, and one of the old ones signs, at the old address, that it now
// speaks for the owner. The service and every courier check that signature, so
// neither has to take the other's word for a new key.

// Address is where the page is, or is to be.
type Address struct {
	Origin string `json:"origin"`
	RPID   string `json:"rp_id"`
}

// Moved is the owner's signed statement of the move.
type Moved struct {
	Statement string    `json:"statement"`
	Assertion Assertion `json:"assertion"`
}

type moveSaid struct {
	Move  string `json:"move"`
	RPID  string `json:"rp_id"`
	Key   Key    `json:"key"`
	Nonce string `json:"nonce"`
}

// next is who the owner is after the move, if one of his passkeys of before said so.
func (m *Moved) next(o *Owner) (*Owner, error) {
	digest := sha256.Sum256([]byte(m.Statement))
	if err := verifyAssertion(m.Assertion, o.Keys, o.RPID, o.Origin, digest[:]); err != nil {
		return nil, err
	}
	var said moveSaid
	if err := json.Unmarshal([]byte(m.Statement), &said); err != nil || said.Move == "" || said.RPID == "" {
		return nil, fmt.Errorf("the owner did not sign a move")
	}
	if _, err := said.Key.public(); err != nil {
		return nil, err
	}
	return &Owner{said.Move, said.RPID, []Key{said.Key}}, nil
}

// base is the owner before the passkeys they added or removed: from the
// settings, or from the move.
func (s *Store) base() *Owner {
	if b := s.from.Load(); b != nil {
		return b
	}
	return &Owner{s.cfg.Origin, s.cfg.RPID, s.cfg.Keys}
}

// settleAddress works out which address is the page's now, and whose passkeys it
// takes. The caller holds s.mu or is alone.
func (s *Store) settleAddress() {
	at := &Owner{s.cfg.Origin, s.cfg.RPID, s.cfg.Keys}
	if m := s.cfg.Move; m != nil && s.data.Moved != nil {
		next, err := s.data.Moved.next(at)
		if err == nil && next.Origin == m.Origin && next.RPID == m.RPID {
			at = next
		} else {
			log.Printf("error: the recorded move does not hold, so the page stays at %s (%v)", at.Origin, err)
		}
	}
	s.from.Store(at)
	now, err := at.with(s.data.Keys)
	if err != nil {
		log.Printf("error: the recorded passkey changes do not hold, so only the passkeys of the settings count (%v)", err)
		now = at
	}
	s.at.Store(now)
}

// here is where the page is now and whose passkeys it takes.
func (s *Store) here() *Owner { return s.at.Load() }

func (s *Store) hasMoved() bool { return s.cfg.Move != nil && s.here().Origin == s.cfg.Move.Origin }

func host(origin string) string {
	u, _ := url.Parse(origin)
	return u.Host
}

// moveLife is how long he has from starting the move to signing it.
const moveLife = 10 * time.Minute

// moving is a move that was started and is not signed yet.
type moving struct {
	ticket    string
	challenge []byte // for making the new passkey
	key       *Key   // the one made
	session   string // of the browser that made it, good once the move is signed
	expires   time.Time
}

// pending returns the started move that ticket names. The caller holds p.mu.
func (p *Page) pending(ticket string) (*moving, error) {
	m := p.move
	if m == nil || ticket == "" || m.ticket != ticket || !p.store.now().Before(m.expires) {
		return nil, problem(400, "That took too long. Start the move again from the old address.")
	}
	return m, nil
}

// routeMove adds the calls of a move. They exist only while one is configured
// and not done.
func (p *Page) routeMove(mux *http.ServeMux) {
	to := p.cfg.Move
	handle(p, mux, "GET /api/move", func(struct{}) (any, error) {
		if p.store.hasMoved() {
			return map[string]string{"to": ""}, nil
		}
		return map[string]string{"to": to.Origin}, nil
	})
	handle(p, mux, "POST /api/move/begin", func(struct{}) (any, error) {
		if p.store.hasMoved() { // an old link to this step must not replace the passkey again
			return nil, problem(409, "This page has already moved. There is nothing to do.")
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.move = &moving{ticket: rand.Text(), expires: p.store.now().Add(moveLife)}
		return map[string]string{"url": to.Origin + "/#enrol=" + p.move.ticket}, nil
	})
	// These two are asked at the new address, where nobody can be signed in yet:
	// the ticket came from a signed-in page, and nothing counts until it is signed.
	mux.HandleFunc("POST /api/enrol/begin", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Ticket string `json:"ticket"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			answer(w, nil, problem(400, "The page sent something unreadable. Reload it."))
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		m, err := p.pending(q.Ticket)
		if err != nil {
			answer(w, nil, err)
			return
		}
		m.challenge = make([]byte, 32)
		rand.Read(m.challenge)
		answer(w, map[string]any{"options": creation(to.RPID, p.cfg.OwnerName, m.challenge)}, nil)
	})
	mux.HandleFunc("POST /api/enrol/finish", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Ticket string `json:"ticket"`
			created
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			answer(w, nil, problem(400, "The page sent something unreadable. Reload it."))
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		m, err := p.pending(q.Ticket)
		if err != nil {
			answer(w, nil, err)
			return
		}
		key, err := q.created.verify(to, m.challenge)
		if err != nil || m.key != nil { // one passkey to a move
			answer(w, nil, problem(403, "That passkey could not be added. Start the move again from the old address."))
			return
		}
		m.key, m.session = &key, rand.Text()+rand.Text()
		setSession(w, m.session)
		answer(w, map[string]string{"url": p.cfg.Origin + "/#move=" + m.ticket}, nil)
	})
	mux.HandleFunc("POST /api/move/sign", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Ticket string `json:"ticket"`
		}
		if !p.admit(w, r, &q) {
			return
		}
		p.mu.Lock()
		m, err := p.pending(q.Ticket)
		var key *Key
		if err == nil {
			key = m.key
		}
		p.mu.Unlock()
		if key == nil {
			answer(w, nil, problem(400, "The new passkey is not there. Start the move again."))
			return
		}
		statement, _ := json.Marshal(moveSaid{to.Origin, to.RPID, *key, rand.Text()})
		digest := sha256.Sum256(statement)
		p.ask(w, p.approvals, approvalTicket{challenge: digest[:], statement: string(statement), id: moveTicket, hash: q.Ticket})
	})
	handle(p, mux, "POST /api/move/finish", func(q signed) (any, error) {
		t, err := p.redeem(p.approvals, q)
		if err != nil {
			return nil, err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		m, err := p.pending(t.hash)
		if err != nil || t.id != moveTicket {
			return nil, problem(400, "That took too long. Start the move again.")
		}
		if err := p.store.moveTo(Moved{t.statement, q.Credential}, m.session); err != nil {
			return nil, err
		}
		p.move = nil
		return map[string]string{"url": to.Origin + "/"}, nil
	})
}

// moveTicket marks the question that signs a move; no draft has this id.
const moveTicket = "move"

func (s *Store) moveTo(m Moved, session string) error {
	s.mu.Lock()
	before := s.data.Moved
	s.data.Moved = &m
	s.settleAddress()
	if !s.hasMoved() {
		s.data.Moved = before // or the next save would keep a move that does not hold
	}
	s.mu.Unlock()
	if !s.hasMoved() {
		return problem(500, "The move could not be recorded. The page stays here.")
	}
	return s.keepSession(session)
}

// creation is what the browser is asked to make a passkey with.
func creation(rpid, ownerName string, challenge []byte) map[string]any {
	return map[string]any{
		"challenge": b64.EncodeToString(challenge), "rp": map[string]string{"id": rpid, "name": "Desk"},
		"user":                   map[string]string{"id": b64.EncodeToString([]byte("owner")), "name": ownerName, "displayName": ownerName},
		"pubKeyCredParams":       []map[string]any{{"type": "public-key", "alg": -7}},
		"authenticatorSelection": map[string]string{"residentKey": "preferred", "userVerification": "required"},
		"attestation":            "none", "timeout": ticketLife.Milliseconds(),
	}
}

// created is what the browser returns from navigator.credentials.create.
type created struct {
	ID         string `json:"id"`
	ClientData string `json:"client_data"`
	AuthData   string `json:"auth_data"`
	PublicKey  string `json:"public_key"` // SubjectPublicKeyInfo, DER
}

const flagAttested = 0x40

// verify checks a new passkey: made for this address and this question, by
// somebody who was verified.
func (c created) verify(at *Address, challenge []byte) (Key, error) {
	var key Key
	clientData, err1 := b64.DecodeString(c.ClientData)
	authData, err2 := b64.DecodeString(c.AuthData)
	spki, err3 := b64.DecodeString(c.PublicKey)
	if err1 != nil || err2 != nil || err3 != nil {
		return key, errPasskey
	}
	var client struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}
	if json.Unmarshal(clientData, &client) != nil || client.Type != "webauthn.create" || client.Origin != at.Origin ||
		client.CrossOrigin || len(challenge) == 0 || client.Challenge != b64.EncodeToString(challenge) {
		return key, errPasskey
	}
	site, need := sha256.Sum256([]byte(at.RPID)), byte(flagPresent|flagVerified|flagAttested)
	// 32 of the site, a flag byte, a counter, the authenticator's kind, then the id with its length.
	if len(authData) < 55 || !bytes.Equal(authData[:32], site[:]) || authData[32]&need != need {
		return key, errPasskey
	}
	n := int(binary.BigEndian.Uint16(authData[53:55]))
	if n == 0 || len(authData) < 55+n || b64.EncodeToString(authData[55:55+n]) != c.ID {
		return key, errPasskey
	}
	parsed, err := x509.ParsePKIXPublicKey(spki)
	public, ok := parsed.(*ecdsa.PublicKey)
	if err != nil || !ok || public.Curve != elliptic.P256() {
		return key, errPasskey
	}
	key = Key{ID: c.ID, X: b64.EncodeToString(public.X.FillBytes(make([]byte, 32))), Y: b64.EncodeToString(public.Y.FillBytes(make([]byte, 32)))}
	_, err = key.public()
	return key, err
}
