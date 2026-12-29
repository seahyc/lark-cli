package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/grouppic"
	"github.com/yjwong/lark-cli/internal/output"
)

// A private group of three (the owner, the bot and one colleague) shows the
// colleague's and the owner's profile pictures, with a gentle S between them.

// pictureLark is what group pictures need from Lark.
type pictureLark interface {
	// Person is a colleague's name and profile picture; no picture is nil.
	Person(openID string) (name string, picture []byte, err error)
	// Upload keeps a picture for use as a group's and returns its image_key.
	Upload(png []byte) (string, error)
	// Chats lists the groups the bot is in.
	Chats() ([]string, error)
	Chat(chatID string) (*api.ChatDetail, error)
	// Members are a group's people; Lark leaves the bots out.
	Members(chatID string) ([]api.ChatMember, error)
	SetAvatar(chatID, imageKey string) error
}

// threesomePicture draws the picture of the group of this colleague and the owner.
func threesomePicture(l pictureLark, colleague, owner string) ([]byte, error) {
	var people [2]grouppic.Person
	for i, id := range []string{colleague, owner} {
		name, picture, err := l.Person(id)
		if err != nil {
			return nil, fmt.Errorf("who %s is could not be read: %w", id, err)
		}
		people[i] = grouppic.Person{Name: name, Picture: picture}
	}
	return grouppic.Compose(people[0], people[1])
}

func threesomeKey(l pictureLark, colleague, owner string) (string, error) {
	raw, err := threesomePicture(l, colleague, owner)
	if err != nil {
		return "", err
	}
	return l.Upload(raw)
}

// colleagueOf returns the other person when these members, and the bot that
// makes the group, are exactly a group of three.
func colleagueOf(members []string, owner string) (string, bool) {
	ids := slices.Compact(slices.Sorted(slices.Values(members)))
	if owner == "" || len(ids) != 2 || !slices.Contains(ids, owner) {
		return "", false
	}
	other := ids[0]
	if other == owner {
		other = ids[1]
	}
	return other, strings.HasPrefix(other, "ou_")
}

// createWithPicture makes a group with the picture, and without it when the
// picture cannot be made or Lark will not take it: the group matters more.
// create must carry an idempotency key, so that the second try cannot make a
// second group.
func createWithPicture(key func() (string, error), create func(avatar string) (string, error), logf func(string, ...any)) (string, error) {
	avatar, err := key()
	if err != nil {
		logf("group picture: not set, the group is made without it: %v", err)
		return create("")
	}
	id, err := create(avatar)
	if err != nil && avatar != "" {
		logf("group picture: Lark did not make the group with it, trying without: %v", err)
		return create("")
	}
	return id, err
}

// defaultAvatar reports whether a group still shows the picture Lark gave it.
func defaultAvatar(link string) bool {
	u, err := url.Parse(link)
	return err == nil && strings.Contains(u.Path, "/default-avatar_")
}

type chatPicture struct {
	ChatID    string `json:"chat_id"`
	Name      string `json:"name,omitempty"`
	Colleague string `json:"colleague,omitempty"`
	Action    string `json:"action"` // would_set, set, skipped, failed
	Why       string `json:"why,omitempty"`
}

// errNotThree marks a group that is not the owner, the bot and one colleague.
var errNotThree = errors.New("not a group of exactly three")

// planChatPicture says whether a chat is a group of three and may get the
// picture. It changes nothing. force replaces a picture someone chose.
func planChatPicture(l pictureLark, chatID, owner string, force bool) (chatPicture, string, error) {
	p := chatPicture{ChatID: chatID, Action: "skipped"}
	chat, err := l.Chat(chatID)
	if err != nil {
		return p, "", err
	}
	p.Name = chat.Name
	if chat.ChatMode == "p2p" || chat.ChatType != "private" || chat.External || int(chat.UserCount) != 2 || int(chat.BotCount) != 1 {
		p.Why = fmt.Sprintf("%v: %d people, %d bots", errNotThree, chat.UserCount, chat.BotCount)
		if chat.ChatType != "private" || chat.External {
			p.Why = "not a private group inside the company"
		}
		return p, "", nil
	}
	members, err := l.Members(chatID)
	if err != nil {
		return p, "", err
	}
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.MemberID
	}
	colleague, ok := colleagueOf(ids, owner)
	if !ok {
		p.Why = errNotThree.Error() + " with the owner in it"
		return p, "", nil
	}
	for _, m := range members {
		if m.MemberID == colleague {
			p.Colleague = m.Name
		}
	}
	switch {
	case force:
	case chat.Avatar == "":
		p.Why = "Lark does not say what its picture is"
		return p, "", nil
	case !defaultAvatar(chat.Avatar):
		p.Why = "someone already set its picture"
		return p, "", nil
	}
	p.Action = "would_set"
	return p, colleague, nil
}

