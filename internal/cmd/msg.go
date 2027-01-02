package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/output"
)

var msgCmd = &cobra.Command{
	Use:     "msg",
	Aliases: []string{"im", "message", "messages"},
	Short:   "Message commands",
	Long:    "Retrieve and manage messages in Lark chats",
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		if cmd.Name() == "close-tab" {
			return // browser housekeeping: it must keep working from a timer when the Lark sign-in has lapsed
		}
		validateScopeGroup("messages")
	},
}

// --- msg history ---

var (
	msgHistoryChatID    string
	msgHistoryType      string
	msgHistoryStartTime string
	msgHistoryEndTime   string
	msgHistorySort      string
	msgHistoryLimit     int
	msgHistoryAs        string
)

var msgHistoryCmd = &cobra.Command{
	Use:   "history",
	Short: "Get chat message history",
	Long: `Retrieve message history from a chat or thread.
A copied message URL in --chat-id resolves to its thread in a background browser tab.

By default, reads as the user (works for DMs and any group you are a member of).
Use --as bot to read as the bot instead, which requires the bot to be in the group.

Examples:
  lark msg history --chat-id oc_xxxxx
  lark msg history --chat-id oc_xxxxx --as bot
  lark msg history --chat-id oc_xxxxx --limit 50
  lark msg history --chat-id oc_xxxxx --start 1704067200 --end 1704153600
  lark msg history --chat-id oc_xxxxx --sort desc
  lark msg history --chat-id thread_xxxxx --type thread`,
	Run: func(cmd *cobra.Command, args []string) {
		if msgHistoryChatID == "" {
			output.Fatalf("VALIDATION_ERROR", "chat-id is required")
		}
		if msgHistoryAs != "" && msgHistoryAs != "bot" && msgHistoryAs != "user" {
			output.Fatalf("VALIDATION_ERROR", "--as must be 'bot' or 'user'")
		}

		historyAsUser := msgHistoryAs == "user"
		client := api.NewClient()
		if strings.Contains(msgHistoryChatID, "://") {
			if !historyAsUser {
				output.Fatalf("VALIDATION_ERROR", "message links require --as user")
				return
			}
			message, err := messageFromURL(cmd.Context(), client, msgHistoryChatID)
			if err != nil {
				output.Fatal("LINK_RESOLUTION_ERROR", err)
				return
			}
			if message.ThreadID == "" {
				output.Fatalf("VALIDATION_ERROR", "linked message has no thread; use lark msg get with the URL")
				return
			}
			msgHistoryChatID, msgHistoryType = message.ThreadID, "thread"
		}

		// A message ID means "the thread this message is in".
		if strings.HasPrefix(msgHistoryChatID, "om_") {
			threadID, err := threadOfMessage(client, msgHistoryChatID, historyAsUser)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			msgHistoryChatID, msgHistoryType = threadID, "thread"
		}

		// Without --limit or --start, a chat read returns the newest messages
		// only, never the whole chat.
		window := defaultHistoryWindow(msgHistoryType, cmd.Flags().Changed("limit"), msgHistoryStartTime)
		if window > 0 {
			msgHistoryLimit = window
		}

		// Build options
		opts := &api.ListMessagesOptions{}

		if msgHistoryStartTime != "" {
			opts.StartTime = parseTimeArg(msgHistoryStartTime)
		}
		if msgHistoryEndTime != "" {
			opts.EndTime = parseTimeArg(msgHistoryEndTime)
		}
		if msgHistorySort != "" {
			if msgHistorySort == "asc" {
				opts.SortType = "ByCreateTimeAsc"
			} else if msgHistorySort == "desc" {
				opts.SortType = "ByCreateTimeDesc"
			} else {
				output.Fatalf("VALIDATION_ERROR", "sort must be 'asc' or 'desc'")
			}
		}

		if window > 0 {
			opts.SortType = "ByCreateTimeDesc"
		}

		// Fetch messages with pagination
		var allMessages []api.Message
		var pageToken string
		hasMore := true
		remaining := msgHistoryLimit

		for hasMore {
			// Calculate page size
			pageSize := 50
			if remaining > 0 && remaining < pageSize {
				pageSize = remaining
			}
			opts.PageSize = pageSize
			opts.PageToken = pageToken

			var messages []api.Message
			var more bool
			var nextToken string
			var err error
			if historyAsUser {
				messages, more, nextToken, err = client.ListMessagesAsUser(msgHistoryType, msgHistoryChatID, opts)
			} else {
				messages, more, nextToken, err = client.ListMessages(msgHistoryType, msgHistoryChatID, opts)
			}
			if err != nil {
				output.Fatal("API_ERROR", err)
			}

			allMessages = append(allMessages, messages...)
			hasMore = more
			pageToken = nextToken

			// Check limit
			if msgHistoryLimit > 0 {
				remaining = msgHistoryLimit - len(allMessages)
				if remaining <= 0 {
					break
				}
			}
		}

		// Trim to limit if needed
		if msgHistoryLimit > 0 && len(allMessages) > msgHistoryLimit {
			allMessages = allMessages[:msgHistoryLimit]
			hasMore = true
		}
		if window > 0 {
			if msgHistorySort != "desc" {
				slices.Reverse(allMessages)
			}
			if hasMore {
				fmt.Fprintf(os.Stderr, "note: showing the newest %d messages; use --limit N (0 = all) or --start for more\n", len(allMessages))
			}
		}

		// Resolve sender + mention names once per run (batched + cached).
		resolver := newNameResolver(client)
		// Seed the resolver with names already present on mention objects.
		for _, m := range allMessages {
			for _, mn := range m.Mentions {
				if mn.ID != "" && mn.Name != "" {
					resolver.preset(mn.ID, mn.Name)
				}
			}
		}
		contexts := enrichMessageReadContexts(client, allMessages, historyAsUser, resolver)

		// Agent-readable transcript format: emit decoded plain text directly.
		if output.Format == output.FormatText {
			printTranscriptWithContexts(allMessages, contexts, resolver)
			return
		}

		// Convert to output format, resolving sender display names.
		outputMessages := make([]api.OutputMessage, len(allMessages))
		for i, m := range allMessages {
			outputMessages[i] = convertMessage(m)
			outputMessages[i].Context = contexts[m.MessageID]
			if outputMessages[i].Sender != nil && m.Sender != nil && m.Sender.SenderType == "user" {
				outputMessages[i].Sender.Name = resolver.resolve(m.Sender.ID)
			}
		}

		result := api.OutputMessageList{
			Messages: outputMessages,
			Count:    len(outputMessages),
			ChatID:   msgHistoryChatID,
			Identity: msgHistoryAs,
			HasMore:  hasMore,
		}

		output.JSON(result)
	},
}

// parseTimeArg parses a time argument as either Unix timestamp or ISO 8601
// parseTimeArgE accepts a Unix timestamp string, an ISO 8601 string (with or
// without timezone), or a YYYY-MM-DD date, and returns the value as a Unix
// timestamp string. Returns an error on any other input.
func parseTimeArgE(s string) (string, error) {
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return s, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t, err = time.Parse("2006-01-02T15:04:05", s)
		if err != nil {
			t, err = time.Parse("2006-01-02", s)
			if err != nil {
				return "", fmt.Errorf("invalid time format: %s (use Unix timestamp or ISO 8601)", s)
			}
		}
	}
	return strconv.FormatInt(t.Unix(), 10), nil
}

