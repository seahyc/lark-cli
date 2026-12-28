package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/auth"
	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/drafts"
	"github.com/yjwong/lark-cli/internal/output"
)

var draftCmd = &cobra.Command{
	Use:   "draft",
	Short: "Messages that wait for their owner's approval",
	Long: `Write a message as the bot and leave it for the owner to approve on a web page.

The owner sees the chat, its members, the exact message and why it is sent. He
approves with a passkey, edits it, rejects it, or asks for changes. The service
sends exactly what he approved, and the session that wrote the draft hears the
outcome. No command here can approve a draft.

Settings (lark config set): drafts.url, drafts.token_file and
drafts.origin_command, a command that prints this session as JSON
{"id", "title", "url"}. See "Message drafts" in USAGE.md.`,
}

var draftTo, draftParent, draftText, draftWhy string
var draftAll bool

// draftOrigin asks the configured command which session this is.
func draftOrigin() (drafts.Origin, error) {
	var o drafts.Origin
	command := config.GetDrafts("origin_command")
	if command == "" {
		return o, errors.New("drafts.origin_command is not set (lark config set drafts.origin_command …)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return o, fmt.Errorf("drafts.origin_command failed: %w", err)
	}
	if json.Unmarshal(raw, &o) != nil || o.ID == "" {
		return o, errors.New("drafts.origin_command did not name this session")
	}
	return o, nil
}

func draftCall(method, path string, body, result any) error {
	base, tokenFile := strings.TrimSuffix(config.GetDrafts("url"), "/"), config.GetDrafts("token_file")
	if base == "" || tokenFile == "" {
		return errors.New("drafts.url and drafts.token_file are not set (lark config set drafts.url …)")
	}
	if rest, ok := strings.CutPrefix(tokenFile, "~/"); ok {
		home, _ := os.UserHomeDir()
		tokenFile = filepath.Join(home, rest)
	}
	token, err := os.ReadFile(tokenFile)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, base+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		return fmt.Errorf("the draft service cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	raw, err = io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		if json.Unmarshal(raw, &e) != nil || e.Error == "" {
			e.Error = fmt.Sprintf("the draft service answered HTTP %d", resp.StatusCode)
		}
		return errors.New(e.Error)
	}
	return json.Unmarshal(raw, result)
}

// draftMessage is the text as it will be sent, with mentions resolved.
func draftMessage() string {
	text := draftText
	if text == "-" {
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			output.Fatal("FILE_ERROR", err)
		}
		text = strings.TrimRight(string(raw), "\n")
	} else {
		text = unescapeString(text)
	}
	if strings.Contains(text, "@{") {
		client := api.NewClient()
		text = resolveMessageMentions(newAPIRecipientDirectory(client, config.GetAppID()), text)
	}
	return text
}

func draftFor(change func(o drafts.Origin) (method, path string, body any)) {
	o, err := draftOrigin()
	if err != nil {
		output.Fatal("DRAFT_ERROR", err)
	}
	method, path, body := change(o)
	var got drafts.Brief
	if err := draftCall(method, path, body, &got); err != nil {
		output.Fatal("DRAFT_ERROR", err)
	}
	output.JSON(got)
}

var draftAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Leave a message for approval",
	Example: `  lark draft add --to oc_xxx --why "They asked when the job moves." --text "It moves on **Thursday**."
  lark draft add --to oc_xxx --parent-id om_xxx --why "Answers their question." --text - < reply.md
  lark draft add --to me --why "A test." --text "Hello"`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if err := api.CheckBotReply(draftTo, draftParent); err != nil {
			output.Fatal("DRAFT_ERROR", err)
		}
		text := draftMessage()
		draftFor(func(o drafts.Origin) (string, string, any) {
			return "POST", "/agent/drafts", drafts.Request{Origin: o, To: draftTo, ParentID: draftParent, Text: text, Why: draftWhy}
		})
	},
}

