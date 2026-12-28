package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/yjwong/lark-cli/internal/config"
)

// Send hooks: a command of the user's own, run around every message sent as
// the bot, whichever command sends it (msg send, dm, doc comment, api), and
// around every document comment or comment reply it posts. Set in config.yaml:
//
//	hooks:
//	  bot_send: ~/.local/bin/my-hook
//
// It runs through sh with a SendEvent as JSON on stdin, first "before_send",
// then "after_send" with the sent message's ids. Exit status 3 before a send
// refuses it, and the hook's stderr is the reason. Any other failure, or a hook
// slower than sendHookTimeout, only warns: a broken hook does not stop sends.

const (
	sendHookTimeout = 15 * time.Second
	sendHookRefused = 3
)

// SendEvent is what a send hook reads.
type SendEvent struct {
	Event         string `json:"event"`
	AppID         string `json:"app_id"`
	ReceiveIDType string `json:"receive_id_type,omitempty"`
	ReceiveID     string `json:"receive_id,omitempty"`
	// ParentID is the message replied to.
	ParentID string `json:"parent_id,omitempty"`
	MsgType  string `json:"msg_type,omitempty"`
	Content  string `json:"content,omitempty"`
	// After a send:
	MessageID string `json:"message_id,omitempty"`
	RootID    string `json:"root_id,omitempty"`
	ThreadID  string `json:"thread_id,omitempty"`
	ChatID    string `json:"chat_id,omitempty"`
	// A document comment (Kind "comment"): the file, and the thread it is in
	// (CommentID; for a new comment, known only after it is sent) and its own
	// reply id (after). ParentID is empty: a comment thread has no parent message.
	Kind      string `json:"kind,omitempty"`
	FileToken string `json:"file_token,omitempty"`
	FileType  string `json:"file_type,omitempty"`
	CommentID string `json:"comment_id,omitempty"`
	ReplyID   string `json:"reply_id,omitempty"`
}

// sendEventOf reads a request that sends or replies to a message; ok is false
// for any other request.
func sendEventOf(method, path string, body []byte) (SendEvent, bool) {
	var ev SendEvent
	if !strings.EqualFold(method, "POST") {
		return ev, false
	}
	u, err := url.Parse(path)
	if err != nil {
		return ev, false
	}
	p := strings.TrimPrefix(strings.TrimSuffix(u.Path, "/"), "/open-apis")
	if file, ok := strings.CutPrefix(p, "/drive/v1/files/"); ok {
		return commentEventOf(file, u.Query().Get("file_type"))
	}
	rest, ok := strings.CutPrefix(p, "/im/v1/messages")
	if !ok {
		return ev, false
	}
	if rest != "" {
		id, isReply := strings.CutSuffix(strings.TrimPrefix(rest, "/"), "/reply")
		if !isReply || id == "" || strings.Contains(id, "/") {
			return ev, false
		}
		ev.ParentID = id
	}
	var req struct {
		ReceiveID string `json:"receive_id"`
		MsgType   string `json:"msg_type"`
		Content   string `json:"content"`
	}
	_ = json.Unmarshal(body, &req)
	ev.ReceiveIDType, ev.ReceiveID = u.Query().Get("receive_id_type"), req.ReceiveID
	ev.MsgType, ev.Content = req.MsgType, req.Content
	return ev, true
}

// commentEventOf reads the path after /drive/v1/files/ of a request that
// comments on a document: <token>/new_comments, <token>/comments (a new
// thread), or <token>/comments/<id>/replies.
func commentEventOf(rest, fileType string) (SendEvent, bool) {
	ev := SendEvent{Kind: "comment", FileType: fileType}
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 2 && (parts[1] == "new_comments" || parts[1] == "comments"):
	case len(parts) == 4 && parts[1] == "comments" && parts[3] == "replies" && parts[2] != "":
		ev.CommentID = parts[2]
	default:
		return SendEvent{}, false
	}
	if parts[0] == "" {
		return SendEvent{}, false
	}
	ev.FileToken = parts[0]
	if ev.FileType == "" && parts[1] == "new_comments" {
		ev.FileType = "docx"
	}
	return ev, true
}

// beforeSend runs the hook before a send; an error refuses it. The returned
// function reports the response once the message is out.
func beforeSend(method, path string, body []byte) (func(response []byte), error) {
	none := func([]byte) {}
	hook := config.GetBotSendHook()
	if hook == "" {
		return none, nil
	}
	ev, ok := sendEventOf(method, path, body)
	if !ok {
		return none, nil
	}
	ev.Event, ev.AppID = "before_send", config.GetAppID()
	if err := runSendHook(hook, ev); err != nil {
		return none, err
	}
	return func(response []byte) {
		var resp struct {
			Code int `json:"code"`
			Data struct {
				MessageID string `json:"message_id"`
				RootID    string `json:"root_id"`
				ThreadID  string `json:"thread_id"`
				ChatID    string `json:"chat_id"`
				CommentID string `json:"comment_id"`
				ReplyID   string `json:"reply_id"`
				ReplyList struct {
					Replies []struct {
						ReplyID string `json:"reply_id"`
					} `json:"replies"`
				} `json:"reply_list"`
			} `json:"data"`
		}
		if json.Unmarshal(response, &resp) != nil || resp.Code != 0 {
			return
		}
		if ev.Kind == "comment" {
			if ev.CommentID == "" {
				ev.CommentID = resp.Data.CommentID
			}
			ev.ReplyID = resp.Data.ReplyID
			if ev.ReplyID == "" && len(resp.Data.ReplyList.Replies) > 0 {
				ev.ReplyID = resp.Data.ReplyList.Replies[0].ReplyID
			}
			if ev.CommentID == "" || ev.ReplyID == "" {
				return
			}
			ev.Event = "after_send"
			_ = runSendHook(hook, ev)
			return
		}
		if resp.Data.MessageID == "" {
			return
		}
		ev.Event = "after_send"
		ev.MessageID, ev.RootID, ev.ThreadID, ev.ChatID = resp.Data.MessageID, resp.Data.RootID, resp.Data.ThreadID, resp.Data.ChatID
		_ = runSendHook(hook, ev)
	}, nil
}

// runSendHook returns an error only when the hook refuses the send.
func runSendHook(hook string, ev SendEvent) error {
	in, err := json.Marshal(ev)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), sendHookTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", hook)
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(in), &stderr
	err = cmd.Run()
	said := strings.TrimSpace(stderr.String())
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == sendHookRefused && ev.Event == "before_send" {
		if said == "" {
			said = "no reason given"
		}
		return fmt.Errorf("not sent: the bot_send hook refused it: %s", said)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: the bot_send hook failed (%s): %v\n", ev.Event, err)
	}
	if said != "" {
		fmt.Fprintln(os.Stderr, said)
	}
	return nil
}

// CheckBotReply asks the send hook whether this session may reply to a message,
// for a reply that somebody else sends later.
func CheckBotReply(chatID, parentID string) error {
	hook := config.GetBotSendHook()
	if hook == "" || parentID == "" {
		return nil
	}
	return runSendHook(hook, SendEvent{Event: "before_send", AppID: config.GetAppID(), ReceiveIDType: "chat_id", ReceiveID: chatID, ParentID: parentID})
}