func parseTimeArg(s string) string {
	v, err := parseTimeArgE(s)
	if err != nil {
		output.Fatal("PARSE_ERROR", err)
	}
	return v
}

// convertMessage converts an API message to CLI output format
func convertMessage(m api.Message) api.OutputMessage {
	out := api.OutputMessage{
		MessageID:  m.MessageID,
		MsgType:    m.MsgType,
		CreateTime: formatMessageTime(m.CreateTime),
		IsReply:    m.RootID != "" || m.ParentID != "",
		RootID:     m.RootID,
		ParentID:   m.ParentID,
		ThreadID:   m.ThreadID,
		Deleted:    m.Deleted,
	}

	if m.Body != nil {
		out.Content = m.Body.Content
		// Replace @_user_N placeholders with @{open_id} format so output is
		// directly usable in msg send without manual ID lookup.
		for _, mention := range m.Mentions {
			if mention.Key != "" && mention.ID != "" {
				out.Content = strings.ReplaceAll(out.Content, mention.Key, "@{"+mention.ID+"}")
			}
		}
	}

	if m.Sender != nil {
		out.Sender = &api.OutputMessageSender{
			ID:   m.Sender.ID,
			Type: m.Sender.SenderType,
		}
	}

	if len(m.Mentions) > 0 {
		out.Mentions = make([]api.OutputMessageMention, len(m.Mentions))
		for i, mention := range m.Mentions {
			out.Mentions[i] = api.OutputMessageMention{
				Key:  mention.Key,
				ID:   mention.ID,
				Name: mention.Name,
			}
		}
	}

	return out
}

// formatMessageTime converts Unix milliseconds to ISO 8601
func formatMessageTime(ms string) string {
	if ms == "" {
		return ""
	}

	msInt, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return ms
	}

	t := time.UnixMilli(msInt)
	return t.Format(time.RFC3339)
}

// --- msg resource ---

var (
	msgResourceMessageID string
	msgResourceFileKey   string
	msgResourceType      string
	msgResourceOutput    string
	msgResourceAs        string
)

var msgResourceCmd = &cobra.Command{
	Use:   "resource",
	Short: "Download a resource file from a message",
	Long: `Download resource files (images, videos, audios, files) from messages.

The file_key can be found in the message content JSON returned by 'lark msg history'.
The resource type is inferred from the file_key prefix (img_* = image, file_* = file);
pass --type to override.

Examples:
  lark msg resource --message-id om_xxx --file-key img_v2_xxx --output ./image.png
  lark msg resource --message-id om_xxx --file-key file_v2_xxx --output ./video.mp4`,
	Run: func(cmd *cobra.Command, args []string) {
		if msgResourceMessageID == "" {
			output.Fatalf("VALIDATION_ERROR", "message-id is required")
		}
		if msgResourceFileKey == "" {
			output.Fatalf("VALIDATION_ERROR", "file-key is required")
		}
		if msgResourceOutput == "" {
			output.Fatalf("VALIDATION_ERROR", "output is required")
		}
		resourceType := msgResourceType
		if resourceType == "" {
			if strings.HasPrefix(msgResourceFileKey, "img_") {
				resourceType = "image"
			} else if strings.HasPrefix(msgResourceFileKey, "file_") {
				resourceType = "file"
			} else {
				output.Fatalf("VALIDATION_ERROR", "could not infer resource type from file-key prefix; pass --type image or --type file")
			}
		} else if resourceType != "image" && resourceType != "file" {
			output.Fatalf("VALIDATION_ERROR", "type must be 'image' or 'file'")
		}

		if msgResourceAs != "user" && msgResourceAs != "bot" {
			output.Fatalf("VALIDATION_ERROR", "--as must be 'user' or 'bot'")
		}

		client := api.NewClient()

		// Download the resource
		body, contentType, err := client.GetMessageResource(msgResourceMessageID, msgResourceFileKey, resourceType, msgResourceAs == "user")
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		defer body.Close()

		// Create output file
		outFile, err := os.Create(msgResourceOutput)
		if err != nil {
			output.Fatalf("FILE_ERROR", "failed to create output file: %v", err)
		}
		defer outFile.Close()

		// Copy data to file
		bytesWritten, err := io.Copy(outFile, body)
		if err != nil {
			output.Fatalf("FILE_ERROR", "failed to write file: %v", err)
		}

		// Output result
		result := map[string]interface{}{
			"success":       true,
			"message_id":    msgResourceMessageID,
			"file_key":      msgResourceFileKey,
			"output_path":   msgResourceOutput,
			"content_type":  contentType,
			"bytes_written": bytesWritten,
		}
		output.JSON(result)
	},
}

// --- msg send ---

var (
	msgSendTo       string
	msgSendToType   string
	msgSendText     string
	msgSendImages   []string
	msgSendFiles    []string
	msgSendCover    string
	msgSendRootID   string
	msgSendParentID string
	msgSendAlso     bool
	msgSendMsgType  string
	msgSendAs       string
	msgSendDryRun   bool

	// msg edit flags
	msgEditMessageID string
	msgEditText      string
	msgEditMsgType   string
	msgEditAs        string
)

