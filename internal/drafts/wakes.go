package drafts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

// With wakes configured, an event goes to the queue its session's machine reads
// anyway (Switchboard's wakes), and not to GET /agent/events. It stays here
// until that machine says it told the session, so nothing is lost on the way.

// Wakes is where events are posted. The machine's name in the queue is its
// client prefix without the colon.
type Wakes struct {
	URL       string `json:"url"`
	TokenFile string `json:"token_file"` // beside the configuration when it is only a name
}

const (
	wakePoll = 3 * time.Second
	wakeSlow = 30 * time.Second // once nobody took it for a while
)

var errNoWake = errors.New("the queue does not know it")

type wake struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Event
}

// wakeID names an event for good, so that posting it again after a crash is harmless.
func (e Event) wakeID() string { return fmt.Sprintf("draft-%s-%d", e.DraftID, e.Seq) }

func (s *Store) target(origin string) string {
	for _, c := range s.cfg.Clients {
		if strings.HasPrefix(origin, c.Prefix) && !c.fetches() {
			return strings.TrimSuffix(c.Prefix, ":")
		}
	}
	return ""
}

func (s *Store) wakeCall(ctx context.Context, method, path string, body, out any) error {
	token, err := os.ReadFile(s.cfg.Wakes.TokenFile)
	if err != nil {
		return err
	}
	var in io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(raw)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(s.cfg.Wakes.URL, "/")+path, in)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	r.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound && method == http.MethodGet:
		return errNoWake
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("the queue answered HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// passOn posts what is new, and asks what became of the rest. It reports
// whether something is still on its way.
func (s *Store) passOn(ctx context.Context) (left bool, err error) {
	s.mu.Lock()
	events := slices.Clone(s.data.Events)
	s.mu.Unlock()
	for _, e := range events {
		target := s.target(e.Origin)
		if target == "" {
			continue
		}
		left = true
		if e.Posted.IsZero() {
			var got struct{ Seq int64 }
			if err = s.wakeCall(ctx, http.MethodPost, "/wakes/"+url.PathEscape(target), wake{e.wakeID(), "draft.outcome", e}, &got); err != nil {
				return left, err // in order: the next ones wait for it
			}
			if err = s.posted(e.Seq); err != nil {
				return left, err
			}
			continue
		}
		var got struct {
			State  string
			Result struct{ Delivered bool }
		}
		q := url.Values{"target": {target}, "id": {e.wakeID()}}
		switch err := s.wakeCall(ctx, http.MethodGet, "/wakes/result?"+q.Encode(), nil, &got); {
		case errors.Is(err, errNoWake):
			log.Printf("%s: the queue lost its %s; posting it again", e.DraftID, e.State)
			if err := s.unpost(e.Seq); err != nil {
				return left, err
			}
		case err != nil:
			return left, err
		case got.State == "done" && got.Result.Delivered:
			if err := s.Taken("", e.Seq); err != nil {
				return left, err
			}
		case got.State == "done":
			log.Printf("%s: its session was not told it is %s", e.DraftID, e.State)
			if err := s.drop(e.Seq); err != nil {
				return left, err
			}
		}
	}
	return left, nil
}

func (s *Store) posted(seq int64) error { return s.stampEvent(seq, s.now()) }
func (s *Store) unpost(seq int64) error { return s.stampEvent(seq, time.Time{}) }

func (s *Store) stampEvent(seq int64, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Events {
		if s.data.Events[i].Seq == seq {
			s.data.Events[i].Posted = at
		}
	}
	return s.save()
}

// drop forgets an event nobody could be told of; the page goes on saying so.
func (s *Store) drop(seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Events = slices.DeleteFunc(s.data.Events, func(e Event) bool { return e.Seq == seq })
	return s.save()
}

// PassOn runs until ctx ends.
func (s *Store) PassOn(ctx context.Context) {
	said := ""
	since := s.now()
	for ctx.Err() == nil {
		s.mu.Lock()
		fresh := s.fresh
		s.mu.Unlock()
		left, err := s.passOn(ctx)
		if err != nil && err.Error() != said && ctx.Err() == nil {
			log.Printf("wakes: %v", err)
		}
		if said = ""; err != nil {
			said = err.Error()
		}
		wait := time.Hour
		if left {
			if wait = wakePoll; s.now().Sub(since) > 5*time.Minute {
				wait = wakeSlow
			}
		} else {
			since = s.now()
		}
		select {
		case <-ctx.Done():
		case <-fresh:
			since = s.now()
		case <-time.After(wait):
		}
	}
}
