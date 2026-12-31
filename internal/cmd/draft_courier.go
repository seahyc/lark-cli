package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/drafts"
	"github.com/yjwong/lark-cli/internal/output"
)

// courierAsk is what drafts.courier_command reads on standard input.
type courierAsk struct {
	Do       string          `json:"do"` // describe or send
	App      string          `json:"app"`
	To       string          `json:"to,omitempty"` // describe: a place as a person names it, or its id
	Cc       string          `json:"cc,omitempty"` // of an email, like to: addresses with commas between
	Bcc      string          `json:"bcc,omitempty"`
	Subject  string          `json:"subject,omitempty"`
	ParentID string          `json:"parent_id,omitempty"`
	Outside  *drafts.Outside `json:"outside,omitempty"` // describe again, or send there
	Text     string          `json:"text,omitempty"`
	Files    []string        `json:"files,omitempty"` // paths, in order
	Key      string          `json:"key,omitempty"`   // the same for the same message
}

// exitRefused is how the command says that a message certainly did not go out.
const exitRefused = 3

const mailEvery = 45 * time.Second

var errRefused = errors.New("it was refused")

func courierRun(ask courierAsk, answer any) error {
	command := config.GetDrafts("courier_command")
	if command == "" {
		return errors.New("this machine has no courier for other apps (lark config set drafts.courier_command …)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	in, _ := json.Marshal(ask)
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	var said bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(in), &said
	raw, err := cmd.Output()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(said.String()), "\n")
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == exitRefused {
			return fmt.Errorf("%w: %s", errRefused, lines[len(lines)-1])
		}
		return fmt.Errorf("the courier failed: %s", lines[len(lines)-1])
	}
	return json.Unmarshal(raw, answer)
}

func describe(ask courierAsk) (*drafts.Described, error) {
	ask.Do = "describe"
	var d drafts.Described
	if err := courierRun(ask, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func inHome(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, rest)
	}
	return path
}

// courier does the owner's errands in other apps.
type courier struct {
	read  map[string]time.Time // emails, by draft: they are read less often
	owner *drafts.Owner
	done  string // a file with the approvals that were used, one per line
	added string // a file with the passkey changes heard of; see drafts.Owner.Newer
}

type courierWord struct {
	Rev       int           `json:"rev"`
	Said      []drafts.Said `json:"said,omitempty"`
	Unread    bool          `json:"unread,omitempty"`
	State     string        `json:"state,omitempty"`
	MessageID string        `json:"message_id,omitempty"`
	Note      string        `json:"note,omitempty"`
}

func (c *courier) tell(id, what string, word courierWord) error {
	var ok map[string]any
	return draftCall("POST", "/agent/errands/"+id+"/"+what, word, &ok)
}

func (c *courier) round() error {
	var e drafts.Errand
	if err := draftCall("GET", "/agent/errands?wait=20", nil, &e); err != nil {
		return err
	}
	keys, err := c.learn(e.Keys)
	if err != nil {
		return err // nothing is sent on passkeys that may have been removed
	}
	for _, d := range e.Send {
		d.Keys = keys
		c.send(d)
	}
	if len(e.Send) > 0 {
		return nil // the rest is read in the next round
	}
	for _, w := range e.Read {
		if w.Subject != "" && time.Since(c.read[w.ID]) < mailEvery {
			continue
		}
		word := courierWord{Unread: true}
		if at, err := describe(courierAsk{App: w.App, ParentID: w.ParentID, Outside: &w.Outside}); err == nil {
			word = courierWord{Said: at.Said, Unread: at.Unread}
			c.read[w.ID] = time.Now()
		}
		if err := c.tell(w.ID, "said", word); err != nil {
			log.Printf("%s: %v", w.ID, err)
		}
	}
	return nil
}

// learn keeps the owner's passkey changes on this machine, so that one removed
// stays removed.
func (c *courier) learn(offered []drafts.KeyChange) ([]drafts.KeyChange, error) {
	var kept []drafts.KeyChange
	raw, err := os.ReadFile(c.added)
	if err == nil {
		err = json.Unmarshal(raw, &kept)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", c.added, err)
	}
	now := c.owner.Newer(kept, offered)
	if next, _ := json.Marshal(now); len(now) > 0 && !bytes.Equal(next, raw) {
		if err := errors.Join(os.WriteFile(c.added+".new", next, 0o600), os.Rename(c.added+".new", c.added)); err != nil {
			return nil, err
		}
	}
	return now, nil
}

