package cmd

import (
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/output"
)

// resolveDMChatID returns a membership-verified P2P chat_id for the user,
// consulting the local person->chat_id cache first (cheap, works for inactive
// DMs) before falling back to the recent-activity search scan.
//
// A cached entry written before verification existed is checked on first use; one
// that turns out to point at a different chat is dropped and re-resolved. An
// unverifiable chat_id is never returned — callers read history through it and
// send replies to it, so a wrong answer means talking to the wrong person.
func resolveDMChatID(client *api.Client, openID, name string) string {
	cache := config.LoadDMCache()
	if cid := cache.GetByOpenID(openID); cid != "" {
		if cache.IsVerified(openID) {
			return cid
		}
		if verifyP2PChat(client, cid, openID) {
			_ = config.RememberVerifiedDMChat(openID, name, cid)
			return cid
		}
		_ = config.ForgetDMChat(openID)
	}
	return findP2PChatIDForUser(client, openID, name)
}

// repairDMCache runs after a send or read on a cached chat_id failed: the entry
// is kept only if Lark still confirms it, so a stale one is looked up afresh.
func repairDMCache(openID, chatID string, verify func(chatID, openID string) bool) {
	if openID == "" || chatID == "" || config.LoadDMCache().GetByOpenID(openID) != chatID {
		return
	}
	if !verify(chatID, openID) {
		_ = config.ForgetDMChat(openID)
	}
}

func repairDMCacheInLark(client *api.Client, openID, chatID string) {
	repairDMCache(openID, chatID, func(chatID, openID string) bool {
		return verifyP2PChat(client, chatID, openID)
	})
}

var (
	dmLast    int
	dmReply   string
	dmAs      string
	dmCompact bool
	dmDryRun  bool
)