// setChatPicture plans, and with apply sets, the picture of one chat: given, or
// without one, the two profile pictures.
func setChatPicture(l pictureLark, chatID, owner string, apply, force bool, given []byte) chatPicture {
	p, colleague, err := planChatPicture(l, chatID, owner, force)
	if err == nil && apply && p.Action == "would_set" {
		var key string
		if given != nil {
			key, err = l.Upload(given)
		} else {
			key, err = threesomeKey(l, colleague, owner)
		}
		if err == nil {
			if err = l.SetAvatar(chatID, key); err == nil {
				p.Action = "set"
			}
		}
	}
	if err != nil {
		p.Action, p.Why = "failed", err.Error()
	}
	return p
}

type apiPictureLark struct{ client *api.Client }

func (a apiPictureLark) Person(openID string) (string, []byte, error) {
	var resp struct {
		api.BaseResponse
		Data struct {
			User struct {
				Name   string
				Avatar struct {
					Large string `json:"avatar_640"`
				}
			}
		}
	}
	if err := a.client.GetWithTenantToken("/contact/v3/users/"+url.PathEscape(openID)+"?user_id_type=open_id", &resp); err != nil {
		return "", nil, err
	}
	if err := resp.Err(); err != nil {
		return "", nil, err
	}
	name, link := resp.Data.User.Name, resp.Data.User.Avatar.Large
	if name == "" {
		return "", nil, errors.New("Lark gives no name for them")
	}
	if link == "" || defaultAvatar(link) {
		return name, nil, nil
	}
	picture, err := fetchLarkPicture(link, 10<<20)
	if err != nil {
		return "", nil, fmt.Errorf("their picture could not be fetched: %w", err)
	}
	return name, picture, nil
}

