package drafts

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The owner's devices show a notification when something starts to wait for him.
// Until a device has reported that it really showed one, the notice in Lark is
// sent as well. After that the notice comes back only for what no such device
// took, or what he has not opened in a while: nothing waits without him having
// been told in a way that works.

const (
	maxDevices = 10
	maxPushes  = 50               // of each device, to know their reports by
	unopened   = 30 * time.Minute // then the notice in Lark lists it too
)

// pushing is kept with the drafts, so it moves with them. Neither the key nor an
// address in it is ever logged or given to anyone.
type pushing struct {
	Key     string           `json:"key"`
	Devices []*device        `json:"devices,omitempty"`
	Told    map[string]*told `json:"told,omitempty"` // by item, while it waits
}

type device struct {
	ID       string    `json:"id"`
	Endpoint string    `json:"endpoint"`
	Public   string    `json:"p256dh"`
	Auth     string    `json:"auth"`
	Added    time.Time `json:"added"`
	Proven   time.Time `json:"proven,omitzero"` // when it first reported that it showed one
	Pushes   []pushed  `json:"pushes,omitempty"`
}

type pushed struct {
	Token string    `json:"token"`
	At    time.Time `json:"at"`
	Items []string  `json:"items,omitempty"`
}

type told struct {
	At     time.Time `json:"at"`
	By     []string  `json:"by,omitempty"`     // the devices whose push service took it
	Opened bool      `json:"opened,omitempty"` // or it waits by his own doing
}

// showing is all a push says. The service worker takes nothing else from it.
type showing struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	Token string `json:"token"`
}

// itemID is what may stand in a link to an item.
var itemID = regexp.MustCompile(`^[dv]-[A-Za-z0-9_.-]{1,110}$`)

func (p *pushing) proven() bool {
	return p != nil && slices.ContainsFunc(p.Devices, func(d *device) bool { return !d.Proven.IsZero() })
}

// untried says that an item waits for its push, so the notice waits for how it goes.
func (p *pushing) untried(id string) bool {
	return p != nil && len(p.Devices) > 0 && p.Told[id] == nil
}

// covers says whether an item needs no notice in Lark. One with a deadline gets
// it while half the time is left.
func (p *pushing) covers(w waits, now time.Time) bool {
	if !p.proven() || p.Told[w.ID] == nil {
		return false
	}
	t, alone := p.Told[w.ID], unopened
	if !w.Due.IsZero() {
		alone = min(alone, w.Due.Sub(t.At)/2)
	}
	return t.Opened || now.Sub(t.At) < alone && slices.ContainsFunc(p.Devices, func(d *device) bool {
		return !d.Proven.IsZero() && slices.Contains(t.By, d.ID)
	})
}

func (p *pushing) device(endpoint string) *device {
	if i := slices.IndexFunc(p.Devices, func(d *device) bool { return d.Endpoint == endpoint }); i >= 0 {
		return p.Devices[i]
	}
	return nil
}

// drop forgets devices. Without any, what was told is over too.
func (p *pushing) drop(gone func(*device) bool) {
	if p.Devices = slices.DeleteFunc(p.Devices, gone); len(p.Devices) == 0 {
		p.Told = nil
	}
}

// knows marks an item that waits because of what the owner himself just did.
// The caller holds s.mu.
func (s *Store) knows(id string) {
	if p := s.data.Push; p != nil && len(p.Devices) > 0 {
		p.tell(id, &told{At: s.now(), Opened: true})
	}
}

func (p *pushing) tell(id string, t *told) {
	if p.Told == nil {
		p.Told = map[string]*told{}
	}
	p.Told[id] = t
}

// untell makes an item news again. The caller holds s.mu.
func (s *Store) untell(id string) {
	if p := s.data.Push; p != nil {
		delete(p.Told, id)
	}
}

// pushKeys gives what pushes need, and makes the key the first time. The caller holds s.mu.
func (s *Store) pushKeys() (*pushing, error) {
	if s.data.Push == nil {
		s.data.Push = &pushing{Key: newPushKey()}
		if err := s.save(); err != nil {
			s.data.Push = nil
			return nil, err
		}
	}
	return s.data.Push, nil
}