var msgSendCmd = &cobra.Command{
	Use:   "send",
	Short: "Send a message to a user or chat",
	Long: `Send a message to a user or chat.

Messages are sent as you (--as user) by default. Use --as bot to send as the
app bot.

Recipients (--to):
- A person's name ("Morgan Lee"), resolved through contact search. It must
  identify exactly one person; otherwise the command fails and lists the
  candidates (name, email, department, open_id) instead of guessing.
- An email, "me", an open_id (ou_...), a chat_id (oc_...), or a user_id.

Use --dry-run first to confirm the destination: it resolves and prints the
recipient, the chat (p2p vs group, name, member count), the sending identity,
and each file's size against the Lark IM limit (30 MiB files, 10 MiB images),
then exits without uploading or sending. Oversize files fail before upload;
share large files via Drive (lark doc upload) and send the link instead.

Message format:
- Plain text (default): sent as-is, no formatting applied
- Markdown-lite: use --text with **bold**, *italic*, [text](url), or @{ou_xxx}
  mentions, or pass --image — any of these auto-upgrades to --msg-type post
- Mentions: @{ou_xxx}, @{person@company.com} or @{Display Name}. Emails and names
  are resolved to open_ids first; a mention that cannot be resolved (or a name
  that matches several people) stops the command before anything is sent, and
  --dry-run lists what each one resolved to
- Message type: text (default) or post (rich; auto-selected when needed)

Examples:
	# Check who/where a file would go, then send it
	lark msg send --to "Morgan Lee" --file ./deck.pptx --as user --dry-run
	lark msg send --to "Morgan Lee" --file ./deck.pptx --as user

	# Send text to a user by email or open_id
	lark msg send --to morgan@example.com --text "Hello!"
	lark msg send --to ou_xxx --text "Hello!"

	# Send as the app bot
	lark msg send --to ou_xxx --text "Hello!" --as bot

	# Send to group chat with line breaks
	lark msg send --to oc_xxx --text "Line 1\nLine 2\nLine 3"

	# Bold and italic
	lark msg send --to oc_xxx --text "**Status:** *Green*"

	# Mention users with @{open_id}, @{email} or @{Display Name}
	lark msg send --to oc_xxx --text "Please review @{ou_user1}"
	lark msg send --to oc_xxx --text "Please review @{priya@example.com}"

	# With link
	lark msg send --to ou_xxx --text "Check this [Google](https://google.com)"

	# Text + image
	lark msg send --to oc_xxx --text "Intro\n{{image}}\nMore details" --image ./diagram.png

	# Multiple images
	lark msg send --to oc_xxx --text "A\n{{image}}\nB\n{{image}}\nC" --image ./one.png --image ./two.png

	# Image only
	lark msg send --to oc_xxx --image ./screenshot.png

	# Send file
	lark msg send --to oc_xxx --file ./report.pdf

	# Send file as yourself
	lark msg send --to oc_xxx --file ./report.pdf --as user

	# Reply in thread
	lark msg send --to oc_xxx --parent-id om_xxx --text "Replying here"

	# Reply inside an existing thread
	lark msg send --to oc_xxx --root-id om_root --parent-id om_parent --text "Follow-up"

	# Reply in thread, and forward that reply to the whole group
	lark msg send --to oc_xxx --parent-id om_xxx --also-to-group --text "Done: it is live"`,
	Run: func(cmd *cobra.Command, args []string) {
		if msgSendTo == "" {
			output.Fatalf("VALIDATION_ERROR", "--to is required")
		}
		if msgSendText == "" && len(msgSendImages) == 0 && len(msgSendFiles) == 0 {
			output.Fatalf("VALIDATION_ERROR", "--text, --image, or --file is required")
		}
		if len(msgSendFiles) > 0 && (len(msgSendImages) > 0 || msgSendText != "") {
			// Files must be sent as separate messages; mixing not supported by Lark API
			output.Fatalf("VALIDATION_ERROR", "--file cannot be combined with --text or --image (send files as separate messages)")
		}
		if msgSendMsgType != "post" && msgSendMsgType != "text" {
			output.Fatalf("VALIDATION_ERROR", "--msg-type must be 'post' or 'text'")
		}
		if msgSendMsgType == "text" && msgSendText == "" && len(msgSendImages) == 0 && len(msgSendFiles) == 0 {
			output.Fatalf("VALIDATION_ERROR", "--text is required with --msg-type text")
		}
		if msgSendRootID != "" && msgSendParentID == "" {
			output.Fatalf("VALIDATION_ERROR", "--parent-id is required when --root-id is set")
		}
		if msgSendAlso && msgSendParentID == "" {
			output.Fatalf("VALIDATION_ERROR", "--also-to-group needs --parent-id: it forwards the thread reply to the whole group")
		}
		if msgSendAs != "" && msgSendAs != "bot" && msgSendAs != "user" {
			output.Fatalf("VALIDATION_ERROR", "--as must be 'bot' or 'user'")
		}

		asUser := msgSendAs == "user"

		// Check attachment sizes before resolving or uploading anything, so an
		// oversize file fails fast (a dry run reports it instead).
		attachments := inspectSendAttachments(msgSendFiles, msgSendImages)
		if !msgSendDryRun {
			if err := firstAttachmentProblem(attachments); err != nil {
				var ae *attachmentError
				if errors.As(err, &ae) {
					output.Fatalf(ae.Code, "%s", ae.Message)
				}
				output.Fatal("FILE_ERROR", err)
			}
		}

		client := api.NewClient()
		dir := newAPIRecipientDirectory(client, config.GetAppID())

		// Resolve --to: names and "me" go through the contact API; raw IDs are
		// auto-detected when --to-type is not given.
		recipient, rErr := resolveSendRecipient(dir, msgSendTo, msgSendToType)
		if rErr != nil {
			fatalRecipientError(rErr)
		}
		receiveIDType, receiveID, targetErr := resolveMessageSendTargetForIdentity(recipient.ReceiveIDType, recipient.ReceiveID, asUser)
		if targetErr != nil {
			output.Fatal("BOT_CHAT_ID_REQUIRED", targetErr)
		}

		// Resolve @{email} and @{name} mentions to open_ids. A real send stops
		// on the first one that cannot be resolved; a dry run reports it.
		var mentions []resolvedMention
		var mentionErr error
		if len(msgSendFiles) == 0 && strings.Contains(msgSendText, "@{") {
			if msgSendDryRun {
				var resolved string
				resolved, mentions, mentionErr = resolveMentions(dir, msgSendText)
				if mentionErr == nil {
					msgSendText = resolved
				}
			} else {
				msgSendText = resolveMessageMentions(dir, msgSendText)
			}
		}

		if msgSendDryRun {
			report := buildSendDryRun(dir, sendDryRunInput{
				Mentions:      mentions,
				MentionErr:    mentionErr,
				AsUser:        asUser,
				Recipient:     recipient,
				ReceiveIDType: receiveIDType,
				ReceiveID:     receiveID,
				MsgType:       effectiveTextMsgType(msgSendMsgType, msgSendText, len(msgSendImages)),
				Text:          msgSendText,
				Attachments:   attachments,
				FileCount:     len(msgSendFiles),
				ParentID:      msgSendParentID,
				AlsoToGroup:   msgSendAlso,
				RootID:        msgSendRootID,
			})
			output.JSON(report)
			if !report.OK {
				os.Exit(1)
			}
			return
		}
		if recipient.ResolvedBy == "name" || recipient.ResolvedBy == "me" {
			p := recipient.Person
			fmt.Fprintf(os.Stderr, "note: --to %q resolved to %s <%s> (%s)\n", recipient.Input, p.Name, p.Email, p.OpenID)
		}

		// Handle file sends (one message per file)
		if len(msgSendFiles) > 0 {
			var results []api.OutputSendMessage
			for _, filePath := range msgSendFiles {
				fileType := inferFileType(filePath)
				msgType := messageTypeForFileType(fileType)
				// Lark reads video duration from the upload's duration field;
				// the same value is echoed into the message content below.
				durationMs := 0
				if msgType == "media" {
					durationMs = mp4DurationMs(filePath)
				}
				var fileKey string
				var err error
				if asUser {
					fileKey, err = client.UploadFileAsUser(filePath, fileType, durationMs)
				} else {
					fileKey, err = client.UploadFile(filePath, fileType, durationMs)
				}
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						output.Fatalf("FILE_ERROR", "file not found: %s", filePath)
					}
					output.Fatal("API_ERROR", err)
				}
				var fileContent string
				switch msgType {
				case "media":
					// Video: Lark needs a cover image_key alongside file_key, or
					// the message is stored as nonsupport. Use --cover if given,
					// otherwise a generated placeholder (Lark draws the play button).
					coverPath := msgSendCover
					var coverTmp string
					if coverPath == "" {
						coverTmp, err = generatePlaceholderCover()
						if err != nil {
							output.Fatal("FILE_ERROR", err)
						}
						coverPath = coverTmp
					}
					var imageKey string
					if asUser {
						imageKey, err = client.UploadMessageImageAsUser(coverPath)
					} else {
						imageKey, err = client.UploadMessageImage(coverPath)
					}
					if coverTmp != "" {
						os.Remove(coverTmp)
					}
					if err != nil {
						output.Fatal("API_ERROR", err)
					}
					fileContent, err = buildMediaContent(fileKey, imageKey, filepath.Base(filePath), durationMs)
				case "audio":
					fileContent, err = buildAudioContent(fileKey, 0)
				default:
					fileContent, err = buildFileContent(fileKey, fileType)
				}
				if err != nil {
					output.Fatal("VALIDATION_ERROR", err)
				}
				var resp *api.SendMessageResponse
				if msgSendParentID != "" {
					if asUser {
						resp, err = client.ReplyMessageAsUser(msgSendParentID, msgType, fileContent, msgSendRootID, true)
					} else {
						resp, err = client.ReplyMessage(msgSendParentID, msgType, fileContent, msgSendRootID, true)
					}
				} else {
					if asUser {
						resp, err = client.SendMessageAsUser(receiveIDType, receiveID, msgType, fileContent)
					} else {
						resp, err = client.SendMessage(receiveIDType, receiveID, msgType, fileContent)
					}
				}
				if err != nil {
					output.Fatal("API_ERROR", err)
				}
				rememberP2PChatFromSend(receiveIDType, receiveID, resp)
				results = append(results, sentOutput(client, resp, asUser))
			}
			if len(results) == 1 {
				output.JSON(results[0])
			} else {
				output.JSON(results)
			}
			exitWithoutGroupCopy(results...)
			return
		}

		imageKeys := make([]string, 0, len(msgSendImages))
		for _, imagePath := range msgSendImages {
			var imageKey string
			var err error
			if asUser {
				imageKey, err = client.UploadMessageImageAsUser(imagePath)
			} else {
				imageKey, err = client.UploadMessageImage(imagePath)
			}
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					output.Fatalf("FILE_ERROR", "image not found: %s", imagePath)
				}
				output.Fatal("API_ERROR", err)
			}
			imageKeys = append(imageKeys, imageKey)
		}

		// Auto-upgrade text -> post when mentions, markdown, or images are present
		msgType := effectiveTextMsgType(msgSendMsgType, msgSendText, len(imageKeys))
		if msgType != msgSendMsgType {
			fmt.Fprintf(os.Stderr, "note: auto-upgraded --msg-type from text to post (mentions/markdown/image detected)\n")
		}

		// Build message content
		var content string
		var err error
		if msgType == "text" {
			content, err = buildTextContent(msgSendText)
			if err != nil {
				output.Fatal("VALIDATION_ERROR", err)
			}
		} else {
			content, err = buildMarkdownPostContentWithImages(msgSendText, imageKeys)
			if err != nil {
				output.Fatal("VALIDATION_ERROR", err)
			}
		}

		// Send message
		var resp *api.SendMessageResponse
		if msgSendParentID != "" {
			if asUser {
				resp, err = client.ReplyMessageAsUser(msgSendParentID, msgType, content, msgSendRootID, true)
			} else {
				resp, err = client.ReplyMessage(msgSendParentID, msgType, content, msgSendRootID, true)
			}
		} else {
			if asUser {
				resp, err = client.SendMessageAsUser(receiveIDType, receiveID, msgType, content)
			} else {
				resp, err = client.SendMessage(receiveIDType, receiveID, msgType, content)
			}
		}
		if err != nil {
			if msgSendParentID == "" && receiveIDType == "chat_id" && recipient.ReceiveIDType == "open_id" {
				repairDMCacheInLark(client, recipient.ReceiveID, receiveID)
			}
			output.Fatal("API_ERROR", err)
		}

		// Remember the P2P chat_id when we messaged a person by open_id, so a
		// later `lark dm`/`chat dm` can read history without re-sending.
		rememberP2PChatFromSend(receiveIDType, receiveID, resp)

		// Format output
		result := sentOutput(client, resp, asUser)
		output.JSON(result)
		exitWithoutGroupCopy(result)
	},
}

