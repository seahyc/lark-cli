package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yjwong/lark-cli/internal/config"
)

func TestAForwarderGetsTheCallsAndNoToken(t *testing.T) {
	var auths, paths []string
	forwarder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auths, paths = append(auths, r.Header.Get("Authorization")), append(paths, r.URL.Path)
		w.Write([]byte(`{"code":0}`))
	}))
	defer forwarder.Close()
	dir := t.TempDir()
	t.Setenv("LARK_CONFIG_DIR", dir)
	t.Setenv("LARK_API_BASE_URL", forwarder.URL+"/lark/")
	t.Setenv("LARK_API_KEY", "door-key")
	// A token left here from before must not leave the machine.
	if err := os.WriteFile(filepath.Join(dir, "tokens.json"), []byte(`{"access_token":"left-over","expires_at":"2099-01-01T00:00:00Z"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	c := NewClient()
	if err := c.doRequest("GET", "/docx/v1/documents/x", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DoRawRequest("GET", "/open-apis/im/v1/chats", nil, nil, nil, true, ""); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths, " "); got != "/lark/docx/v1/documents/x /lark/im/v1/chats" {
		t.Fatalf("called %q", got)
	}
	for _, a := range auths {
		if a != "Bearer door-key" {
			t.Fatal("the forwarder did not get this caller's key, and only that")
		}
	}
	if _, err := c.DoRawRequest("GET", "/im/v1/chats", nil, nil, nil, false, ""); err == nil || !strings.Contains(err.Error(), "no bot identity") {
		t.Fatalf("a bot call: %v", err)
	}
	if len(paths) != 2 {
		t.Fatal("the bot call left this machine")
	}
}
