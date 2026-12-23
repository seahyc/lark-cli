package cmd

import (
	"fmt"

	"github.com/yjwong/lark-cli/internal/api"
)

// defaultHistoryLimit is how many messages `msg history` returns for a chat
// when neither --limit nor --start bounds the read.
const defaultHistoryLimit = 20

var (
	msgGetAs     string
	msgGetThread bool
)

func init() {
	msgGetCmd.Flags().StringVar(&msgGetAs, "as", "user", "Read as 'user' (default) or 'bot'")
	msgGetCmd.Flags().BoolVar(&msgGetThread, "thread", false, "Return the whole thread the message is in")
}

// defaultHistoryWindow returns the cap to apply to an unbounded chat read, or 0
// to leave the read as asked. Threads are small and are read whole.
func defaultHistoryWindow(containerType string, limitSet bool, start string) int {
	if containerType != "chat" || limitSet || start != "" {
		return 0
	}
	return defaultHistoryLimit
}

// threadOfMessage resolves a message ID to the thread it belongs to.
func threadOfMessage(client *api.Client, messageID string, asUser bool) (string, error) {
	messages, err := client.GetMessages([]string{messageID}, asUser)
	if err != nil {
		return "", err
	}
	if len(messages) == 0 || messages[0].ThreadID == "" {
		return "", fmt.Errorf("message %s has no thread; read it with: lark msg get %s", messageID, messageID)
	}
	return messages[0].ThreadID, nil
}

// wholeThread returns every message of a thread, oldest first, root included.
func wholeThread(client *api.Client, threadID string, asUser bool) ([]api.Message, error) {
	list := client.ListMessages
	if asUser {
		list = client.ListMessagesAsUser
	}
	var all []api.Message
	opts := &api.ListMessagesOptions{PageSize: 50, SortType: "ByCreateTimeAsc"}
	for {
		page, more, next, err := list("thread", threadID, opts)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if !more || next == "" {
			return all, nil
		}
		opts.PageToken = next
	}
}