// send sends one approved message. The owner's signature is checked here, the
// place is looked at again, and an approval is used once, also if the service
// forgets that it was.
func (c *courier) send(d drafts.Delivery) {
	refuse := func(why string) {
		log.Printf("%s refused: %s", d.ID, why)
		c.tell(d.ID, "done", courierWord{Rev: d.Rev, State: drafts.Failed, Note: why})
	}
	if err := d.Verify(c.owner, time.Now()); err != nil {
		refuse("the approval could not be verified on this machine.")
		return
	}
	sum := sha256.Sum256([]byte(d.Proof.Statement))
	mark := hex.EncodeToString(sum[:])
	if used, err := os.ReadFile(c.done); err != nil && !errors.Is(err, os.ErrNotExist) || strings.Contains(string(used), mark) {
		log.Printf("%s: its approval was used before", d.ID)
		c.tell(d.ID, "done", courierWord{Rev: d.Rev, State: drafts.Unsure})
		return
	}
	at, err := describe(courierAsk{App: d.Payload.Outside.App, ParentID: d.Payload.ParentID, Outside: d.Payload.Outside})
	if err != nil || at.Unread {
		log.Printf("%s: the chat cannot be read now: %v", d.ID, err)
		time.Sleep(5 * time.Second)
		return // asked again, until it is too late
	}
	if !d.Payload.Outside.Same(at.Outside) {
		refuse("the account or the people who get it have changed since you approved it.")
		return
	}
	dir, err := os.MkdirTemp("", "courier-")
	if err != nil {
		log.Print(err)
		return
	}
	defer os.RemoveAll(dir)
	var files []string
	for i, image := range d.Images {
		var got struct{ Data []byte }
		if err := draftCall("GET", "/agent/images/"+image.SHA, nil, &got); err != nil {
			log.Printf("%s: %v", d.ID, err)
			return
		}
		if sum := sha256.Sum256(got.Data); hex.EncodeToString(sum[:]) != image.SHA {
			refuse("a file is not the approved one.")
			return
		}
		path := filepath.Join(dir, fmt.Sprint(i), filepath.Base("/"+image.Name))
		if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), os.WriteFile(path, got.Data, 0o600)); err != nil {
			log.Print(err)
			return
		}
		files = append(files, path)
	}
	var content struct{ Text string }
	if json.Unmarshal([]byte(d.Payload.Content), &content) != nil || content.Text == "" {
		refuse("it has no text.")
		return
	}
	if err := c.tell(d.ID, "claim", courierWord{Rev: d.Rev, Said: at.Said}); err != nil {
		log.Printf("%s: %v", d.ID, err)
		return
	}
	f, err := os.OpenFile(c.done, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = fmt.Fprintln(f, mark)
		err = errors.Join(err, f.Sync(), f.Close())
	}
	if err != nil {
		refuse("this machine could not note that it sends it.")
		return
	}
	word := courierWord{Rev: d.Rev, State: drafts.Sent}
	var sent struct {
		MessageID string `json:"message_id"`
	}
	err = courierRun(courierAsk{Do: "send", App: d.Payload.Outside.App, ParentID: d.Payload.ParentID, Outside: d.Payload.Outside, Text: content.Text, Files: files, Key: mark[:32]}, &sent)
	switch word.MessageID = sent.MessageID; {
	case errors.Is(err, errRefused):
		word.State, word.Note = drafts.Failed, err.Error()
	case err != nil:
		word.State = drafts.Unsure
	}
	log.Printf("%s %s %v", d.ID, word.State, err)
	for range 60 {
		if err = c.tell(d.ID, "done", word); err == nil {
			return
		}
		time.Sleep(5 * time.Second)
	}
	log.Printf("%s: the service was not told: %v", d.ID, err)
}

var draftCourierCmd = &cobra.Command{
	Use:   "courier",
	Short: "Send what the owner approved in other apps, from the machine that has the logins",
	Long: `Run on the machine that is signed in to the owner's other apps. It reads the conversations around his drafts
there, checks his passkey's signature itself, and sends exactly what he approved, once.

Settings: drafts.courier_command, which talks to the apps, and drafts.owner_file, a JSON file with "origin", "rp_id" and
"keys" as in the service's configuration. See "Message drafts" in USAGE.md.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		c := &courier{read: map[string]time.Time{}, owner: &drafts.Owner{}, done: filepath.Join(config.GetConfigDir(), "courier-sent"), added: filepath.Join(config.GetConfigDir(), "courier-keys.json")}
		raw, err := os.ReadFile(inHome(config.GetDrafts("owner_file")))
		if err == nil {
			err = json.Unmarshal(raw, c.owner)
		}
		if err != nil || len(c.owner.Keys) == 0 || config.GetDrafts("courier_command") == "" {
			output.Fatalf("CONFIG_ERROR", "drafts.courier_command and drafts.owner_file are needed: %v", err)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		log.Print("the courier is here")
		last := ""
		for ctx.Err() == nil {
			err := c.round()
			if err == nil {
				last = ""
				continue
			}
			if err.Error() != last {
				log.Print(err)
			}
			last = err.Error()
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	},
}

// draftOutside describes the place of a new draft in another app.
func draftOutside() *drafts.Described {
	if draftApp == "" {
		return nil
	}
	at, err := describe(courierAsk{App: draftApp, To: draftTo, Cc: draftCc, Bcc: draftBcc, Subject: draftSubject, ParentID: draftParent})
	if err != nil {
		output.Fatal("DRAFT_ERROR", err)
	}
	return at
}

// draftOutsideAgain describes the place of a draft that exists, or nil for Lark.
func draftOutsideAgain(id string) *drafts.Described {
	for _, d := range draftList().Drafts {
		if d.ID != id || d.Outside == nil {
			continue
		}
		at := d.Outside
		if at.Subject != "" { // of an email, also who gets it may change
			if draftSubject != "" {
				at.Subject = draftSubject
			}
			for list, given := range map[*[]string]string{&at.To: draftTo, &at.Cc: draftCc, &at.Bcc: draftBcc} {
				if given == "none" {
					*list = nil
				} else if given != "" {
					*list = []string{given}
				}
			}
		} else if draftTo+draftCc+draftBcc+draftSubject != "" {
			output.Fatalf("DRAFT_ERROR", "only an email can go to other people than before")
		}
		now, err := describe(courierAsk{App: at.App, ParentID: d.ReplyTo, Outside: at})
		if err != nil {
			output.Fatal("DRAFT_ERROR", err)
		}
		return now
	}
	return nil
}
