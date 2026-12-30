package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestResolveMentionsEmailNameAndPassthrough(t *testing.T) {
	dir := newFakeDirectory()
	text := "Hi @{morgan@example.com}, @{Morgan Lee} and @{ou_keep} and @{all}: ping @{morgan@example.com}"
	got, mentions, err := resolveMentions(dir, text)
	if err != nil {
		t.Fatal(err)
	}
	want := "Hi @{ou_morgan}, @{ou_morgan} and @{ou_keep} and @{all}: ping @{ou_morgan}"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	// The repeated email is looked up once and reported once.
	if len(mentions) != 4 {
		t.Fatalf("mentions = %+v", mentions)
	}
	by := map[string]resolvedMention{}
	for _, m := range mentions {
		by[m.Input] = m
	}
	if m := by["morgan@example.com"]; m.ResolvedBy != "email" || m.OpenID != "ou_morgan" || m.Name != "Morgan Lee" {
		t.Fatalf("email mention = %+v", m)
	}
	if m := by["Morgan Lee"]; m.ResolvedBy != "name" || m.OpenID != "ou_morgan" {
		t.Fatalf("name mention = %+v", m)
	}
	if by["ou_keep"].ResolvedBy != "open_id" || by["all"].ResolvedBy != "all" {
		t.Fatalf("passthrough mentions = %+v", mentions)
	}
}

func TestResolveMentionsLeavesPlainTextAlone(t *testing.T) {
	dir := newFakeDirectory()
	for _, text := range []string{"no mentions", "email me at a@b.com", "unclosed @{morgan@example.com"} {
		got, mentions, err := resolveMentions(dir, text)
		if err != nil || got != text || len(mentions) != 0 {
			t.Fatalf("%q -> %q %v %v", text, got, mentions, err)
		}
	}
	if dir.searchCalls != 0 {
		t.Fatal("plain text must not trigger a directory search")
	}
}

func TestResolveMentionsFailsLoudly(t *testing.T) {
	dir := newFakeDirectory()
	cases := []struct {
		name, text, code, msg string
	}{
		{"unknown email", "Hi @{nobody@example.com}", "MENTION_NOT_FOUND", "nobody@example.com"},
		{"unknown name", "Hi @{Zzz Nobody}", "MENTION_NOT_FOUND", "Zzz Nobody"},
		{"ambiguous name", "Hi @{Alex}", "AMBIGUOUS_MENTION", "2 people match"},
		{"empty", "Hi @{}", "MENTION_EMPTY", "empty"},
		{"blank", "Hi @{  }", "MENTION_EMPTY", "empty"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := resolveMentions(dir, c.text)
			var re *recipientError
			if !errors.As(err, &re) {
				t.Fatalf("want recipientError, got %v", err)
			}
			if re.Code != c.code || !strings.Contains(re.Message, c.msg) {
				t.Fatalf("got %s: %s", re.Code, re.Message)
			}
		})
	}
}

func TestResolveMentionsReportsLookupErrors(t *testing.T) {
	dir := newFakeDirectory()
	dir.searchErr = errors.New("boom")
	_, _, err := resolveMentions(dir, "Hi @{Morgan Lee}")
	var re *recipientError
	if !errors.As(err, &re) || re.Code != "API_ERROR" || !strings.Contains(re.Message, "@{Morgan Lee}") {
		t.Fatalf("got %v", err)
	}
}

func postAtIDs(t *testing.T, content string) []string {
	t.Helper()
	var post map[string]struct {
		Content [][]map[string]interface{} `json:"content"`
	}
	if err := json.Unmarshal([]byte(content), &post); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, line := range post["en_us"].Content {
		for _, el := range line {
			if el["tag"] == "at" {
				ids = append(ids, el["user_id"].(string))
			}
		}
	}
	return ids
}

// The reported bug: an email inside @{...} produced {"tag":"at","user_id":""}
// after Lark rejected it. After resolution the post carries the open_id.
func TestMentionEmailEndsUpAsOpenIDInPost(t *testing.T) {
	dir := newFakeDirectory()
	text, _, err := resolveMentions(dir, "Hi @{morgan@example.com} please look")
	if err != nil {
		t.Fatal(err)
	}
	content, err := buildMarkdownPostContent(text)
	if err != nil {
		t.Fatal(err)
	}
	ids := postAtIDs(t, content)
	if len(ids) != 1 || ids[0] != "ou_morgan" {
		t.Fatalf("at ids = %v", ids)
	}
	if strings.Contains(content, `"user_id":""`) {
		t.Fatal("empty mention in content")
	}
}

// Callers that skip the resolver (or an unresolvable token) cannot produce an
// empty mention: the builder itself refuses it.
func TestBuildPostRefusesUnresolvedMention(t *testing.T) {
	for _, text := range []string{"Hi @{priya@example.com}", "Hi @{Priya Nair}", "Hi @{}", "line one\nHi @{x y}"} {
		if _, err := buildMarkdownPostContent(text); err == nil || !strings.Contains(err.Error(), "not an open_id") {
			t.Fatalf("%q: err = %v", text, err)
		}
		if _, err := buildMarkdownPostContentWithImages("{{image}}Hi @{a@b.c}", []string{"img_1"}); err == nil {
			t.Fatalf("image path accepted unresolved mention")
		}
	}
	for _, text := range []string{"Hi @{ou_abc}", "Hi @{all}", "Hi @{on_abc}", "Hi @{3e3cf96b}"} {
		if _, err := buildMarkdownPostContent(text); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
	}
}

func TestDryRunReportsMentions(t *testing.T) {
	dir := newFakeDirectory()
	text, mentions, err := resolveMentions(dir, "Hi @{morgan@example.com}")
	if err != nil {
		t.Fatal(err)
	}
	report := buildSendDryRun(dir, sendDryRunInput{
		Recipient:     &sendRecipient{Input: "oc_x", ResolvedBy: "chat_id", ReceiveIDType: "chat_id", ReceiveID: "oc_x"},
		ReceiveIDType: "chat_id", ReceiveID: "oc_x", MsgType: "post", Text: text, Mentions: mentions,
	})
	if len(report.Message.Mentions) != 1 || report.Message.Mentions[0].OpenID != "ou_morgan" {
		t.Fatalf("mentions = %+v", report.Message.Mentions)
	}

	_, _, mErr := resolveMentions(dir, "Hi @{nobody@example.com}")
	report = buildSendDryRun(dir, sendDryRunInput{
		Recipient:     &sendRecipient{Input: "oc_x", ResolvedBy: "chat_id", ReceiveIDType: "chat_id", ReceiveID: "oc_x"},
		ReceiveIDType: "chat_id", ReceiveID: "oc_x", MsgType: "post", Text: "Hi", MentionErr: mErr,
	})
	if report.OK || len(report.Problems) == 0 || !strings.Contains(report.Problems[0], "nobody@example.com") {
		t.Fatalf("dry run should fail: %+v", report)
	}
}
