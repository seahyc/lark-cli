package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yjwong/lark-cli/internal/auth"
	"github.com/yjwong/lark-cli/internal/config"
)

func TestAddTaskToTasklistWire(t *testing.T) {
	t.Setenv("LARK_CONFIG_DIR", t.TempDir())
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	store := auth.GetTokenStore()
	store.AccessToken = "synthetic-test-token"
	store.ExpiresAt = time.Now().Add(time.Hour)
	client := &Client{httpClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != "POST" || req.URL.Path != "/open-apis/task/v2/tasks/task-guid/add_tasklist" {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
		}
		var body map[string]string
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["tasklist_guid"] != "list-guid" {
			t.Fatalf("body=%v", body)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":0}`))}, nil
	})}}
	if err := client.AddTaskToTasklist("list-guid", "task-guid"); err != nil {
		t.Fatal(err)
	}
}