// effectiveTextMsgType applies the text -> post auto-upgrade used when the
// text carries mentions or bold markdown, or images are attached.
func effectiveTextMsgType(msgType, text string, imageCount int) string {
	if msgType == "text" && (strings.Contains(text, "@{") || strings.Contains(text, "**") || imageCount > 0) {
		return "post"
	}
	return msgType
}

// fatalRecipientError prints a --to resolution failure, including candidate
// people for ambiguous names, and exits.
func fatalRecipientError(err error) {
	var re *recipientError
	if errors.As(err, &re) {
		if len(re.Candidates) > 0 {
			output.FatalWithDetails(re.Code, re.Message, map[string]interface{}{"candidates": re.Candidates})
		}
		output.Fatalf(re.Code, "%s", re.Message)
	}
	output.Fatal("API_ERROR", err)
}

// resolveMessageSendTarget routes a person open_id through a previously
// verified P2P chat_id when one is available. The verification bit is the
// safety boundary: inferred or stale cache entries are never trusted for a
// send, because a wrong chat_id would deliver the message to the wrong party.
func resolveMessageSendTarget(receiveIDType, receiveID string) (string, string) {
	if receiveIDType != "open_id" || !strings.HasPrefix(receiveID, "ou_") {
		return receiveIDType, receiveID
	}
	cache := config.LoadDMCache()
	if !cache.IsVerified(receiveID) {
		return receiveIDType, receiveID
	}
	if chatID := cache.GetByOpenID(receiveID); chatID != "" {
		return "chat_id", chatID
	}
	return receiveIDType, receiveID
}

// resolveMessageSendTargetE handles the explicit bot-open-id surface. Lark's
// message API accepts user open_ids, not the open_id published by a bot app.
// Calling the API with that identifier can never safely discover the user's
// existing bot DM, so require a verified local mapping or stop before sending.
func resolveMessageSendTargetE(receiveIDType, receiveID string) (string, string, error) {
	if receiveIDType != "bot_open_id" {
		resolvedType, resolvedID := resolveMessageSendTarget(receiveIDType, receiveID)
		return resolvedType, resolvedID, nil
	}
	resolvedType, resolvedID := resolveMessageSendTarget("open_id", receiveID)
	if resolvedType == "chat_id" {
		return resolvedType, resolvedID, nil
	}
	return "", "", fmt.Errorf(
		"bot open_id %s has no verified DM chat mapping; run `lark chat list-dms`, then retry with `lark msg send --to oc_<chat_id> --to-type chat_id ...` (bot app open_ids are not user recipients)",
		receiveID,
	)
}

// resolveMessageSendTargetForIdentity keeps bot-authored messages on Lark's
// normal user-recipient path. A chat_id cached from the authenticated user's DM
// is only valid for sends as that user; the configured bot is not a participant
// in that conversation.
func resolveMessageSendTargetForIdentity(receiveIDType, receiveID string, asUser bool) (string, string, error) {
	if asUser {
		return resolveMessageSendTargetE(receiveIDType, receiveID)
	}
	if receiveIDType == "bot_open_id" {
		return "", "", fmt.Errorf("bot_open_id targets require --as user; a bot cannot address another bot through a user-owned DM")
	}
	return receiveIDType, receiveID, nil
}

