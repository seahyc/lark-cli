package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// linkState is the message-link resolver's on-disk cache. Everything in it can
// be rebuilt: a token always names the same message, an internal chat id never
// changes, and a remembered tab or port is checked before it is used.
type linkState struct {
	Tokens   map[string]linkTokenEntry   `json:"tokens,omitempty"`
	Chats    map[string]string           `json:"chats,omitempty"`    // open chat id (oc_) -> internal chat id
	Browsers map[string]linkBrowserEntry `json:"browsers,omitempty"` // browser key -> DevTools port and resolver tab
}

type linkTokenEntry struct {
	ChatID   string    `json:"chat_id"`
	Position string    `json:"position"`
	CreateMs string    `json:"create_ms,omitempty"`
	At       time.Time `json:"at"`
}

type linkBrowserEntry struct {
	Port     int    `json:"port,omitempty"`
	TargetID string `json:"target_id,omitempty"` // the Messenger tab lark opened and keeps for reuse
	// UsedAt is when a lookup last started or finished in this browser. "lark msg close-tab" reads it to
	// close the kept tab once lookups have gone quiet.
	UsedAt time.Time `json:"used_at,omitzero"`
}

const maxCachedLinkTokens = 2000

var linkTraceStart = time.Now()

// traceLink prints a timed resolver step on stderr when LARK_MSG_LINK_TRACE is set, for profiling.
func traceLink(format string, args ...any) {
	if os.Getenv("LARK_MSG_LINK_TRACE") != "" {
		fmt.Fprintf(os.Stderr, "lark: msg-link %6dms "+format+"\n", append([]any{time.Since(linkTraceStart).Milliseconds()}, args...)...)
	}
}

// linkStatePath is the cache file; LARK_MSG_LINK_CACHE overrides it.
func linkStatePath() string {
	if p := os.Getenv("LARK_MSG_LINK_CACHE"); p != "" {
		return p
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "lark-cli", "message-links.json")
}

func loadLinkState() *linkState {
	s := &linkState{}
	if p := linkStatePath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(b, s)
		}
	}
	if s.Tokens == nil {
		s.Tokens = map[string]linkTokenEntry{}
	}
	if s.Chats == nil {
		s.Chats = map[string]string{}
	}
	if s.Browsers == nil {
		s.Browsers = map[string]linkBrowserEntry{}
	}
	return s
}

// save writes the cache atomically. A cache that cannot be written only costs speed, so errors are ignored.
func (s *linkState) save() {
	p := linkStatePath()
	if p == "" {
		return
	}
	if len(s.Tokens) > maxCachedLinkTokens {
		keys := make([]string, 0, len(s.Tokens))
		for k := range s.Tokens {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return s.Tokens[keys[i]].At.Before(s.Tokens[keys[j]].At) })
		for _, k := range keys[:len(keys)-maxCachedLinkTokens] {
			delete(s.Tokens, k)
		}
	}
	b, err := json.Marshal(s)
	if err != nil || os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".message-links-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), p) != nil {
		_ = os.Remove(tmp.Name())
	}
}

// updateLinkState reloads the cache, applies fn and saves it, so concurrent runs lose as little as possible.
func updateLinkState(fn func(*linkState)) {
	s := loadLinkState()
	fn(s)
	s.save()
}
