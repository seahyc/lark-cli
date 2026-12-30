package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yjwong/lark-cli/internal/config"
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

func TestDraftCallGivesTheForwarderThisCallersKey(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.Write([]byte(`{}`))
	}))
	defer server.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "token")
	if err := os.WriteFile(file, []byte("page-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LARK_CONFIG_DIR", dir)
	t.Setenv("LARK_API_KEY", "door-key")
	for apiBase, want := range map[string]string{
		server.URL + "/open-apis":  "Bearer door-key",
		server.URL + "0/open-apis": "Bearer page-token", // another port
		"":                         "Bearer page-token",
	} {
		t.Setenv("LARK_API_BASE_URL", apiBase)
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("drafts:\n  url: "+server.URL+"\n  token_file: "+file+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := config.Init(); err != nil {
			t.Fatal(err)
		}
		var reply struct{}
		if err := draftCall("GET", "/agent/drafts", nil, &reply); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("api base %q: sent %q, want %q", apiBase, got, want)
		}
	}
}
