package api

import (
	"encoding/json"
	"testing"
)

var commentElements = []CommentElement{
	{CommentMention, "ou_1"},
	{CommentText, " a<b && c &lt; "},
	{CommentLink, "https://x.larksuite.com/docx/A?a=1&b=2"},
}

func assertJSON(t *testing.T, got any, want string) {
	t.Helper()
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	norm, _ := json.Marshal(w)
	if string(raw) != string(norm) {
		t.Fatalf("got  %s\nwant %s", raw, norm)
	}
}

func TestNewCommentBody(t *testing.T) {
	assertJSON(t, newCommentBody(commentElements, "doxlg1"), `{
		"file_type":"docx",
		"anchor":{"block_id":"doxlg1"},
		"reply_elements":[
			{"type":"mention_user","mention_user":"ou_1"},
			{"type":"text","text":" a&lt;b &amp;&amp; c &amp;lt; "},
			{"type":"link","link":"https://x.larksuite.com/docx/A?a=1&b=2"}]}`)
}

func TestNewCommentBodyWholeDocumentHasNoAnchor(t *testing.T) {
	if _, ok := newCommentBody(commentElements, "")["anchor"]; ok {
		t.Fatal("a whole-document comment must not carry an anchor")
	}
}

func TestCommentReplyBody(t *testing.T) {
	assertJSON(t, commentReplyBody(commentElements), `{"content":{"elements":[
		{"type":"person","person":{"user_id":"ou_1"}},
		{"type":"text_run","text_run":{"text":" a&lt;b &amp;&amp; c &amp;lt; "}},
		{"type":"docs_link","docs_link":{"url":"https://x.larksuite.com/docx/A?a=1&b=2"}}]}}`)
}