// push tells the devices of what started to wait: each item once, and again when
// it waits again. What is written down first is that it was tried, so a restart
// in between leaves the item to the notice and never rings twice.
func (s *Store) push() error {
	s.mu.Lock()
	p := s.data.Push
	if p == nil || len(p.Devices) == 0 {
		s.mu.Unlock()
		return nil
	}
	now, all := s.now(), s.waiting()
	changed := false
	for id := range p.Told {
		if !slices.ContainsFunc(all, func(w waits) bool { return w.ID == id }) {
			delete(p.Told, id)
			changed = true
		}
	}
	news := slices.DeleteFunc(all, func(w waits) bool { return p.Told[w.ID] != nil })
	if len(news) == 0 || now.Sub(newest(news)) < noticeQuiet {
		defer s.mu.Unlock()
		if changed {
			return s.save()
		}
		return nil
	}
	say := showing{Title: news[0].Name, Body: news[0].Why}
	if !news[0].Due.IsZero() {
		say.Body = strings.TrimSpace(say.Body + " (by " + clock(news[0].Due, now) + ")")
	}
	if itemID.MatchString(news[0].ID) {
		say.ID = news[0].ID
	}
	if len(news) > 1 {
		names := []string{}
		for _, w := range news[:min(3, len(news))] {
			names = append(names, w.Name)
		}
		say = showing{Title: fmt.Sprintf("%d items are waiting", len(news)), Body: strings.Join(names, ", ")}
	}
	var ids []string
	for _, w := range news {
		ids = append(ids, w.ID)
		p.tell(w.ID, &told{At: now})
	}
	sends := []func() error{}
	for _, d := range p.Devices {
		sends = append(sends, s.pushTo(p, d, say, ids, now))
	}
	err := s.save()
	s.mu.Unlock()

	results := make([]error, len(sends))
	var wait sync.WaitGroup
	for i, send := range sends {
		wait.Add(1)
		go func() { defer wait.Done(); results[i] = send() }()
	}
	wait.Wait()
	return errors.Join(append(results, err)...)
}

