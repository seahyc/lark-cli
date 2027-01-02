package cmd

import (
	"cmp"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yjwong/lark-cli/internal/api"
	"github.com/yjwong/lark-cli/internal/config"
)

// Lark's "Also send to group" has no API, so the thread reply is forwarded to its
// own group.

type messageForwarder interface {
	ForwardMessage(messageID, receiveIDType, receiveID, key string, asUser bool) (*api.SendMessageResponse, error)
}

var groupCopyPause = 2 * time.Second

// forwardToGroup tries again when it fails: the message id as the key makes a repeat harmless.
func forwardToGroup(client messageForwarder, messageID, chatID string, asUser bool) (string, error) {
	var err error
	for try := range 3 {
		time.Sleep(time.Duration(try) * groupCopyPause)
		var resp *api.SendMessageResponse
		if resp, err = client.ForwardMessage(messageID, "chat_id", chatID, messageID, asUser); err == nil {
			return resp.Data.MessageID, nil
		}
	}
	return "", err
}

// sentOutput reports a sent message, after forwarding it with --also-to-group.
func sentOutput(client messageForwarder, resp *api.SendMessageResponse, asUser bool) api.OutputSendMessage {
	out := api.OutputSendMessage{
		Success:    true,
		MessageID:  resp.Data.MessageID,
		ChatID:     resp.Data.ChatID,
		CreateTime: formatMessageTime(resp.Data.CreateTime),
	}
	if msgSendAlso {
		var err error
		if out.ForwardedMessageID, err = forwardToGroup(client, out.MessageID, out.ChatID, asUser); err != nil {
			out.GroupCopyError = fmt.Sprintf("The reply is in the thread; do not send it again. The copy to the group failed: %v. Check the group, then run: lark msg forward --message-id %s --to %s --as %s",
				err, out.MessageID, out.ChatID, identityName(asUser))
		}
	}
	return out
}

func exitWithoutGroupCopy(sent ...api.OutputSendMessage) {
	failed := false
	for _, m := range sent {
		if m.GroupCopyError != "" {
			fmt.Fprintln(os.Stderr, "error: "+m.GroupCopyError)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

// ownThread is a thread the sender started.
type ownThread struct{ MessageID, Line string }

type messageLister func(containerIDType, containerID string, opts *api.ListMessagesOptions) ([]api.Message, bool, string, error)

// recentOwnThreads finds up to three threads that sender started in a chat in the last
// seven days, newest first. It is a hint: what cannot be read is left out.
func recentOwnThreads(list messageLister, chatID, sender string) (found []ownThread) {
	opts := &api.ListMessagesOptions{SortType: "ByCreateTimeDesc", PageSize: 50, StartTime: fmt.Sprint(time.Now().AddDate(0, 0, -7).Unix())}
	for range 4 {
		messages, more, next, err := list("chat", chatID, opts)
		if err != nil {
			return found
		}
		for _, m := range messages {
			if m.ThreadID == "" || m.RootID != "" || m.ParentID != "" || m.Deleted || m.Sender == nil || m.Sender.ID != sender {
				continue
			}
			line, _, _ := strings.Cut(strings.TrimSpace(extractMessageText(m)), "\n")
			if short := []rune(line); len(short) > 80 {
				line = string(short[:80]) + "…"
			}
			if found = append(found, ownThread{m.MessageID, cmp.Or(line, "("+m.MsgType+")")}); len(found) == 3 {
				return found
			}
		}
		if !more || next == "" {
			break
		}
		opts.PageToken = next
	}
	return found
}

// ownThreadsWithin is recentOwnThreads, or nothing when Lark is slow.
func ownThreadsWithin(limit time.Duration, client *api.Client, chatID, sender string, asUser bool) []ownThread {
	list := client.ListMessages
	if asUser {
		list = client.ListMessagesAsUser
	}
	found := make(chan []ownThread, 1)
	go func() { found <- recentOwnThreads(list, chatID, sender) }()
	select {
	case threads := <-found:
		return threads
	case <-time.After(limit):
		return nil
	}
}

func threadHint(threads []ownThread) string {
	if len(threads) == 0 {
		return ""
	}
	out := "This is a new message in the group. The same sender recently started these threads there:\n"
	for _, t := range threads {
		out += fmt.Sprintf("  %s  %s\n", t.MessageID, t.Line)
	}
	return out + "If this updates one of these, use --parent-id <id>, plus --also-to-group when everyone should see it."
}

// draftThreadHint looks while the draft is being added.
func draftThreadHint(chatID string) <-chan string {
	hint := make(chan string, 1)
	go func() {
		hint <- threadHint(ownThreadsWithin(8*time.Second, api.NewClient(), chatID, config.GetAppID(), false))
	}()
	return hint
}