var draftReplaceCmd = &cobra.Command{
	Use:   "replace <draft id>",
	Short: "Write a new version of a draft, for example after feedback",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		text := draftMessage()
		draftFor(func(o drafts.Origin) (string, string, any) {
			return "POST", "/agent/drafts/" + args[0] + "/replace", drafts.Request{Origin: o, Text: text, Why: draftWhy}
		})
	},
}

var draftWithdrawCmd = &cobra.Command{
	Use:   "withdraw <draft id>",
	Short: "Take a draft back before it is decided",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		draftFor(func(o drafts.Origin) (string, string, any) {
			return "POST", "/agent/drafts/" + args[0] + "/withdraw", drafts.Request{Origin: o}
		})
	},
}

func draftList() (list struct {
	Drafts []drafts.Brief `json:"drafts"`
	Page   string         `json:"page"`
}) {
	if err := draftCall("GET", "/agent/drafts", nil, &list); err != nil {
		output.Fatal("DRAFT_ERROR", err)
	}
	return list
}

var draftListCmd = &cobra.Command{
	Use:   "list",
	Short: "This session's drafts (--all: every session on this machine)",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		list := draftList()
		if !draftAll {
			o, err := draftOrigin()
			if err != nil {
				output.Fatal("DRAFT_ERROR", err)
			}
			mine := []drafts.Brief{}
			for _, d := range list.Drafts {
				if d.Origin == o.ID {
					mine = append(mine, d)
				}
			}
			list.Drafts = mine
		}
		output.JSON(list)
	},
}

var draftShowCmd = &cobra.Command{
	Use:   "show <draft id>",
	Short: "One draft: its state, text, feedback and message id",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		for _, d := range draftList().Drafts {
			if d.ID == args[0] {
				output.JSON(d)
				return
			}
		}
		output.Fatalf("DRAFT_ERROR", "this machine has no draft %s", args[0])
	},
}

var draftServeConfig, draftServeState string

var draftServeCmd = &cobra.Command{
	Use:   "serve",
	Short: "Run the approval page and the service behind it",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		cfg, err := drafts.ReadConfig(draftServeConfig)
		if err != nil {
			output.Fatal("CONFIG_ERROR", err)
		}
		store, err := drafts.Open(draftServeState, cfg, larkMessenger{api.NewClient()})
		if err != nil {
			output.Fatal("FILE_ERROR", err)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := drafts.Serve(ctx, store); err != nil {
			output.Fatal("DRAFT_ERROR", err)
		}
	},
}

// larkMessenger is the bot's side of Lark for the draft service.
type larkMessenger struct{ client *api.Client }

func (larkMessenger) AppID() string { return config.GetAppID() }

func (l larkMessenger) Place(chatID string) (drafts.Place, map[string]string, error) {
	chat, err := l.client.GetChat(chatID, false)
	if err != nil {
		return drafts.Place{}, nil, err
	}
	place := drafts.Place{ID: chatID, Name: chat.Name, Members: int(chat.UserCount), External: chat.External, Direct: chat.ChatMode == "p2p"}
	names := map[string]string{}
	for page := ""; !place.Direct; {
		members, more, next, err := l.client.ListChatMembers(chatID, 100, page, false)
		if err != nil {
			return drafts.Place{}, nil, err
		}
		for _, m := range members {
			names[m.MemberID] = m.Name
			place.People = append(place.People, m.Name)
		}
		if page = next; !more || next == "" {
			break
		}
	}
	if place.Name == "" {
		place.Name = "Unnamed group"
	}
	place.Members = max(place.Members, len(place.People))
	return place, names, nil
}

