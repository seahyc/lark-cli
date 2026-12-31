package drafts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The owner can have several passkeys. Each one added or removed is a statement
// that a passkey of that moment signed, chained to the statement before it. The
// service and every courier follow the chain from the passkeys they were set up
// with, so a new key never rests on a signed-in browser or on the service's word.

// KeyChange is one signed step.
type KeyChange struct {
	Statement string    `json:"statement"`
	Assertion Assertion `json:"assertion"`
	At        time.Time `json:"at"` // for the list on the page; not signed
}

type keySaid struct {
	Passkeys string `json:"passkeys"` // add or remove
	Key      Key    `json:"key"`
	Name     string `json:"name,omitempty"`
	After    string `json:"after"` // chainStart, or the digest of the statement before
	Nonce    string `json:"nonce"`
}

const (
	maxKeys       = 8
	maxKeyName    = 40
	passkeyTicket = "passkeys" // marks the question that signs a change; no draft has this id
)

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// chainStart ties the first change to the passkeys it starts from.
func chainStart(o *Owner) string {
	ids := make([]string, len(o.Keys))
	for i, k := range o.Keys {
		ids[i] = k.ID + " " + k.X + " " + k.Y
	}
	slices.Sort(ids)
	return digest(o.Origin + "\n" + o.RPID + "\n" + strings.Join(ids, "\n"))
}

// with is the owner after the changes: all of them hold, or none is taken.
func (o *Owner) with(chain []KeyChange) (*Owner, error) {
	now := &Owner{o.Origin, o.RPID, slices.Clone(o.Keys)}
	after := chainStart(o)
	for i, c := range chain {
		sum := sha256.Sum256([]byte(c.Statement))
		if err := verifyAssertion(c.Assertion, now.Keys, now.RPID, now.Origin, sum[:]); err != nil {
			return nil, fmt.Errorf("passkey change %d: %w", i+1, err)
		}
		var said keySaid
		if json.Unmarshal([]byte(c.Statement), &said) != nil || said.After != after {
			return nil, fmt.Errorf("passkey change %d is out of place", i+1)
		}
		at := slices.IndexFunc(now.Keys, func(k Key) bool { return k.ID == said.Key.ID })
		switch {
		case said.Passkeys == "add" && at < 0 && len(now.Keys) < maxKeys:
			if _, err := said.Key.public(); err != nil {
				return nil, err
			}
			now.Keys = append(now.Keys, said.Key)
		case said.Passkeys == "remove" && at >= 0 && len(now.Keys) > 1:
			now.Keys = slices.Delete(now.Keys, at, at+1)
		default:
			return nil, fmt.Errorf("passkey change %d cannot be made", i+1)
		}
		after = digest(c.Statement)
	}
	return now, nil
}

// keyed is with, or the passkeys of before when the changes are not about them.
func (o *Owner) keyed(chain []KeyChange) *Owner {
	if now, err := o.with(chain); err == nil {
		return now
	}
	return o
}

// Newer is what a courier keeps: the changes offered, if they hold for its owner
// and only add to those it kept. So a removed passkey stays removed even if the
// service later leaves the removal out.
func (o *Owner) Newer(kept, offered []KeyChange) []KeyChange {
	if _, err := o.with(offered); err != nil {
		return kept
	}
	if _, err := o.with(kept); err != nil {
		return offered // the owner this machine was given has changed
	}
	if len(offered) < len(kept) {
		return kept
	}
	for i := range kept {
		if kept[i].Statement != offered[i].Statement {
			return kept
		}
	}
	return offered
}

// pendingKey is a change that was asked for and is not signed yet.
type pendingKey struct {
	ticket    string
	challenge []byte // for making a new passkey
	name      string
	expires   time.Time
}

type listedKey struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Added time.Time `json:"added,omitzero"`
}

func (s *Store) passkeys() []listedKey {
	now := s.here()
	s.mu.Lock()
	defer s.mu.Unlock()
	added := map[string]listedKey{}
	for _, c := range s.data.Keys {
		var said keySaid
		if json.Unmarshal([]byte(c.Statement), &said) == nil && said.Passkeys == "add" {
			added[said.Key.ID] = listedKey{Name: said.Name, Added: c.At}
		}
	}
	list := []listedKey{}
	for _, k := range now.Keys {
		l, found := added[k.ID]
		if !found {
			l.Name = "First passkey"
		}
		l.ID = k.ID
		list = append(list, l)
	}
	return list
}

// ask a passkey of now to sign one change.
func (p *Page) askChange(w http.ResponseWriter, said keySaid) {
	p.store.mu.Lock()
	chain := p.store.data.Keys
	p.store.mu.Unlock()
	said.After, said.Nonce = chainStart(p.store.base()), rand.Text()
	if _, err := p.store.base().with(chain); err == nil && len(chain) > 0 {
		said.After = digest(chain[len(chain)-1].Statement)
	}
	statement, _ := json.Marshal(said)
	sum := sha256.Sum256(statement)
	p.mu.Lock() // one change waits at a time, so two signed ones cannot fork the chain
	maps.DeleteFunc(p.approvals, func(_ string, t approvalTicket) bool { return t.id == passkeyTicket })
	p.mu.Unlock()
	p.ask(w, p.approvals, approvalTicket{challenge: sum[:], statement: string(statement), id: passkeyTicket})
}

