package cmd

import (
	"strings"
	"testing"
)

func TestDraftBuildMatchesSend(t *testing.T) {
	var l larkMessenger
	for text, want := range map[string]string{
		"plain":                    `text {"text":"plain"}`,
		"two\nlines, 2*3*4":        `text {"text":"two\nlines, 2*3*4"}`,
		`C:\new is a path, not \n`: `text {"text":"C:\\new is a path, not \\n"}`,
	} {
		msgType, content, err := l.Build(text, nil)
		if got := msgType + " " + content; err != nil || got != want {
			t.Errorf("%q: %s, %v", text, got, err)
		}
	}
	for text, want := range map[string]string{
		"**bold**":              `"style":["bold"]`,
		"@{ou_x} hi":            `{"tag":"at","user_id":"ou_x"}`,
		"[site](https://a.com)": `"href":"https://a.com"`,
	} {
		if msgType, content, err := l.Build(text, nil); err != nil || msgType != "post" || !strings.Contains(content, want) {
			t.Errorf("%q: %s %s, %v", text, msgType, content, err)
		}
	}
	if msgType, content, err := l.Build("a\n{{image}}\nb", []string{"sha256:1"}); err != nil || msgType != "post" || !strings.Contains(content, `[{"tag":"text","text":"a"}],[{"image_key":"sha256:1","tag":"img"}],[{"tag":"text","text":"b"}]`) {
		t.Errorf("%s %s, %v", msgType, content, err)
	}
	if _, _, err := l.Build("@{Somebody} hi", nil); err == nil {
		t.Error("an unresolved mention was built")
	}
}
