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

func taskTestClient(t *testing.T, handle func(req *http.Request) string) *Client {
	t.Helper()
	t.Setenv("LARK_CONFIG_DIR", t.TempDir())
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	store := auth.GetTokenStore()
	store.AccessToken = "synthetic-test-token"
	store.ExpiresAt = time.Now().Add(time.Hour)
	return &Client{httpClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(handle(req)))}, nil
	})}}
}

func TestAddTaskCommentWire(t *testing.T) {
	client := taskTestClient(t, func(req *http.Request) string {
		if req.Method != "POST" || req.URL.Path != "/open-apis/task/v2/comments" {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
		}
		var body map[string]string
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["content"] != "note" || body["resource_type"] != "task" || body["resource_id"] != "task-guid" {
			t.Fatalf("body=%v", body)
		}
		return `{"code":0}`
	})
	if err := client.AddTaskComment("task-guid", "note"); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteTaskRefused(t *testing.T) {
	for _, tc := range []struct {
		completedAt string
		already     bool
	}{{"1700000000000", true}, {"0", false}} {
		client := taskTestClient(t, func(req *http.Request) string {
			if req.Method == "PATCH" {
				return `{"code":1470400,"msg":"refused"}`
			}
			return `{"code":0,"data":{"task":{"guid":"task-guid","completed_at":"` + tc.completedAt + `"}}}`
		})
		already, err := client.CompleteTask("task-guid")
		if already != tc.already || (err == nil) != tc.already {
			t.Fatalf("completed_at=%s: already=%v err=%v", tc.completedAt, already, err)
		}
	}
}