func (l larkMessenger) Quote(messageID string) (string, string, string, error) {
	var resp struct {
		api.BaseResponse
		Data struct{ Items []api.Message }
	}
	if err := l.client.GetWithTenantToken("/im/v1/messages/"+messageID, &resp); err != nil {
		return "", "", "", err
	}
	if err := resp.Err(); err != nil {
		return "", "", "", err
	}
	if len(resp.Data.Items) == 0 || resp.Data.Items[0].Deleted {
		return "", "", "", errors.New("it is not there any more")
	}
	m := resp.Data.Items[0]
	sender := ""
	if m.Sender != nil {
		sender = m.Sender.ID
	}
	return m.ChatID, sender, extractMessageText(m), nil
}

func (larkMessenger) Build(text string) (string, string, error) {
	// The builders undo shell escapes; this text has none left, so a typed \n stays one.
	kept := strings.ReplaceAll(text, `\`, `\\`)
	msgType := effectiveTextMsgType("text", text, 0)
	if strings.Contains(text, "](") {
		msgType = "post" // plain text messages would show the link's markup
	}
	if msgType == "text" {
		content, err := buildTextContent(kept)
		return msgType, content, err
	}
	content, err := buildMarkdownPostContent(kept)
	return msgType, content, err
}

func (l larkMessenger) Send(p drafts.Payload, key string) (drafts.SentMessage, error) {
	if err := auth.EnsureValidTenantToken(); err != nil {
		return drafts.SentMessage{}, err // nothing was sent
	}
	path := "/im/v1/messages?receive_id_type=chat_id"
	body := map[string]any{"msg_type": p.MsgType, "content": p.Content, "uuid": key}
	if p.ParentID != "" {
		path = "/im/v1/messages/" + p.ParentID + "/reply"
		body["reply_in_thread"] = true
	} else {
		body["receive_id"] = p.ChatID
	}
	var err error
	for try := range 3 { // Lark drops a repeat with the same uuid
		time.Sleep(time.Duration(try) * 2 * time.Second)
		var resp api.SendMessageResponse
		if err = l.client.PostWithTenantToken(path, body, &resp); err != nil {
			continue
		}
		if err = resp.Err(); err != nil {
			return drafts.SentMessage{}, err
		}
		return drafts.SentMessage{MessageID: resp.Data.MessageID, RootID: resp.Data.RootID}, nil
	}
	return drafts.SentMessage{}, fmt.Errorf("%w: %v", drafts.ErrUnsure, err)
}

func (l larkMessenger) Recall(messageID string) error { return l.client.RecallMessage(messageID) }

func init() {
	draftAddCmd.Flags().StringVar(&draftTo, "to", "", "Chat id (oc_…) of a group the bot is in, or 'me' for the owner's own chat with the bot (required)")
	draftAddCmd.Flags().StringVar(&draftParent, "parent-id", "", "Message to reply to, in its thread")
	for _, c := range []*cobra.Command{draftAddCmd, draftReplaceCmd} {
		c.Flags().StringVar(&draftText, "text", "", "Message, as in `lark msg send`; - reads standard input (required)")
		c.MarkFlagRequired("text")
	}
	draftAddCmd.Flags().StringVar(&draftWhy, "why", "", "Why it is sent, for the owner: one or two sentences (required)")
	draftReplaceCmd.Flags().StringVar(&draftWhy, "why", "", "A new reason, if it changed")
	draftAddCmd.MarkFlagRequired("to")
	draftAddCmd.MarkFlagRequired("why")
	draftListCmd.Flags().BoolVar(&draftAll, "all", false, "Every session on this machine")
	draftServeCmd.Flags().StringVar(&draftServeConfig, "config", "", "Service configuration, JSON (required)")
	draftServeCmd.Flags().StringVar(&draftServeState, "state", "", "File that keeps the drafts (required)")
	draftServeCmd.MarkFlagRequired("config")
	draftServeCmd.MarkFlagRequired("state")
	draftCmd.AddCommand(draftAddCmd, draftReplaceCmd, draftWithdrawCmd, draftListCmd, draftShowCmd, draftServeCmd)
}