// rememberP2PChatFromSend caches the person->chat_id mapping when a send targeted
// an open_id recipient and the response carries a chat_id. No-op otherwise.
func rememberP2PChatFromSend(receiveIDType, receiveID string, resp *api.SendMessageResponse) {
	if resp == nil || resp.Data.ChatID == "" {
		return
	}
	if receiveIDType != "open_id" || !strings.HasPrefix(receiveID, "ou_") {
		return
	}
	_ = config.RememberDMChat(receiveID, "", resp.Data.ChatID)
}

// --- msg react ---

// emojiName turns "smile" into Lark's SMILE, and keeps names that are mixed
// case in Lark, such as OnIt and OneSecond, as they were typed.
func emojiName(name string) string {
	if name == strings.ToLower(name) {
		return strings.ToUpper(name)
	}
	return name
}

var (
	msgReactMessageID        string
	msgReactReactionID       string
	msgReactReactionType     string
	msgReactListMessageID    string
	msgReactListReactionID   string
	msgReactListLimit        int
	msgReactRemoveMessageID  string
	msgReactRemoveReactionID string
)

var msgReactCmd = &cobra.Command{
	Use:   "react",
	Short: "Add a reaction to a message",
	Long: `Add a reaction to a message as the bot.

Examples:
  lark msg react --message-id om_xxx --reaction smile
  lark msg react --message-id om_xxx --reaction OnIt
  lark msg react --message-id om_xxx --reaction "+1" --type emoji`,
	Run: func(cmd *cobra.Command, args []string) {
		if msgReactMessageID == "" {
			output.Fatalf("VALIDATION_ERROR", "message-id is required")
		}
		if msgReactReactionID == "" {
			output.Fatalf("VALIDATION_ERROR", "reaction is required")
		}
		if msgReactReactionType != "" && msgReactReactionType != "emoji" {
			output.Fatalf("VALIDATION_ERROR", "type must be 'emoji'")
		}

		client := api.NewClient()
		emojiType := emojiName(msgReactReactionID)
		reaction, err := client.AddMessageReaction(msgReactMessageID, emojiType)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputMessageReaction{
			Success:      true,
			MessageID:    msgReactMessageID,
			ReactionType: "emoji",
			ReactionID:   emojiType,
			EmojiType:    emojiType,
		}
		if reaction != nil {
			if reaction.ReactionID != "" {
				result.ReactionID = reaction.ReactionID
			}
			if reaction.ReactionType != nil && reaction.ReactionType.EmojiType != "" {
				result.EmojiType = reaction.ReactionType.EmojiType
			}
		}

		output.JSON(result)
	},
}

// --- msg react list ---

var msgReactListCmd = &cobra.Command{
	Use:   "list",
	Short: "List reactions for a message",
	Long: `List reactions for a message.

Examples:
  lark msg react list --message-id om_xxx
  lark msg react list --message-id om_xxx --reaction SMILE
  lark msg react list --message-id om_xxx --limit 50`,
	Run: func(cmd *cobra.Command, args []string) {
		if msgReactListMessageID == "" {
			output.Fatalf("VALIDATION_ERROR", "message-id is required")
		}

		client := api.NewClient()
		opts := &api.ListMessageReactionsOptions{}
		if msgReactListReactionID != "" {
			opts.ReactionType = emojiName(msgReactListReactionID)
		}

		var allReactions []api.MessageReaction
		var pageToken string
		hasMore := true
		remaining := msgReactListLimit

		for hasMore {
			pageSize := 20
			if remaining > 0 && remaining < pageSize {
				pageSize = remaining
			}
			opts.PageSize = pageSize
			opts.PageToken = pageToken

			reactions, more, nextToken, err := client.ListMessageReactions(msgReactListMessageID, opts)
			if err != nil {
				output.Fatal("API_ERROR", err)
			}

			allReactions = append(allReactions, reactions...)
			hasMore = more
			pageToken = nextToken

			if msgReactListLimit > 0 {
				remaining = msgReactListLimit - len(allReactions)
				if remaining <= 0 {
					break
				}
			}
		}

		if msgReactListLimit > 0 && len(allReactions) > msgReactListLimit {
			allReactions = allReactions[:msgReactListLimit]
		}

		outputReactions := make([]api.OutputMessageReactionItem, len(allReactions))
		for i, r := range allReactions {
			outputReactions[i] = convertMessageReaction(r)
		}

		result := api.OutputMessageReactionList{
			MessageID: msgReactListMessageID,
			Reactions: outputReactions,
			Count:     len(outputReactions),
		}

		output.JSON(result)
	},
}

// --- msg react remove ---

var msgReactRemoveCmd = &cobra.Command{
	Use:   "remove",
	Short: "Remove a reaction from a message",
	Long: `Remove a reaction from a message.

Examples:
  lark msg react remove --message-id om_xxx --reaction-id ZCaCIjUBVVWSrm5L-3ZTwxxxx`,
	Run: func(cmd *cobra.Command, args []string) {
		if msgReactRemoveMessageID == "" {
			output.Fatalf("VALIDATION_ERROR", "message-id is required")
		}
		if msgReactRemoveReactionID == "" {
			output.Fatalf("VALIDATION_ERROR", "reaction-id is required")
		}

		client := api.NewClient()
		reaction, err := client.DeleteMessageReaction(msgReactRemoveMessageID, msgReactRemoveReactionID)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}

		result := api.OutputMessageReaction{
			Success:      true,
			MessageID:    msgReactRemoveMessageID,
			ReactionType: "emoji",
			ReactionID:   msgReactRemoveReactionID,
			EmojiType:    "",
		}
		if reaction != nil {
			if reaction.ReactionType != nil && reaction.ReactionType.EmojiType != "" {
				result.EmojiType = reaction.ReactionType.EmojiType
			}
			if reaction.ReactionID != "" {
				result.ReactionID = reaction.ReactionID
			}
		}

		output.JSON(result)
	},
}

// --- msg react emojis ---

