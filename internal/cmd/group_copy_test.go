package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/yjwong/lark-cli/internal/api"
)

type fakeForwarder struct {
	fail  int // how many calls fail
	calls []string
}

func (f *fakeForwarder) ForwardMessage(messageID, receiveIDType, receiveID, key string, _ bool) (*api.SendMessageResponse, error) {
	f.calls = append(f.calls, strings.Join([]string{messageID, receiveIDType, receiveID, key}, " "))
	if len(f.calls) <= f.fail {
		return nil, errors.New("timeout")
	}
	resp := &api.SendMessageResponse{}
	resp.Data.MessageID = "om_copy"
	return resp, nil
}

func TestSentOutputCopiesToTheGroupOfTheReply(t *testing.T) {
	pause := groupCopyPause
	t.Cleanup(func() { groupCopyPause, msgSendAlso = pause, false })
	groupCopyPause = 0
	resp := &api.SendMessageResponse{}
	resp.Data.MessageID, resp.Data.ChatID = "om_reply", "oc_real"

	f := &fakeForwarder{}
	if out := sentOutput(f, resp, false); len(f.calls) != 0 || out.ForwardedMessageID != "" {
		t.Fatal("copied without the flag", out)
	}
	msgSendAlso = true
	f.fail = 1
	out := sentOutput(f, resp, false)
	if out.ForwardedMessageID != "om_copy" || out.GroupCopyError != "" || len(f.calls) != 2 || f.calls[0] != "om_reply chat_id oc_real om_reply" || f.calls[1] != f.calls[0] {
		t.Fatal(out, f.calls)
	}
	out = sentOutput(&fakeForwarder{fail: 9}, resp, true)
	if !out.Success || out.MessageID != "om_reply" || !strings.Contains(out.GroupCopyError, "lark msg forward --message-id om_reply --to oc_real --as user") {
		t.Fatal(out)
	}
}

func TestRecentOwnThreads(t *testing.T) {
	said := func(id, sender, thread, root, text string) api.Message {
		return api.Message{MessageID: id, ThreadID: thread, RootID: root, MsgType: "text", Sender: &api.MessageSender{ID: sender}, Body: &api.MessageBody{Content: `{"text":"` + text + `"}`}}
	}
	pages := 0
	list := func(kind, chat string, opts *api.ListMessagesOptions) ([]api.Message, bool, string, error) {
		if pages++; pages == 2 {
			return []api.Message{said("om_5", "cli_bot", "omt_5", "", "Second page")}, true, "p3", nil
		} else if pages > 2 {
			return nil, false, "", errors.New("down")
		}
		return []api.Message{
			said("om_1", "cli_bot", "omt_1", "", `Recap\nmore`),
			said("om_2", "cli_bot", "", "", "No thread"),
			said("om_3", "ou_ann", "omt_3", "", "Another sender"),
			said("om_4", "cli_bot", "omt_3", "om_3", "A reply"),
		}, true, "p2", nil
	}
	got := recentOwnThreads(list, "oc_1", "cli_bot")
	if len(got) != 2 || got[0] != (ownThread{"om_1", "Recap"}) || got[1].MessageID != "om_5" {
		t.Fatal(got)
	}
	if threadHint(nil) != "" || !strings.Contains(threadHint(got), "om_1  Recap\n") {
		t.Fatal(threadHint(got))
	}
}

func TestDryRunNamesRecentThreadsOnlyForANewGroupMessage(t *testing.T) {
	dir := newFakeDirectory()
	dir.threads = map[string][]ownThread{"oc_group cli_test": {{"om_1", "Recap"}}}
	rcpt, _ := resolveSendRecipient(dir, "oc_group", "")
	in := sendDryRunInput{Recipient: rcpt, ReceiveIDType: "chat_id", ReceiveID: "oc_group", MsgType: "text", Text: "hi"}
	r := buildSendDryRun(dir, in)
	if !r.OK || !strings.Contains(strings.Join(r.Warnings, "\n"), "om_1  Recap") {
		t.Fatal(r.Warnings)
	}
	in.ParentID, in.AlsoToGroup = "om_1", true
	r = buildSendDryRun(dir, in)
	if words := strings.Join(r.Warnings, "\n"); strings.Contains(words, "Recap") || !strings.Contains(words, "whole group") || !r.Message.AlsoToGroup {
		t.Fatal(r.Warnings)
	}
}
