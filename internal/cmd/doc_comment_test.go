package cmd

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/yjwong/lark-cli/internal/api"
)

func textEl(s string) api.CommentElement { return api.CommentElement{Type: api.CommentText, Value: s} }
func mentionEl(s string) api.CommentElement {
	return api.CommentElement{Type: api.CommentMention, Value: s}
}
func linkEl(s string) api.CommentElement { return api.CommentElement{Type: api.CommentLink, Value: s} }

func TestBuildCommentElements(t *testing.T) {
	const doc = "https://example.sg.larksuite.com/base/Abc1?table=tbl1&record=rec1"
	for _, c := range []struct {
		name, in string
		reply    bool
		want     []api.CommentElement
	}{
		{"plain", "a\nb", false, []api.CommentElement{textEl("a\nb")}},
		{"mention and link", "@{ou_1}, see " + doc + ". Ok?", false,
			[]api.CommentElement{mentionEl("ou_1"), textEl(", see "), linkEl(doc), textEl(". Ok?")}},
		{"only a link", "https://example.com", false, []api.CommentElement{linkEl("https://example.com")}},
		{"brackets", "(https://example.com/a) https://en.wikipedia.org/wiki/A_(b)", false,
			[]api.CommentElement{textEl("("), linkEl("https://example.com/a"), textEl(") "), linkEl("https://en.wikipedia.org/wiki/A_(b)")}},
		{"full-width punctuation", "看https://example.com/a，好", false,
			[]api.CommentElement{textEl("看"), linkEl("https://example.com/a"), textEl("，好")}},
		{"link touching a mention", "https://example.com/@{ou_1}", false,
			[]api.CommentElement{linkEl("https://example.com/"), mentionEl("ou_1")}},
		{"no host", "http://. x", false, []api.CommentElement{textEl("http://. x")}},
		{"reply keeps other URLs as text", "a https://example.com/x b " + doc, true,
			[]api.CommentElement{textEl("a https://example.com/x b "), linkEl(doc)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := buildCommentElements(c.in, c.reply)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestBuildCommentElementsLimits(t *testing.T) {
	if _, err := buildCommentElements(strings.Repeat("好", api.MaxCommentRunes), false); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if _, err := buildCommentElements(strings.Repeat("好", api.MaxCommentRunes+1), false); err == nil {
		t.Fatal("over the character limit must fail")
	}
	many := strings.Repeat("@{ou_1}", api.MaxCommentReplyElements+1)
	if _, err := buildCommentElements(many, true); err == nil {
		t.Fatal("over the reply element limit must fail")
	}
	if _, err := buildCommentElements("@{all} hi", false); err == nil {
		t.Fatal("@{all} is not a person and must fail")
	}
}

func TestIsLarkDocURL(t *testing.T) {
	for u, want := range map[string]bool{
		"https://example.sg.larksuite.com/docx/Abc": true,
		"https://x.feishu.cn/wiki/Abc":              true,
		"https://evil-larksuite.com/docx/Abc":       false,
		"https://larksuite.com.evil.com/docx/Abc":   false,
		"https://example.sg.larksuite.com/calendar": false,
	} {
		if got := isLarkDocURL(u); got != want {
			t.Errorf("%s = %v", u, got)
		}
	}
}

func commentTestBlocks() []api.DocumentBlock {
	tb := func(s string) *api.TextBlock {
		return &api.TextBlock{Elements: []api.TextElement{{TextRun: &api.TextRun{Content: s}}}}
	}
	return []api.DocumentBlock{
		{BlockID: "doc", BlockType: 1, Page: tb("Streaming plan"), Children: []string{"b1", "b2", "b3"}},
		{BlockID: "b1", BlockType: 2, ParentID: "doc", Text: tb("Move  Streaming first")},
		{BlockID: "b2", BlockType: 2, ParentID: "doc", Text: tb("Batch moves after streaming")},
		{BlockID: "b3", BlockType: 27, ParentID: "doc"},
	}
}

func TestFindCommentBlock(t *testing.T) {
	blocks := commentTestBlocks()
	for _, c := range []struct{ name, block, at, want, code string }{
		{"one match, case and spacing ignored", "", "move streaming", "b1", ""},
		{"by ID", "b2", "", "b2", ""},
		{"by ID, no text", "b3", "", "b3", ""},
		{"several", "", "streaming", "", "AMBIGUOUS_PARAGRAPH"},
		{"title is not a paragraph", "", "streaming plan", "", "NOT_FOUND"},
		{"unknown ID", "nope", "", "", "NOT_FOUND"},
		{"document ID", "doc", "", "", "NOT_FOUND"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := findCommentBlock(blocks, c.block, c.at)
			if c.code == "" {
				if err != nil || got.BlockID != c.want {
					t.Fatalf("got %+v, %v", got, err)
				}
				return
			}
			var te *commentTargetError
			if !errors.As(err, &te) || te.Code != c.code {
				t.Fatalf("err = %v", err)
			}
			if c.code == "AMBIGUOUS_PARAGRAPH" && (te.Matches != 2 || len(te.Candidates) != 2 || te.Candidates[0].BlockID != "b1") {
				t.Fatalf("candidates = %+v", te)
			}
		})
	}
}

func TestFindReplyTarget(t *testing.T) {
	comments := []api.DocumentComment{{CommentID: "1"}, {CommentID: "2", IsWhole: true}, {CommentID: "3", IsSolved: true}}
	if c, err := findReplyTarget(comments, "1"); err != nil || c.CommentID != "1" {
		t.Fatalf("got %+v, %v", c, err)
	}
	for id, code := range map[string]string{"2": "REPLY_NOT_ALLOWED", "3": "REPLY_NOT_ALLOWED", "4": "NOT_FOUND"} {
		var te *commentTargetError
		if _, err := findReplyTarget(comments, id); !errors.As(err, &te) || te.Code != code {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestCommentReportDescribePeople(t *testing.T) {
	dir := newFakeDirectory()
	bot := func() (string, error) { return "Helper", nil }
	r := commentReport{Identity: sendIdentity{As: "bot"}, Mentions: []resolvedMention{{OpenID: "ou_morgan"}, {OpenID: "ou_unknown"}}}
	r.describePeople(dir, bot)
	if r.Identity.Name != "Helper" || r.Mentions[0].Name != "Morgan Lee" || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "ou_unknown") {
		t.Fatalf("report = %+v", r)
	}
	u := commentReport{Identity: sendIdentity{As: "user"}}
	u.describePeople(dir, bot)
	if u.Identity.OpenID != "ou_self" {
		t.Fatalf("identity = %+v", u.Identity)
	}
}