var msgReactEmojisCmd = &cobra.Command{
	Use:   "emojis",
	Short: "Show emoji catalog reference",
	Long: `Show the Lark emoji catalog reference for reaction emoji types.

Examples:
  lark msg react emojis`,
	Run: func(cmd *cobra.Command, args []string) {
		emojis := []string{
			"OK",
			"THUMBSUP",
			"THANKS",
			"MUSCLE",
			"FINGERHEART",
			"APPLAUSE",
			"FISTBUMP",
			"JIAYI",
			"DONE",
			"SMILE",
			"BLUSH",
			"LAUGH",
			"SMIRK",
			"LOL",
			"FACEPALM",
			"LOVE",
			"WINK",
			"PROUD",
			"WITTY",
			"SMART",
			"SCOWL",
			"THINKING",
			"SOB",
			"CRY",
			"ERROR",
			"NOSEPICK",
			"HAUGHTY",
			"SLAP",
			"SPITBLOOD",
			"TOASTED",
			"GLANCE",
			"DULL",
			"INNOCENTSMILE",
			"JOYFUL",
			"WOW",
			"TRICK",
			"YEAH",
			"ENOUGH",
			"TEARS",
			"EMBARRASSED",
			"KISS",
			"SMOOCH",
			"DROOL",
			"OBSESSED",
			"MONEY",
			"TEASE",
			"SHOWOFF",
			"COMFORT",
			"CLAP",
			"PRAISE",
			"STRIVE",
			"XBLUSH",
			"SILENT",
			"WAVE",
			"WHAT",
			"FROWN",
			"SHY",
			"DIZZY",
			"LOOKDOWN",
			"CHUCKLE",
			"WAIL",
			"CRAZY",
			"WHIMPER",
			"HUG",
			"BLUBBER",
			"WRONGED",
			"HUSKY",
			"SHHH",
			"SMUG",
			"ANGRY",
			"HAMMER",
			"SHOCKED",
			"TERROR",
			"PETRIFIED",
			"SKULL",
			"SWEAT",
			"SPEECHLESS",
			"SLEEP",
			"DROWSY",
			"YAWN",
			"SICK",
			"PUKE",
			"BETRAYED",
			"HEADSET",
			"EatingFood",
			"MeMeMe",
			"Sigh",
			"Typing",
			"Lemon",
			"Get",
			"LGTM",
			"OnIt",
			"OneSecond",
			"VRHeadset",
			"YouAreTheBest",
			"SALUTE",
			"SHAKE",
			"HIGHFIVE",
			"UPPERLEFT",
			"ThumbsDown",
			"SLIGHT",
			"TONGUE",
			"EYESCLOSED",
			"RoarForYou",
			"CALF",
			"BEAR",
			"BULL",
			"RAINBOWPUKE",
			"ROSE",
			"HEART",
			"PARTY",
			"LIPS",
			"BEER",
			"CAKE",
			"GIFT",
			"CUCUMBER",
			"Drumstick",
			"Pepper",
			"CANDIEDHAWS",
			"BubbleTea",
			"Coffee",
			"Yes",
			"No",
			"OKR",
			"CheckMark",
			"CrossMark",
			"MinusOne",
			"Hundred",
			"AWESOMEN",
			"Pin",
			"Alarm",
			"Loudspeaker",
			"Trophy",
			"Fire",
			"BOMB",
			"Music",
			"XmasTree",
			"Snowman",
			"XmasHat",
			"FIREWORKS",
			"2022",
			"REDPACKET",
			"FORTUNE",
			"LUCK",
			"FIRECRACKER",
			"StickyRiceBalls",
			"HEARTBROKEN",
			"POOP",
			"StatusFlashOfInspiration",
			"18X",
			"CLEAVER",
			"Soccer",
			"Basketball",
			"GeneralDoNotDisturb",
			"Status_PrivateMessage",
			"GeneralInMeetingBusy",
			"StatusReading",
			"StatusInFlight",
			"GeneralBusinessTrip",
			"GeneralWorkFromHome",
			"StatusEnjoyLife",
			"GeneralTravellingCar",
			"StatusBus",
			"GeneralSun",
			"GeneralMoonRest",
		}
		customEmojis := config.GetCustomEmojis()
		for emojiID := range customEmojis {
			emojis = append(emojis, emojiID)
		}
		output.JSON(map[string]interface{}{
			"source":        "im-v1/message-reaction/emojis-introduce",
			"url":           "https://open.larksuite.com/document/server-docs/im-v1/message-reaction/emojis-introduce",
			"examples":      []string{"SMILE", "LAUGH", "THUMBSUP", "CLAP", "OK", "HEART"},
			"count":         len(emojis),
			"emojis":        emojis,
			"custom_emojis": customEmojis,
		})
	},
}

// detectIDType infers the receive_id_type from the ID format
func detectIDType(id string) string {
	if strings.HasPrefix(id, "ou_") {
		return "open_id"
	}
	if strings.HasPrefix(id, "oc_") {
		return "chat_id"
	}
	if strings.Contains(id, "@") {
		return "email"
	}
	// Assume user_id if all numeric
	if _, err := strconv.Atoi(id); err == nil {
		return "user_id"
	}
	// Default to open_id
	return "open_id"
}