// changeKeys records one signed change, if the chain still holds with it. keep
// is the session of the browser that made it: a removal signs the others out.
func (s *Store) changeKeys(c KeyChange, keep string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := s.base() // read under the lock: a move changes it
	chain := s.data.Keys
	if _, err := base.with(chain); err != nil {
		chain = nil // it was about other passkeys, as after the settings changed
	}
	chain = append(slices.Clone(chain), c)
	now, err := base.with(chain)
	if err != nil {
		log.Printf("error: a passkey change was refused: %v", err)
		return problem(409, "The passkeys changed meanwhile. Nothing was done. Try again.")
	}
	before, sessions := s.data.Keys, s.data.Sessions
	s.data.Keys = chain
	var said keySaid
	if json.Unmarshal([]byte(c.Statement), &said); said.Passkeys == "remove" {
		key := sessionKey(keep)
		s.data.Sessions = map[string]time.Time{key: sessions[key]}
	}
	if err := s.save(); err != nil {
		s.data.Keys, s.data.Sessions = before, sessions
		return err
	}
	s.at.Store(now)
	s.touch() // couriers hear of it at once
	return nil
}

func (p *Page) routeKeys(mux *http.ServeMux) {
	handle(p, mux, "GET /api/passkeys", func(struct{}) (any, error) {
		return map[string]any{"passkeys": p.store.passkeys()}, nil
	})
	handle(p, mux, "POST /api/passkeys/add", func(q struct {
		Name string `json:"name"`
	}) (any, error) {
		name := strings.TrimSpace(q.Name)
		if name == "" || utf8.RuneCountInString(name) > maxKeyName {
			return nil, problem(400, "Give the passkey a name of up to %d characters.", maxKeyName)
		}
		at := p.store.here()
		if len(at.Keys) >= maxKeys {
			return nil, problem(409, "There are %d passkeys already. Remove one first.", maxKeys)
		}
		challenge, user := make([]byte, 32), make([]byte, 16)
		rand.Read(challenge)
		rand.Read(user) // a new one each time, so no provider replaces a passkey that works
		have := []map[string]string{}
		for _, k := range at.Keys {
			have = append(have, map[string]string{"type": "public-key", "id": k.ID})
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.adding = &pendingKey{rand.Text(), challenge, name, p.store.now().Add(ticketLife)}
		return map[string]any{"ticket": p.adding.ticket, "options": map[string]any{
			"challenge": b64.EncodeToString(challenge), "rp": map[string]string{"id": at.RPID, "name": "Desk"},
			"user":                   map[string]string{"id": b64.EncodeToString(user), "name": p.cfg.OwnerName + " (" + name + ")", "displayName": p.cfg.OwnerName},
			"pubKeyCredParams":       []map[string]any{{"type": "public-key", "alg": -7}},
			"excludeCredentials":     have,
			"authenticatorSelection": map[string]string{"residentKey": "preferred", "userVerification": "required"},
			"attestation":            "none", "timeout": ticketLife.Milliseconds(),
		}}, nil
	})
	// The new passkey was made. It counts only once one that already works signs for it.
	mux.HandleFunc("POST /api/passkeys/made", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Ticket string `json:"ticket"`
			created
		}
		if !p.admit(w, r, &q) {
			return
		}
		p.mu.Lock()
		a := p.adding
		if a != nil && q.Ticket == a.ticket {
			p.adding = nil // one passkey to a question
		}
		p.mu.Unlock()
		if a == nil || q.Ticket != a.ticket || !p.store.now().Before(a.expires) {
			answer(w, nil, problem(400, "That took too long. Start again."))
			return
		}
		at := p.store.here()
		key, err := q.created.verify(&Address{at.Origin, at.RPID}, a.challenge)
		if err != nil || slices.ContainsFunc(at.Keys, func(k Key) bool { return k.ID == key.ID }) {
			answer(w, nil, problem(403, "That passkey could not be added."))
			return
		}
		p.askChange(w, keySaid{Passkeys: "add", Key: key, Name: a.name})
	})
	mux.HandleFunc("POST /api/passkeys/remove", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID string `json:"id"`
		}
		if !p.admit(w, r, &q) {
			return
		}
		keys := p.store.here().Keys
		i := slices.IndexFunc(keys, func(k Key) bool { return k.ID == q.ID })
		switch {
		case i < 0:
			answer(w, nil, problem(404, "That passkey is not here any more."))
		case len(keys) == 1:
			answer(w, nil, problem(409, "That is your only passkey. Add another one first."))
		default:
			p.askChange(w, keySaid{Passkeys: "remove", Key: keys[i]})
		}
	})
	mux.HandleFunc("POST /api/passkeys/confirm", func(w http.ResponseWriter, r *http.Request) {
		var q signed
		if !p.admit(w, r, &q) {
			return
		}
		t, err := p.redeem(p.approvals, q)
		if err == nil && t.id != passkeyTicket {
			err = problem(400, "That was another question. Try again.")
		}
		if err == nil {
			c, _ := r.Cookie(cookieName) // admit has read it
			err = p.store.changeKeys(KeyChange{t.statement, q.Credential, p.store.now()}, c.Value)
		}
		answer(w, ok, err)
	})
}