var dmCmd = &cobra.Command{
	Use:   "dm <person>",
	Short: "Read/reply in a direct message with one command",
	Long: `Resolve a person, read recent DM history, and optionally send a reply.

Resolution order is deterministic:
1) open_id (ou_xxx)
2) email
3) exact name match
4) fuzzy name search (single best match or explicit ambiguity error)

Examples:
  lark dm "Kim Chen"
  lark dm kim@example.com --last 30
  lark dm ou_123 --reply "On it"
  lark dm "Kim Chen" --last 20 --compact`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		if dmAs != "user" && dmAs != "bot" {
			output.Fatalf("VALIDATION_ERROR", "--as must be 'user' or 'bot'")
		}
		if dmDryRun && strings.TrimSpace(dmReply) == "" {
			output.Fatalf("VALIDATION_ERROR", "--dry-run-reply requires --reply")
		}

		person := args[0]
		client := api.NewClient()

		user, matches, err := resolveDMUser(client, person)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		if user == nil {
			output.Fatalf("NOT_FOUND", "no user found matching: %s", person)
		}

		if len(matches) > 1 {
			choices := make([]map[string]string, 0, len(matches))
			for _, m := range matches {
				choices = append(choices, map[string]string{
					"open_id": m.OpenID,
					"name":    m.Name,
					"use":     "lark dm " + m.OpenID,
				})
			}
			output.JSON(map[string]interface{}{
				"error":   true,
				"code":    "AMBIGUOUS_USER",
				"message": "multiple users matched; rerun with open_id or email",
				"query":   person,
				"matches": choices,
			})
			return
		}

		if me, meErr := client.GetCurrentUser(); meErr == nil && me != nil && me.OpenID == user.OpenID {
			output.Fatalf("VALIDATION_ERROR", "cannot DM yourself via this command; use the Notes chat in the Lark UI")
		}

		chatID := resolveDMChatID(client, user.OpenID, user.Name)

		// Optional reply first, so newly created DM chat_id becomes available.
		if strings.TrimSpace(dmReply) != "" {
			target := chatID
			if target == "" {
				target = user.OpenID
			}
			receiveIDType := detectIDType(target)
			if dmDryRun {
				output.JSON(map[string]interface{}{
					"dry_run": true,
					"person": map[string]string{
						"open_id": user.OpenID,
						"name":    user.Name,
					},
					"chat_id":        chatID,
					"send_to":        target,
					"send_to_type":   receiveIDType,
					"send_as":        dmAs,
					"reply_preview":  dmReply,
					"would_use_cmd":  "lark dm " + user.OpenID + ` --reply "` + dmReply + `"`,
					"next_read_hint": "lark dm " + user.OpenID + " --last " + strconv.Itoa(dmLast),
					"message":        "dry run only; no message sent",
				})
				return
			}

			content, buildErr := buildMarkdownPostContentWithImages(dmReply, nil)
			if buildErr != nil {
				output.Fatal("VALIDATION_ERROR", buildErr)
			}

			var sendResp *api.SendMessageResponse
			if dmAs == "user" {
				sendResp, err = client.SendMessageAsUser(receiveIDType, target, "post", content)
			} else {
				sendResp, err = client.SendMessage(receiveIDType, target, "post", content)
			}
			if err != nil {
				repairDMCacheInLark(client, user.OpenID, target)
				output.Fatal("API_ERROR", err)
			}
			if sendResp != nil && sendResp.Data.ChatID != "" {
				chatID = sendResp.Data.ChatID
				// Persist the newly-known P2P chat_id so future reads skip the
				// send-to-discover step.
				_ = config.RememberVerifiedDMChat(user.OpenID, user.Name, chatID)
			}
		}

		if dmLast <= 0 {
			dmLast = 20
		}

		if chatID == "" {
			output.JSON(map[string]interface{}{
				"person": map[string]string{
					"open_id": user.OpenID,
					"name":    user.Name,
				},
				"chat_id": "",
				"message": "No verified P2P chat_id was found in the cache or the bounded discovery scan. " +
					"Search for a phrase from this conversation with `lark msg search`; verified DM results are cached for the next `lark dm` read. " +
					"You can also read a known chat_id with `lark msg history --chat-id oc_...`. No message was sent.",
				"open_id":      user.OpenID,
				"send_command": "lark dm " + user.OpenID + ` --reply "…"`,
			})
			return
		}

		// chat_id is now known — cache it for future reads (covers the read-only
		// path where it came from list-dms / search rather than a send).
		_ = config.RememberVerifiedDMChat(user.OpenID, user.Name, chatID)

		msgs, _, _, err := listMessagesForDM(client, chatID, dmLast, dmAs == "user")
		if err != nil {
			repairDMCacheInLark(client, user.OpenID, chatID)
			output.Fatal("API_ERROR", err)
		}

		// Agent-readable transcript: decoded plain text, newest-first preserved.
		if output.Format == output.FormatText {
			resolver := newNameResolver(client)
			resolver.preset(user.OpenID, user.Name)
			printTranscript(msgs, resolver)
			return
		}

		if dmCompact {
			entries := make([]map[string]interface{}, 0, len(msgs))
			for _, m := range msgs {
				senderName := ""
				if m.Sender != nil {
					if m.Sender.ID == user.OpenID {
						senderName = user.Name
					} else if m.Sender.SenderType == "user" {
						if me, ge := client.GetUser(m.Sender.ID, "open_id"); ge == nil && me != nil {
							senderName = me.Name
						}
					}
				}

				role := "unknown"
				if m.Sender != nil && m.Sender.ID == user.OpenID {
					role = "them"
				} else if m.Sender != nil {
					role = "me"
				}

				entries = append(entries, map[string]interface{}{
					"message_id": m.MessageID,
					"ts":         formatMessageTime(m.CreateTime),
					"role":       role,
					"sender":     senderName,
					"type":       m.MsgType,
					"text":       extractMessageText(m),
				})
			}
			output.JSON(map[string]interface{}{
				"person": map[string]string{
					"open_id": user.OpenID,
					"name":    user.Name,
				},
				"chat_id":    chatID,
				"count":      len(entries),
				"messages":   entries,
				"reply_hint": "lark dm " + user.OpenID + ` --reply "..."`,
			})
			return
		}

		// Default detailed response: reuse existing message conversion shape.
		out := make([]api.OutputMessage, len(msgs))
		for i, m := range msgs {
			out[i] = convertMessage(m)
			if out[i].Sender != nil && m.Sender != nil && m.Sender.ID == user.OpenID {
				out[i].Sender.Name = user.Name
			}
		}

		output.JSON(map[string]interface{}{
			"person": map[string]string{
				"open_id": user.OpenID,
				"name":    user.Name,
			},
			"chat_id":    chatID,
			"count":      len(out),
			"messages":   out,
			"reply_hint": "lark dm " + user.OpenID + ` --reply "..."`,
		})
	},
}