// unescapeString processes escape sequences like \n, \t, \r, etc.
// Uses manual replacement instead of strconv.Unquote to be resilient against
// shell-injected escapes (e.g. fish shell's \!) that would cause Unquote to
// fail on the entire string, leaving ALL escapes unprocessed.
func unescapeString(s string) string {
	r := strings.NewReplacer(
		`\\`, "\x00BACKSLASH\x00", // preserve literal \\
		`\n`, "\n",
		`\t`, "\t",
		`\r`, "\r",
	)
	result := r.Replace(s)
	result = strings.ReplaceAll(result, "\x00BACKSLASH\x00", `\`)
	// Strip known shell-injected escapes (fish shell escapes ! as \!)
	result = strings.ReplaceAll(result, `\!`, "!")
	return result
}

// buildTextContent creates JSON content for text messages.
func buildTextContent(text string) (string, error) {
	unescapedText := unescapeString(text)
	payload := map[string]string{
		"text": unescapedText,
	}
	content, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

type postElement struct {
	tag    string
	text   string
	href   string
	userID string
	bold   bool
	italic bool
}

const imagePlaceholder = "{{image}}"

// buildMarkdownPostContent creates JSON content for markdown-lite post messages.
func buildMarkdownPostContent(text string) (string, error) {
	return buildMarkdownPostContentWithImages(text, nil)
}

// buildMarkdownPostContentWithImages creates JSON content with image placeholders.
func buildMarkdownPostContentWithImages(text string, imageKeys []string) (string, error) {
	unescapedText := unescapeString(text)
	var lines []string
	if unescapedText != "" {
		lines = strings.Split(unescapedText, "\n")
	}
	contentLines := make([][]map[string]interface{}, 0, len(lines)+len(imageKeys))
	usedImages := 0

	for _, line := range lines {
		if strings.Contains(line, imagePlaceholder) {
			segments := strings.Split(line, imagePlaceholder)
			for index, segment := range segments {
				if segment != "" {
					elements := parseMarkdownLine(segment)
					if err := checkMentionElements(elements); err != nil {
						return "", err
					}
					if len(elements) == 0 {
						elements = append(elements, postElement{tag: "text", text: ""})
					}
					contentLines = append(contentLines, buildPostElements(elements))
				}
				if index < len(segments)-1 {
					if usedImages >= len(imageKeys) {
						return "", fmt.Errorf("not enough images for %s placeholders", imagePlaceholder)
					}
					contentLines = append(contentLines, []map[string]interface{}{
						{
							"tag":       "img",
							"image_key": imageKeys[usedImages],
						},
					})
					usedImages++
				}
			}
			continue
		}

		elements := parseMarkdownLine(line)
		if err := checkMentionElements(elements); err != nil {
			return "", err
		}
		if len(elements) == 0 {
			elements = append(elements, postElement{tag: "text", text: ""})
		}
		contentLines = append(contentLines, buildPostElements(elements))
	}

	for usedImages < len(imageKeys) {
		contentLines = append(contentLines, []map[string]interface{}{
			{
				"tag":       "img",
				"image_key": imageKeys[usedImages],
			},
		})
		usedImages++
	}

	if len(contentLines) == 0 {
		return "", fmt.Errorf("message content cannot be empty")
	}

	content := map[string]interface{}{
		"zh_cn": map[string]interface{}{
			"title":   "",
			"content": contentLines,
		},
		"en_us": map[string]interface{}{
			"title":   "",
			"content": contentLines,
		},
	}

	jsonBytes, err := json.Marshal(content)
	if err != nil {
		return "", fmt.Errorf("failed to build post content: %w", err)
	}
	return string(jsonBytes), nil
}

func convertMessageReaction(r api.MessageReaction) api.OutputMessageReactionItem {
	item := api.OutputMessageReactionItem{
		ReactionID: r.ReactionID,
	}
	if r.ReactionType != nil {
		item.EmojiType = r.ReactionType.EmojiType
	}
	if r.Operator != nil {
		item.OperatorID = r.Operator.OperatorID
		item.OperatorType = r.Operator.OperatorType
	}
	if r.ActionTime != "" {
		item.ActionTime = formatMessageTime(r.ActionTime)
	}
	return item
}

func parseMarkdownLine(line string) []postElement {
	var elements []postElement
	var buffer strings.Builder

	flushText := func(text string) {
		if text == "" {
			return
		}
		elements = append(elements, postElement{tag: "text", text: text})
	}

	i := 0
	for i < len(line) {
		if strings.HasPrefix(line[i:], "@{") {
			closing := strings.Index(line[i+2:], "}")
			if closing >= 0 {
				flushText(buffer.String())
				buffer.Reset()
				userID := line[i+2 : i+2+closing]
				elements = append(elements, postElement{tag: "at", userID: userID})
				i += closing + 3
				continue
			}
		}

		if line[i] == '[' {
			closeBracket := strings.Index(line[i+1:], "]")
			if closeBracket >= 0 {
				closeBracket += i + 1
				if closeBracket+1 < len(line) && line[closeBracket+1] == '(' {
					closeParen := strings.Index(line[closeBracket+2:], ")")
					if closeParen >= 0 {
						closeParen += closeBracket + 2
						linkText := line[i+1 : closeBracket]
						linkURL := line[closeBracket+2 : closeParen]
						flushText(buffer.String())
						buffer.Reset()
						elements = append(elements, postElement{tag: "a", text: linkText, href: linkURL})
						i = closeParen + 1
						continue
					}
				}
			}
		}

		if strings.HasPrefix(line[i:], "**") {
			closing := strings.Index(line[i+2:], "**")
			if closing >= 0 {
				flushText(buffer.String())
				buffer.Reset()
				boldText := line[i+2 : i+2+closing]
				if boldText != "" {
					elements = append(elements, postElement{tag: "text", text: boldText, bold: true})
				}
				i += closing + 4
				continue
			}
		}

		if line[i] == '*' {
			closing := strings.Index(line[i+1:], "*")
			if closing >= 0 {
				flushText(buffer.String())
				buffer.Reset()
				italicText := line[i+1 : i+1+closing]
				if italicText != "" {
					elements = append(elements, postElement{tag: "text", text: italicText, italic: true})
				}
				i += closing + 2
				continue
			}
		}

		buffer.WriteByte(line[i])
		i++
	}

	flushText(buffer.String())
	return elements
}

func buildPostElements(elements []postElement) []map[string]interface{} {
	content := make([]map[string]interface{}, 0, len(elements))
	for _, elem := range elements {
		switch elem.tag {
		case "text":
			entry := map[string]interface{}{
				"tag":  "text",
				"text": elem.text,
			}
			style := buildPostTextStyle(elem.bold, elem.italic)
			if len(style) > 0 {
				entry["style"] = style
			}
			content = append(content, entry)
		case "a":
			entry := map[string]interface{}{
				"tag":  "a",
				"text": elem.text,
				"href": elem.href,
			}
			style := buildPostTextStyle(elem.bold, elem.italic)
			if len(style) > 0 {
				entry["style"] = style
			}
			content = append(content, entry)
		case "at":
			content = append(content, map[string]interface{}{
				"tag":     "at",
				"user_id": elem.userID,
			})
		}
	}
	return content
}

// inferFileType maps a file extension to a Lark file_type value.
// Lark accepts: opus, mp4, pdf, doc, xls, ppt, stream (generic)
func inferFileType(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".pdf":
		return "pdf"
	case ".doc", ".docx":
		return "doc"
	case ".xls", ".xlsx":
		return "xls"
	case ".ppt", ".pptx":
		return "ppt"
	case ".mp4", ".mov", ".m4v":
		return "mp4"
	case ".opus":
		return "opus"
	default:
		return "stream"
	}
}

// messageTypeForFileType maps an upload file_type to the message msg_type it
// must be sent as. Lark rejects mismatches with code 230055 ("the type of file
// upload does not match the type of message being sent"): a video uploaded as
// file_type=mp4 has to go out as msg_type=media, audio (opus) as msg_type=audio,
// everything else as a plain file.
func messageTypeForFileType(fileType string) string {
	switch fileType {
	case "mp4":
		return "media"
	case "opus":
		return "audio"
	default:
		return "file"
	}
}

// buildFileContent creates the JSON content body for a file message.
func buildFileContent(fileKey, fileType string) (string, error) {
	payload := map[string]string{
		"file_key": fileKey,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func buildPostTextStyle(isBold, isItalic bool) []string {
	var style []string
	if isBold {
		style = append(style, "bold")
	}
	if isItalic {
		style = append(style, "italic")
	}
	return style
}

// --- msg recall ---

var msgEditCmd = &cobra.Command{
	Use:   "edit",
	Short: "Edit a sent message",
	Long: `Edit a previously sent message in-place.

By default this uses the authenticated user's OAuth token and can edit that
user's eligible messages. Use --as bot only for messages sent by the app bot.
Native numeric desktop message IDs are not public API message IDs; use the
desktop bridge for those.

Examples:
  lark msg edit --message-id om_xxx --text "Updated text"
  lark msg edit --message-id om_xxx --text "**Bold** and @{ou_xxx} mention"
  lark msg edit --message-id om_xxx --text "Updated for @{priya@example.com}"`,
	Run: func(cmd *cobra.Command, args []string) {
		if msgEditMessageID == "" {
			output.Fatalf("VALIDATION_ERROR", "--message-id is required")
		}
		if msgEditText == "" {
			output.Fatalf("VALIDATION_ERROR", "--text is required")
		}
		if msgEditMsgType != "post" && msgEditMsgType != "text" {
			output.Fatalf("VALIDATION_ERROR", "--msg-type must be 'post' or 'text'")
		}
		if msgEditAs != "user" && msgEditAs != "bot" {
			output.Fatalf("VALIDATION_ERROR", "--as must be 'user' or 'bot'")
		}

		// Auto-upgrade text -> post when mentions or markdown are detected
		msgType := msgEditMsgType
		if msgType == "text" && (strings.Contains(msgEditText, "@{") || strings.Contains(msgEditText, "**")) {
			msgType = "post"
			fmt.Fprintf(os.Stderr, "note: auto-upgraded --msg-type from text to post (mentions/markdown detected)\n")
		}

		client := api.NewClient()
		if msgType == "post" {
			msgEditText = resolveMessageMentions(newAPIRecipientDirectory(client, config.GetAppID()), msgEditText)
		}

		var content string
		var err error
		if msgType == "text" {
			content, err = buildTextContent(msgEditText)
		} else {
			content, err = buildMarkdownPostContent(msgEditText)
		}
		if err != nil {
			output.Fatal("VALIDATION_ERROR", err)
		}

		var editErr error
		if msgEditAs == "user" {
			editErr = client.EditMessageAsUser(msgEditMessageID, msgType, content)
		} else {
			editErr = client.EditMessage(msgEditMessageID, msgType, content)
		}
		if editErr != nil {
			output.Fatal("API_ERROR", editErr)
		}

		output.JSON(map[string]interface{}{
			"success":    true,
			"message_id": msgEditMessageID,
		})
	},
}

var msgRecallAs string

var msgRecallCmd = &cobra.Command{
	Use:   "recall <message-id>",
	Short: "Recall a message",
	Long: `Recall a previously sent message.

Messages can be recalled within 24 hours of sending.
Group owners/admins can recall member messages within 1 year.

Examples:
  lark msg recall om_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
  lark msg recall om_xxx --as user`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		messageID := args[0]
		client := api.NewClient()

		var recallErr error
		if msgRecallAs == "user" {
			recallErr = client.RecallMessageAsUser(messageID)
		} else {
			recallErr = client.RecallMessage(messageID)
		}
		if recallErr != nil {
			output.Fatal("API_ERROR", recallErr)
		}

		output.JSON(map[string]interface{}{
			"success":    true,
			"message_id": messageID,
		})
	},
}

func init() {
	// msg history flags
	msgHistoryCmd.Flags().StringVar(&msgHistoryChatID, "chat-id", "", "Chat ID, thread ID, or a message ID to read its thread (required)")
	msgHistoryCmd.Flags().StringVar(&msgHistoryType, "type", "chat", "Container type: 'chat' or 'thread'")
	msgHistoryCmd.Flags().StringVar(&msgHistoryStartTime, "start", "", "Start time (Unix timestamp or ISO 8601)")
	msgHistoryCmd.Flags().StringVar(&msgHistoryEndTime, "end", "", "End time (Unix timestamp or ISO 8601)")
	msgHistoryCmd.Flags().StringVar(&msgHistorySort, "sort", "", "Sort order: 'asc' or 'desc' (default: asc)")
	msgHistoryCmd.Flags().IntVar(&msgHistoryLimit, "limit", 0, "Maximum number of messages (0 = no limit; default: newest 20 of a chat unless --start is set)")
	msgHistoryCmd.Flags().StringVar(&msgHistoryAs, "as", "user", "Read as 'user' (default, your identity) or 'bot'")

	// msg resource flags
	msgResourceCmd.Flags().StringVar(&msgResourceMessageID, "message-id", "", "Message ID containing the resource (required)")
	msgResourceCmd.Flags().StringVar(&msgResourceFileKey, "file-key", "", "Resource file key from message content (required)")
	msgResourceCmd.Flags().StringVar(&msgResourceType, "type", "", "Resource type override: 'image' or 'file' (inferred from file-key prefix if omitted)")
	msgResourceCmd.Flags().StringVar(&msgResourceOutput, "output", "", "Output file path (required)")
	msgResourceCmd.Flags().StringVar(&msgResourceAs, "as", "user", "Download as 'user' (default, your identity — required for P2P chats the bot isn't in) or 'bot'")

	// msg send flags
	msgSendCmd.Flags().StringVar(&msgSendTo, "to", "", "Recipient ID (user ID, open_id, email, or chat_id) (required)")
	msgSendCmd.Flags().StringVar(&msgSendToType, "to-type", "", "Recipient type: name, me, open_id, bot_open_id, user_id, email, chat_id (auto-detected if not specified)")
	msgSendCmd.Flags().StringVar(&msgSendText, "text", "", "Message text (markdown-lite). Use {{image}} to place images")
	msgSendCmd.Flags().StringSliceVar(&msgSendImages, "image", nil, "Image file path (repeatable)")
	msgSendCmd.Flags().StringVar(&msgSendMsgType, "msg-type", "text", "Message type: text (default) or post (auto-upgraded when markdown/mentions/images are used)")
	msgSendCmd.Flags().StringVar(&msgSendParentID, "parent-id", "", "Parent message ID to reply to (optional)")
	msgSendCmd.Flags().BoolVar(&msgSendAlso, "also-to-group", false, "With --parent-id: after the thread reply, forward it to the same group so everyone sees it")
	msgSendCmd.Flags().StringVar(&msgSendRootID, "root-id", "", "Root message ID for thread replies (optional)")
	msgSendCmd.Flags().StringSliceVar(&msgSendFiles, "file", nil, "File path to send (repeatable; each file sent as a separate message). Video (.mp4/.mov/.m4v) is sent as a playable video, audio (.opus) as a voice message, everything else as a file.")
	msgSendCmd.Flags().StringVar(&msgSendCover, "cover", "", "Cover image for a video --file (optional; a plain cover is generated if omitted)")
	msgSendCmd.Flags().StringVar(&msgSendAs, "as", "user", "Send as 'user' (default, your identity) or 'bot'")
	msgSendCmd.Flags().BoolVar(&msgSendDryRun, "dry-run", false, "Resolve and print recipient, chat, identity, and file checks as JSON without uploading or sending")

	// msg react flags
	msgReactCmd.Flags().StringVar(&msgReactMessageID, "message-id", "", "Message ID to react to (required)")
	msgReactCmd.Flags().StringVar(&msgReactReactionID, "reaction", "", "Reaction ID or emoji name (required)")
	msgReactCmd.Flags().StringVar(&msgReactReactionType, "type", "emoji", "Reaction type (default: emoji)")

	// msg react list flags
	msgReactListCmd.Flags().StringVar(&msgReactListMessageID, "message-id", "", "Message ID to list reactions for (required)")
	msgReactListCmd.Flags().StringVar(&msgReactListReactionID, "reaction", "", "Emoji type to filter (optional)")
	msgReactListCmd.Flags().IntVar(&msgReactListLimit, "limit", 0, "Maximum number of reactions to retrieve (0 = no limit)")

	// msg react remove flags
	msgReactRemoveCmd.Flags().StringVar(&msgReactRemoveMessageID, "message-id", "", "Message ID to remove reaction from (required)")
	msgReactRemoveCmd.Flags().StringVar(&msgReactRemoveReactionID, "reaction-id", "", "Reaction ID to remove (required)")

	// msg edit flags
	msgEditCmd.Flags().StringVar(&msgEditMessageID, "message-id", "", "Message ID to edit (required)")
	msgEditCmd.Flags().StringVar(&msgEditText, "text", "", "New message text (markdown-lite)")
	msgEditCmd.Flags().StringVar(&msgEditMsgType, "msg-type", "text", "Message type: text (default) or post (auto-upgraded when markdown/mentions are used)")
	msgEditCmd.Flags().StringVar(&msgEditAs, "as", "user", "Edit as 'user' (default, your identity) or 'bot'")
	msgRecallCmd.Flags().StringVar(&msgRecallAs, "as", "user", "Recall as 'user' (default, your identity) or 'bot'")

	// Register subcommands
	msgCmd.AddCommand(msgHistoryCmd)
	msgCmd.AddCommand(msgResourceCmd)
	msgCmd.AddCommand(msgSendCmd)
	msgCmd.AddCommand(msgEditCmd)
	msgCmd.AddCommand(msgReactCmd)
	msgCmd.AddCommand(msgRecallCmd)

	msgReactCmd.AddCommand(msgReactListCmd)
	msgReactCmd.AddCommand(msgReactRemoveCmd)
	msgReactCmd.AddCommand(msgReactEmojisCmd)
}
