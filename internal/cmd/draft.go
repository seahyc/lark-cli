package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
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
var draftCard bool
var draftImages []string
var draftBy, draftChanged, draftUntil string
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
	raw, isRaw := body.([]byte)
	if !isRaw {
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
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

// draftDue reads --by: a time today, or a date and time.
func draftDue() time.Time {
	if draftBy == "" {
		return time.Time{}
	}
	now := time.Now()
	if t, err := time.ParseInLocation("2006-01-02 15:04", now.Format("2006-01-02 ")+draftBy, time.Local); err == nil {
		return t
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, draftBy, time.Local); err == nil {
			return t
		}
	}
	output.Fatalf("DRAFT_ERROR", "--by takes 16:00 or 2026-01-31 16:00, not %q", draftBy)
	return time.Time{}
}

// uploadDraftImages gives the service the pictures and videos and names them in order.
func uploadDraftImages() []drafts.Image {
	give := func(path string) (kept drafts.Image) {
		raw, err := os.ReadFile(path)
		if err != nil {
			output.Fatal("FILE_ERROR", err)
		}
		if err := draftCall("POST", "/agent/images", raw, &kept); err != nil {
			output.Fatal("DRAFT_ERROR", fmt.Errorf("%s: %w", path, err))
		}
		kept.Name = filepath.Base(path)
		return kept
	}
	var out []drafts.Image
	for _, path := range draftImages {
		kept := give(path)
		if kept.Video {
			still, err := videoCover(path)
			if err != nil {
				output.Fatal("FILE_ERROR", err)
			}
			kept.Cover = give(still).SHA
			os.Remove(still)
		}
		out = append(out, kept)
	}
	return out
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
  lark draft add --to ou_xxx --image page.png --why "Shows the error." --text "This is what they see:\n{{image}}\nOK to fix?"
  lark draft add --to me --why "A test." --text "Hello"`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if err := api.CheckBotReply(draftTo, draftParent); err != nil {
			output.Fatal("DRAFT_ERROR", err)
		}
		text, images := draftMessage(), uploadDraftImages()
		draftFor(func(o drafts.Origin) (string, string, any) {
			return "POST", "/agent/drafts", drafts.Request{Origin: o, To: draftTo, ParentID: draftParent, Text: text, Card: draftCard, Why: draftWhy, Images: images, Due: draftDue()}
		})
	},
}

var draftReplaceCmd = &cobra.Command{
	Use:   "replace <draft id>",
	Short: "Write a new version of a draft, for example after feedback",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		text, images := draftMessage(), uploadDraftImages()
		draftFor(func(o drafts.Origin) (string, string, any) {
			return "POST", "/agent/drafts/" + args[0] + "/replace", drafts.Request{Origin: o, Text: text, Why: draftWhy, Images: images, Due: draftDue(), Changed: draftChanged}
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

var draftHoldCmd = &cobra.Command{
	Use:     "hold <draft id>",
	Short:   "Put a draft on hold until something has happened; only the owner can take it back",
	Example: `  lark draft hold d-xxx --until "the leavers are out and the fix is live"`,
	Args:    cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		draftFor(func(o drafts.Origin) (string, string, any) {
			return "POST", "/agent/drafts/" + args[0] + "/hold", drafts.Request{Origin: o, Until: draftUntil}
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

// Talk is what stands where the message would go: its thread, or the end of the chat.
func (l larkMessenger) Talk(chatID, parentID string) ([]drafts.Said, error) {
	kind, id := "chat", chatID
	var found []api.Message
	if parentID != "" {
		var resp struct {
			api.BaseResponse
			Data struct{ Items []api.Message }
		}
		if err := l.client.GetWithTenantToken("/im/v1/messages/"+parentID, &resp); err != nil {
			return nil, err
		}
		if err := resp.Err(); err != nil || len(resp.Data.Items) == 0 {
			return nil, errors.Join(err, errors.New("the message is not there"))
		}
		found = resp.Data.Items[:1]
		kind, id = "thread", found[0].ThreadID
	}
	if id != "" {
		var err error
		if found, _, _, err = l.client.ListMessages(kind, id, &api.ListMessagesOptions{SortType: "ByCreateTimeDesc", PageSize: 10}); err != nil {
			return nil, err
		}
	}
	said := []drafts.Said{}
	for _, m := range slices.Backward(found) {
		if m.Deleted || m.MsgType == "system" || m.Sender == nil {
			continue
		}
		ms, _ := strconv.ParseInt(m.CreateTime, 10, 64)
		text := []rune(strings.TrimSpace(mediaKey.ReplaceAllString(extractMessageText(m), "[$1]")))
		if len(text) > 600 {
			text = append(text[:600], '…')
		}
		said = append(said, drafts.Said{ID: m.MessageID, From: l.sender(m.Sender), Text: string(text), At: time.UnixMilli(ms)})
	}
	return said, nil
}

// mediaKey finds the key in a mark such as [image img_v3_…]: nobody reads it.
var mediaKey = regexp.MustCompile(`\[(\w+) (?:img|file)_[\w-]+\]`)

var senderNames sync.Map // open_id to name

func (l larkMessenger) sender(s *api.MessageSender) string {
	if s.ID == config.GetAppID() {
		return "" // the page knows what the bot is called
	}
	if s.SenderType == "app" {
		return "A bot"
	}
	if name, ok := senderNames.Load(s.ID); ok {
		return name.(string)
	}
	name, err := l.Person(s.ID)
	if err != nil {
		return "Someone"
	}
	senderNames.Store(s.ID, name)
	return name
}

func (l larkMessenger) Person(openID string) (string, error) {
	var resp struct {
		api.BaseResponse
		Data struct{ User struct{ Name string } }
	}
	if err := l.client.GetWithTenantToken("/contact/v3/users/"+openID+"?user_id_type=open_id", &resp); err != nil {
		return "", err
	}
	if err := resp.Err(); err != nil {
		return "", err
	}
	if resp.Data.User.Name == "" {
		return "", errors.New("Lark gives no name for them")
	}
	return resp.Data.User.Name, nil
}

func (l larkMessenger) Groups(name string) ([]string, error) {
	var ids []string
	for page := ""; ; {
		chats, more, next, err := l.client.SearchChats(&api.SearchChatsOptions{Query: name, PageSize: 100, PageToken: page})
		if err != nil {
			return nil, err
		}
		for _, c := range chats {
			if c.Name == name {
				ids = append(ids, c.ChatID)
			}
		}
		if page = next; !more || next == "" {
			return ids, nil
		}
	}
}

func (l larkMessenger) CreateGroup(g drafts.Group, key string) (string, error) {
	var resp api.CreateChatResponse
	body := api.CreateChatRequest{Name: g.Name, UserIDList: g.People, ChatMode: "group", ChatType: "private"}
	if err := l.client.PostWithTenantToken("/im/v1/chats?user_id_type=open_id&set_bot_manager=false&uuid="+key, body, &resp); err != nil {
		return "", err
	}
	if err := resp.Err(); err != nil {
		return "", err
	}
	if resp.Data == nil || resp.Data.ChatID == "" {
		return "", errors.New("Lark did not name the new group")
	}
	return resp.Data.ChatID, nil
}

func (l larkMessenger) Avatar(chatID, openID string) ([]byte, error) {
	link := ""
	if openID != "" {
		var resp struct {
			api.BaseResponse
			Data struct {
				User struct {
					Avatar struct {
						Small string `json:"avatar_240"`
					}
				}
			}
		}
		if err := l.client.GetWithTenantToken("/contact/v3/users/"+openID+"?user_id_type=open_id", &resp); err != nil {
			return nil, err
		}
		link = resp.Data.User.Avatar.Small
	} else {
		chat, err := l.client.GetChat(chatID, false)
		if err != nil {
			return nil, err
		}
		link = chat.Avatar
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".larksuitecdn.com") && !strings.HasSuffix(u.Hostname(), ".larksuite.com") && !strings.HasSuffix(u.Hostname(), ".feishucdn.com") {
		return nil, fmt.Errorf("no picture at Lark (%s)", u.Hostname())
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(link)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func (l larkMessenger) Upload(path string) (key string, err error) {
	for try := range 3 {
		time.Sleep(time.Duration(try) * 2 * time.Second)
		if key, err = l.client.UploadMessageImage(path); err == nil {
			break
		}
	}
	return key, err
}

func (l larkMessenger) UploadVideo(path string) (key string, err error) {
	for try := range 3 {
		time.Sleep(time.Duration(try) * 2 * time.Second)
		if key, err = l.client.UploadFile(path, "mp4", mp4DurationMs(path)); err == nil {
			break
		}
	}
	return key, err
}

func (larkMessenger) Build(text string, images []string) (string, string, error) {
	// The builders undo shell escapes; this text has none left, so a typed \n stays one.
	kept := strings.ReplaceAll(text, `\`, `\\`)
	msgType := effectiveTextMsgType("text", text, 0)
	if strings.Contains(text, "](") || len(images) > 0 {
		msgType = "post" // plain text messages would show the link's markup
	}
	if msgType == "text" {
		content, err := buildTextContent(kept)
		return msgType, content, err
	}
	content, err := buildMarkdownPostContentWithImages(kept, images)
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

func (l larkMessenger) Change(messageID, content string) error {
	if err := auth.EnsureValidTenantToken(); err != nil {
		return err
	}
	var resp api.BaseResponse
	if err := l.client.PatchWithTenantToken("/im/v1/messages/"+messageID, map[string]any{"content": content}, &resp); err != nil {
		return err
	}
	return resp.Err()
}

func init() {
	draftAddCmd.Flags().StringVar(&draftTo, "to", "", "Chat id (oc_…) of a group the bot is in; a person's open id (ou_…) for the private group of the owner, them and the bot, made on approval if there is none; or 'me' for the owner's own chat with the bot (required)")
	draftAddCmd.Flags().StringVar(&draftParent, "parent-id", "", "Message to reply to, in its thread")
	for _, c := range []*cobra.Command{draftAddCmd, draftReplaceCmd} {
		c.Flags().StringVar(&draftText, "text", "", "Message, as in `lark msg send`; - reads standard input (required)")
		c.MarkFlagRequired("text")
		c.Flags().StringVar(&draftBy, "by", "", "When it should be out, as 16:00 or 2026-01-31 16:00: the owner sees the earliest first. Only for a real deadline")
		c.Flags().StringArrayVar(&draftImages, "image", nil, "Picture or MP4 video to include (repeatable): at each {{image}} in the text, or at the end. A replacement without it keeps the pictures")
	}
	draftAddCmd.Flags().StringVar(&draftWhy, "why", "", "Why it is sent, for the owner: one or two sentences (required)")
	draftReplaceCmd.Flags().StringVar(&draftWhy, "why", "", "A new reason, if it changed")
	draftReplaceCmd.Flags().StringVar(&draftChanged, "changed", "", "One line on what is new, for the owner")
	draftAddCmd.Flags().BoolVar(&draftCard, "card", false, "Send it as a card, which the bot can change for two weeks (a plain message: less than a day). A replacement stays a card")
	draftAddCmd.MarkFlagRequired("to")
	draftAddCmd.MarkFlagRequired("why")
	draftHoldCmd.Flags().StringVar(&draftUntil, "until", "", "What must happen before it can go out, shown to the owner (required)")
	draftHoldCmd.MarkFlagRequired("until")
	draftListCmd.Flags().BoolVar(&draftAll, "all", false, "Every session on this machine")
	draftServeCmd.Flags().StringVar(&draftServeConfig, "config", "", "Service configuration, JSON (required)")
	draftServeCmd.Flags().StringVar(&draftServeState, "state", "", "File that keeps the drafts (required)")
	draftServeCmd.MarkFlagRequired("config")
	draftServeCmd.MarkFlagRequired("state")
	draftCmd.AddCommand(draftAddCmd, draftReplaceCmd, draftWithdrawCmd, draftHoldCmd, draftListCmd, draftShowCmd, draftServeCmd)
}