// fetchLarkPicture downloads a picture from Lark's own servers and nowhere else.
func fetchLarkPicture(link string, limit int64) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".larksuitecdn.com") && !strings.HasSuffix(u.Hostname(), ".larksuite.com") && !strings.HasSuffix(u.Hostname(), ".feishucdn.com") {
		return nil, fmt.Errorf("no picture at Lark (%s)", u.Hostname())
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(link)
	if err != nil {
		return nil, errors.New("the download failed") // the link stays out of logs
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func (a apiPictureLark) Upload(png []byte) (string, error) { return a.client.UploadAvatarImage(png) }

func (a apiPictureLark) Chats() ([]string, error) {
	var ids []string
	for page := ""; ; {
		var resp struct {
			api.BaseResponse
			Data struct {
				Items     []api.Chat `json:"items"`
				PageToken string     `json:"page_token"`
				HasMore   bool       `json:"has_more"`
			}
		}
		if err := a.client.GetWithTenantToken("/im/v1/chats?page_size=100&page_token="+url.QueryEscape(page), &resp); err != nil {
			return nil, err
		}
		if err := resp.Err(); err != nil {
			return nil, err
		}
		for _, c := range resp.Data.Items {
			ids = append(ids, c.ChatID)
		}
		if page = resp.Data.PageToken; !resp.Data.HasMore || page == "" {
			return ids, nil
		}
	}
}

func (a apiPictureLark) Chat(chatID string) (*api.ChatDetail, error) {
	chat, err := a.client.GetChat(chatID, false)
	if err == nil && chat == nil {
		err = errors.New("Lark says nothing about that chat")
	}
	return chat, err
}

func (a apiPictureLark) Members(chatID string) ([]api.ChatMember, error) {
	members, _, _, err := a.client.ListChatMembers(chatID, 20, "", false)
	return members, err
}

func (a apiPictureLark) SetAvatar(chatID, imageKey string) error {
	return a.client.UpdateChat(chatID, &api.UpdateChatRequest{Avatar: imageKey}, false)
}

var (
	chatPictureAll, chatPictureApply, chatPictureForce bool
	chatPicturePreview, chatPictureImage               string
)

var chatPictureCmd = &cobra.Command{
	Use:   "picture [chat-id]",
	Short: "Set the picture of a private group of three (you, the bot, one colleague)",
	Long: `Set the picture of a private group of exactly you, the bot and one colleague:
their profile picture on the left, yours on the right.

Nothing changes without --apply. Always acts as the bot; "you" are the signed-in
user. A group whose picture someone already set is left alone (--force replaces
it, for one chat). Lark posts "<bot> updated the group photo." in each chat that
is changed.

Examples:
  lark chat picture oc_…                        # what would happen
  lark chat picture oc_… --preview /tmp/a.png   # draw it to a file, change nothing
  lark chat picture oc_… --apply
  lark chat picture oc_… --image drawn.png --apply   # a picture you made (PNG or JPEG)
  lark chat picture --all                       # every group of three, dry run
  lark chat picture --all --apply`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		if chatPictureAll == (len(args) == 1) {
			output.Fatalf("VALIDATION_ERROR", "give one chat id, or --all")
		}
		if chatPictureAll && (chatPictureForce || chatPicturePreview != "" || chatPictureImage != "") {
			output.Fatalf("VALIDATION_ERROR", "--force, --preview and --image work on one chat only")
		}
		var given []byte
		if chatPictureImage != "" {
			var err error
			if given, err = os.ReadFile(chatPictureImage); err != nil {
				output.Fatal("VALIDATION_ERROR", err)
			}
		}
		client := api.NewClient()
		me, err := client.GetCurrentUser()
		if err != nil {
			output.Fatal("AUTH_ERROR", fmt.Errorf("who you are could not be read (lark auth login): %w", err))
		}
		l := apiPictureLark{client}
		if chatPicturePreview != "" {
			p, colleague, err := planChatPicture(l, args[0], me.OpenID, true)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			if colleague == "" {
				output.Fatalf("VALIDATION_ERROR", "%s", p.Why)
			}
			raw, err := threesomePicture(l, colleague, me.OpenID)
			if err == nil {
				err = os.WriteFile(chatPicturePreview, raw, 0o600)
			}
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			output.JSON(map[string]any{"preview": chatPicturePreview, "name": p.Name, "changed": false})
			return
		}
		if !chatPictureAll {
			output.JSON(setChatPicture(l, args[0], me.OpenID, chatPictureApply, chatPictureForce, given))
			return
		}
		ids, err := l.Chats()
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		results, others := []chatPicture{}, 0
		for _, id := range ids {
			p := setChatPicture(l, id, me.OpenID, chatPictureApply, false, nil)
			if p.Action == "skipped" && p.Colleague == "" && !strings.Contains(p.Name, " & ") {
				others++ // ordinary groups would bury the ones that matter
				continue
			}
			results = append(results, p)
		}
		output.JSON(map[string]any{"applied": chatPictureApply, "chats": results, "other_groups": others})
	},
}

func init() {
	chatPictureCmd.Flags().BoolVar(&chatPictureAll, "all", false, "Every group of three the bot is in")
	chatPictureCmd.Flags().BoolVar(&chatPictureApply, "apply", false, "Change the pictures (default: only say what would change)")
	chatPictureCmd.Flags().BoolVar(&chatPictureForce, "force", false, "Replace a picture someone set (one chat)")
	chatPictureCmd.Flags().StringVar(&chatPicturePreview, "preview", "", "Draw the picture to this PNG file and change nothing (one chat)")
	chatPictureCmd.Flags().StringVar(&chatPictureImage, "image", "", "Set this PNG or JPEG instead of the two profile pictures (one chat)")
	chatCmd.AddCommand(chatPictureCmd)
}