func listMessagesForDM(client *api.Client, chatID string, limit int, asUser bool) ([]api.Message, bool, string, error) {
	var all []api.Message
	var pageToken string
	hasMore := true
	remaining := limit
	for hasMore {
		pageSize := 50
		if remaining > 0 && remaining < pageSize {
			pageSize = remaining
		}
		opts := &api.ListMessagesOptions{
			PageSize:  pageSize,
			PageToken: pageToken,
			SortType:  "ByCreateTimeDesc",
		}
		var (
			items []api.Message
			more  bool
			next  string
			err   error
		)
		if asUser {
			items, more, next, err = client.ListMessagesAsUser("chat", chatID, opts)
		} else {
			items, more, next, err = client.ListMessages("chat", chatID, opts)
		}
		if err != nil {
			return nil, false, "", err
		}
		all = append(all, items...)
		hasMore = more
		pageToken = next
		if limit > 0 {
			remaining = limit - len(all)
			if remaining <= 0 {
				break
			}
		}
	}
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, hasMore, pageToken, nil
}

func resolveDMUser(client *api.Client, input string) (*api.SearchUserResult, []api.SearchUserResult, error) {
	in := strings.TrimSpace(input)
	switch {
	case strings.HasPrefix(in, "ou_"):
		u, err := client.GetUser(in, "open_id")
		if err != nil {
			return nil, nil, err
		}
		if u == nil {
			return nil, nil, nil
		}
		r := api.SearchUserResult{OpenID: in, Name: u.Name}
		return &r, []api.SearchUserResult{r}, nil
	case strings.Contains(in, "@"):
		users, err := client.LookupUsers(api.UserLookupOptions{Emails: []string{in}})
		if err != nil {
			return nil, nil, err
		}
		if len(users) == 0 || users[0].UserID == "" {
			return nil, nil, nil
		}
		u, err := client.GetUser(users[0].UserID, "open_id")
		if err != nil {
			return nil, nil, err
		}
		name := ""
		if u != nil {
			name = u.Name
		}
		r := api.SearchUserResult{OpenID: users[0].UserID, Name: name}
		return &r, []api.SearchUserResult{r}, nil
	default:
		results, _, _, err := client.SearchUsers(in, 50, "")
		if err != nil {
			return nil, nil, err
		}
		return pickBestDMUserMatch(in, results), allBestDMMatches(in, results), nil
	}
}

func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.Join(strings.Fields(s), " ")
}

func pickBestDMUserMatch(query string, users []api.SearchUserResult) *api.SearchUserResult {
	best := allBestDMMatches(query, users)
	if len(best) == 1 {
		return &best[0]
	}
	return nil
}

func allBestDMMatches(query string, users []api.SearchUserResult) []api.SearchUserResult {
	nq := normalizeName(query)
	if nq == "" || len(users) == 0 {
		return nil
	}
	exact := make([]api.SearchUserResult, 0)
	prefix := make([]api.SearchUserResult, 0)
	for _, u := range users {
		nu := normalizeName(u.Name)
		if nu == nq {
			exact = append(exact, u)
			continue
		}
		if strings.HasPrefix(nu, nq) {
			prefix = append(prefix, u)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	if len(prefix) > 0 {
		return prefix
	}
	if len(users) == 1 {
		return users
	}
	return nil
}

// extractMessageText renders a message body as plain text for `dm --compact`.
//
// This delegates to the transcript decoder rather than carrying its own tag
// switch. It used to have one, and it handled a strict subset of the tags:
// code_block, media, emotion and link URLs were dropped on the floor, so a DM
// whose payload lived in a code block read back as a list of empty lines. One
// decoder, one set of supported tags.
func extractMessageText(m api.Message) string {
	mentions := make(map[string]string, len(m.Mentions))
	for _, mention := range m.Mentions {
		if mention.Key == "" {
			continue
		}
		name := mention.Name
		if name == "" {
			name = mention.ID
		}
		if name == "" {
			continue
		}
		mentions[mention.Key] = "@" + name
	}
	return decodeMessageContent(m, mentions)
}

func init() {
	dmCmd.Flags().IntVar(&dmLast, "last", 20, "Number of recent messages to return")
	dmCmd.Flags().StringVar(&dmReply, "reply", "", "Reply text to send before fetching history")
	dmCmd.Flags().BoolVar(&dmDryRun, "dry-run-reply", false, "Resolve + preview reply target without sending any message")
	dmCmd.Flags().StringVar(&dmAs, "as", "user", "Identity for read/send: 'user' (default) or 'bot'")
	dmCmd.Flags().BoolVar(&dmCompact, "compact", false, "Return compact parsed transcript text (agent-friendly)")
}