// pushTo prepares one push and gives what sends it, to run without s.mu.
func (s *Store) pushTo(p *pushing, d *device, say showing, items []string, now time.Time) func() error {
	say.Token = rand.Text()
	d.Pushes = append(d.Pushes, pushed{say.Token, now, items})
	d.Pushes = d.Pushes[max(0, len(d.Pushes)-maxPushes):]
	to, kept, sender := *d, p.Key, s.here().Origin
	return func() error {
		key, err := pushKey(kept)
		if err == nil {
			text, _ := json.Marshal(say)
			err = to.post(s.pusher, key, sender, text, now)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if errors.Is(err, errUnsubscribed) {
			log.Printf("a device is not subscribed any more and was removed")
			p.drop(func(d *device) bool { return d.ID == to.ID })
			return errors.Join(s.save(), err)
		}
		if err != nil {
			return errors.Join(errors.New("a notification was not sent"), err)
		}
		for _, id := range items {
			if t := p.Told[id]; t != nil && t.At.Equal(now) {
				t.By = append(t.By, to.ID)
			}
		}
		return s.save()
	}
}

// Seen is a device reporting that it showed a notification, or that he opened it.
func (s *Store) Seen(token string, opened bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.data.Push
	if p == nil || token == "" {
		return nil
	}
	for _, d := range p.Devices {
		i := slices.IndexFunc(d.Pushes, func(o pushed) bool { return o.Token == token })
		if i < 0 {
			continue
		}
		changed := d.Proven.IsZero()
		if changed {
			d.Proven = s.now()
		}
		for _, id := range d.Pushes[i].Items {
			// Not when it has left and waits again since: that is another push.
			if t := p.Told[id]; opened && t != nil && !t.Opened && t.At.Equal(d.Pushes[i].At) {
				t.Opened, changed = true, true
			}
		}
		if changed {
			return s.save()
		}
	}
	return nil
}

// Subscribe adds a device. What waits already is in the notice, and stays there.
func (s *Store) Subscribe(endpoint, public, auth string) error {
	if !pushHost(endpoint) {
		return problem(400, "This browser’s push service is not one this page knows.")
	}
	if _, _, err := readKeys(public, auth); err != nil {
		return problem(400, "This browser gave no usable key for notifications.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.pushKeys()
	if err != nil {
		return err
	}
	if have := p.device(endpoint); have != nil && have.Public == public && have.Auth == auth {
		return nil
	}
	if len(p.Devices) == 0 {
		for _, w := range s.waiting() {
			p.tell(w.ID, &told{At: s.now()})
		}
	}
	p.Devices = slices.DeleteFunc(p.Devices, func(d *device) bool { return d.Endpoint == endpoint })
	if len(p.Devices) >= maxDevices { // the one that never showed anything goes first, then the oldest
		last := slices.MinFunc(p.Devices, func(a, b *device) int {
			if a.Proven.IsZero() != b.Proven.IsZero() {
				if a.Proven.IsZero() {
					return -1
				}
				return 1
			}
			return cmp.Or(a.Added.Compare(b.Added), strings.Compare(a.ID, b.ID))
		})
		p.Devices = slices.DeleteFunc(p.Devices, func(d *device) bool { return d == last })
	}
	p.Devices = append(p.Devices, &device{ID: rand.Text()[:10], Endpoint: endpoint, Public: public, Auth: auth, Added: s.now()})
	return s.save()
}

// Unsubscribe forgets this device, or all the others.
func (s *Store) Unsubscribe(endpoint string, others bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.data.Push
	if p == nil {
		return nil
	}
	p.drop(func(d *device) bool { return (d.Endpoint == endpoint) != others })
	return s.save()
}

// TryPush sends a notification to one device, to see that it arrives.
func (s *Store) TryPush(endpoint string) error {
	s.mu.Lock()
	var d *device
	p := s.data.Push
	if p != nil {
		d = p.device(endpoint)
	}
	if d == nil {
		s.mu.Unlock()
		return problem(404, "Notifications are off on this device. Turn them on first.")
	}
	send := s.pushTo(p, d, showing{Title: "Notifications work", Body: "You will hear of what waits for you here."}, nil, s.now())
	err := s.save()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := send(); errors.Is(err, errUnsubscribed) {
		return problem(410, "This device’s subscription has ended. Turn notifications on again.")
	} else if err != nil {
		log.Printf("error: %v", err)
		return problem(502, "The push service did not take the test. Try again in a minute.")
	}
	return nil
}

func (p *Page) routePush(mux *http.ServeMux) {
	type where struct {
		Endpoint string `json:"endpoint"`
	}
	handle(p, mux, "POST /api/push", func(q where) (any, error) {
		s := p.store
		s.mu.Lock()
		defer s.mu.Unlock()
		have, err := s.pushKeys()
		if err != nil {
			return nil, err
		}
		key, err := pushKey(have.Key)
		if err != nil {
			return nil, err
		}
		state := map[string]any{"key": b64.EncodeToString(key.PublicKey().Bytes()), "on": false, "proven": false, "others": len(have.Devices)}
		if d := have.device(q.Endpoint); d != nil {
			state["on"], state["proven"], state["others"] = true, !d.Proven.IsZero(), len(have.Devices)-1
		}
		return state, nil
	})
	handle(p, mux, "POST /api/push/on", func(q struct {
		where
		Public string `json:"p256dh"`
		Auth   string `json:"auth"`
	}) (any, error) {
		return ok, p.store.Subscribe(q.Endpoint, q.Public, q.Auth)
	})
	handle(p, mux, "POST /api/push/off", func(q struct {
		where
		Others bool `json:"others"`
	}) (any, error) {
		return ok, p.store.Unsubscribe(q.Endpoint, q.Others)
	})
	handle(p, mux, "POST /api/push/test", func(q where) (any, error) { return ok, p.store.TryPush(q.Endpoint) })
	handle(p, mux, "POST /api/push/seen", func(q struct {
		Token  string `json:"token"`
		Opened bool   `json:"opened"`
	}) (any, error) {
		return ok, p.store.Seen(q.Token, q.Opened)
	})
}
