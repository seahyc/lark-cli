package drafts

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Client is a machine that may write drafts.
type Client struct {
	Name        string `json:"name"`          // shown to the owner
	Prefix      string `json:"prefix"`        // its sessions' ids start with this
	TokenSHA256 string `json:"token_sha256"`  // hex
	Bot         bool   `json:"bot,omitempty"` // the bot's own proposals, not sessions; see claims.go
	// Only names the one thing this credential may do; it can do nothing else. See recipients.go.
	Only string `json:"only,omitempty"`
	// NoAnswers stops this credential recording what the owner typed as an answer, for a
	// machine that may file messages and questions but whose word on them does not count.
	NoAnswers bool `json:"no_answers,omitempty"`
}

// Config is written by the administrator and only read here.
type Config struct {
	Origin     string   `json:"origin"`      // the page's https origin
	RPID       string   `json:"rp_id"`       // the host name the passkeys were made for: the origin's, or a parent of it
	OwnerChat  string   `json:"owner_chat"`  // the owner's direct chat with the bot
	OwnerID    string   `json:"owner_id"`    // the owner's open_id, for private groups with one person
	OwnerName  string   `json:"owner_name"`  // as those groups' names end: "<person> & <owner>"
	SenderName string   `json:"sender_name"` // what the bot is called
	Web        string   `json:"web"`         // address of the page
	Agent      string   `json:"agent"`       // address of the agent door
	Keys       []Key    `json:"keys"`
	Clients    []Client `json:"clients"`
	Wakes      *Wakes   `json:"wakes,omitempty"` // where outcomes go, instead of GET /agent/events
	Move       *Address `json:"move,omitempty"`  // where the page is to move; see move.go
	// Lead is the session that is also told when a decision is stuck; empty for none.
	Lead string `json:"lead,omitempty"`
	// VaultLinks are the only addresses a reported vault request may link to; any https one when empty.
	VaultLinks []string `json:"vault_links,omitempty"`
}

func ReadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Wakes != nil && c.Wakes.TokenFile != "" && !filepath.IsAbs(c.Wakes.TokenFile) {
		c.Wakes.TokenFile = filepath.Join(filepath.Dir(path), c.Wakes.TokenFile)
	}
	return &c, c.check()
}

func (a Address) check() error {
	u, err := url.Parse(a.Origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || a.Origin != "https://"+u.Host {
		return fmt.Errorf("origin must be an https origin")
	}
	if host := u.Hostname(); host != a.RPID && !strings.HasSuffix(host, "."+a.RPID) || !strings.Contains(a.RPID, ".") {
		return fmt.Errorf("rp_id must be the origin's host name or a parent of it")
	}
	return nil
}

func (c *Config) check() error {
	if err := (Address{c.Origin, c.RPID}).check(); err != nil {
		return err
	}
	if c.Move != nil {
		if err := c.Move.check(); err != nil {
			return fmt.Errorf("move: %w", err)
		}
		if host(c.Move.Origin) == host(c.Origin) {
			return fmt.Errorf("move: the new origin must be another host")
		}
	}
	if !chatID.MatchString(c.OwnerChat) || c.SenderName == "" || c.Web == "" || c.Agent == "" {
		return fmt.Errorf("owner_chat, sender_name, web and agent are required")
	}
	if c.Wakes != nil && (c.Wakes.URL == "" || c.Wakes.TokenFile == "") {
		return fmt.Errorf("wakes needs a url and a token_file")
	}
	if len(c.Keys) == 0 || len(c.Clients) == 0 {
		return fmt.Errorf("at least one passkey and one client are required")
	}
	for _, k := range c.Keys {
		if _, err := k.public(); err != nil {
			return err
		}
	}
	for i, a := range c.Clients {
		if a.Name == "" || a.Prefix == "" || len(a.TokenSHA256) != 64 {
			return fmt.Errorf("client %d needs a name, a prefix and a token_sha256", i)
		}
		if a.Only != "" && (a.Only != recipientsOnly || a.Bot) {
			return fmt.Errorf("client %d: only can be %q, without bot", i, recipientsOnly)
		}
		for _, b := range c.Clients[:i] {
			if strings.HasPrefix(a.Prefix, b.Prefix) || strings.HasPrefix(b.Prefix, a.Prefix) {
				return fmt.Errorf("clients %s and %s have overlapping prefixes", a.Name, b.Name)
			}
		}
	}
	return nil
}
