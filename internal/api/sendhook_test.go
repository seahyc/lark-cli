package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/yjwong/lark-cli/internal/config"
)

func TestSendEventOf(t *testing.T) {
	body := []byte(`{"receive_id":"oc_1","msg_type":"text","content":"{}"}`)
	for _, c := range []struct {
		method, path string
		ok           bool
		parent       string
	}{
		{"POST", "/im/v1/messages?receive_id_type=chat_id", true, ""},
		{"post", "/open-apis/im/v1/messages?receive_id_type=chat_id", true, ""},
		{"POST", "https://open.larksuite.com/open-apis/im/v1/messages/om_1/reply", true, "om_1"},
		{"GET", "/im/v1/messages", false, ""},
		{"POST", "/im/v1/messages/om_1/reactions", false, ""},
		{"POST", "/im/v1/messages/merge_forward", false, ""},
		{"POST", "/calendar/v4/calendars", false, ""},
	} {
		ev, ok := sendEventOf(c.method, c.path, body)
		if ok != c.ok || ev.ParentID != c.parent {
			t.Errorf("%s %s: %v %+v", c.method, c.path, ok, ev)
		}
	}
}

// withHook configures a hook that logs what it reads and exits with status.
func withHook(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	hook := filepath.Join(dir, "hook")
	log := filepath.Join(dir, "log")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ncat >> "+log+"; echo >> "+log+"\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("hooks:\n  bot_send: "+hook+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	viper.Reset()
	t.Setenv("LARK_CONFIG_DIR", dir)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("hooks:\n  bot_send: \"\"\n"), 0o600)
		config.Init()
	})
	return log
}

const sendPath = "/im/v1/messages?receive_id_type=chat_id"

func TestSendHookSeesBothSides(t *testing.T) {
	log := withHook(t, "exit 0")
	after, err := beforeSend("POST", sendPath, []byte(`{"receive_id":"oc_1","msg_type":"text","content":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	after([]byte(`{"code":230002,"msg":"not in chat"}`)) // nothing was sent
	after([]byte(`{"code":0,"data":{"message_id":"om_2","chat_id":"oc_1","root_id":"om_1"}}`))
	raw, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("hook ran %d times: %s", len(lines), raw)
	}
	var ev SendEvent
	if err := json.Unmarshal([]byte(lines[1]), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Event != "after_send" || ev.MessageID != "om_2" || ev.RootID != "om_1" || ev.Content != "hi" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestSendHookRefusesOnlyWithItsStatus(t *testing.T) {
	withHook(t, "echo 'another session has it' >&2; exit 3")
	if _, err := beforeSend("POST", sendPath, nil); err == nil || !strings.Contains(err.Error(), "another session has it") {
		t.Fatalf("err = %v", err)
	}
	if _, err := beforeSend("POST", "/im/v1/messages/om_1/reactions", nil); err != nil {
		t.Fatalf("the hook ran for something that is not a send: %v", err)
	}
	withHook(t, "exit 1")
	if _, err := beforeSend("POST", sendPath, nil); err != nil {
		t.Fatalf("a broken hook stopped a send: %v", err)
	}
}

func TestCommentEventOf(t *testing.T) {
	for _, c := range []struct {
		path           string
		ok             bool
		token, comment string
		fileType       string
	}{
		{"/drive/v1/files/doxTok/new_comments", true, "doxTok", "", "docx"},
		{"/open-apis/drive/v1/files/bascTok/comments?file_type=bitable", true, "bascTok", "", "bitable"},
		{"/drive/v1/files/doxTok/comments/c1/replies?file_type=docx", true, "doxTok", "c1", "docx"},
		{"/drive/v1/files/doxTok/comments/batch_query?file_type=docx", false, "", "", ""},
		{"/drive/v1/files/doxTok/subscribe", false, "", "", ""},
		{"/drive/v1/files/doxTok/comments/c1/replies/r1", false, "", "", ""},
	} {
		ev, ok := sendEventOf("POST", c.path, []byte(`{}`))
		if ok != c.ok || (ok && (ev.Kind != "comment" || ev.FileToken != c.token || ev.CommentID != c.comment || ev.FileType != c.fileType)) {
			t.Errorf("%s: %v %+v", c.path, ok, ev)
		}
	}
}

func TestSendHookSeesComments(t *testing.T) {
	log := withHook(t, "exit 0")
	after, err := beforeSend("POST", "/drive/v1/files/doxTok/comments/c1/replies?file_type=docx", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	after([]byte(`{"code":0,"data":{"reply_id":"r9"}}`))
	after2, _ := beforeSend("POST", "/drive/v1/files/doxTok/new_comments", []byte(`{}`))
	after2([]byte(`{"code":0,"data":{"comment_id":"c2","reply_id":"r10"}}`))
	raw, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 4 {
		t.Fatalf("hook ran %d times: %s", len(lines), raw)
	}
	var reply, created SendEvent
	_ = json.Unmarshal([]byte(lines[1]), &reply)
	_ = json.Unmarshal([]byte(lines[3]), &created)
	if reply.Event != "after_send" || reply.CommentID != "c1" || reply.ReplyID != "r9" || reply.FileToken != "doxTok" {
		t.Fatalf("reply: %+v", reply)
	}
	if created.CommentID != "c2" || created.ReplyID != "r10" || created.Kind != "comment" {
		t.Fatalf("created: %+v", created)
	}
}

func TestCommentHookRefuses(t *testing.T) {
	withHook(t, "echo held >&2; exit 3")
	if _, err := beforeSend("POST", "/drive/v1/files/doxTok/comments/c1/replies?file_type=docx", []byte(`{}`)); err == nil ||
		!strings.Contains(err.Error(), "held") {
		t.Fatalf("not refused: %v", err)
	}
}
