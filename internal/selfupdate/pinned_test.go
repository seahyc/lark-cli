package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinnedCopyNeverReplacesItself(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "lark")
	for path, text := range map[string]string{exe: "pinned build", exe + ".prev": "older build"} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	u := &Updater{Exe: exe, Current: "1.0.0", GOOS: "linux", GOARCH: "arm64", APIBase: "http://127.0.0.1:1"}
	if u.Pinned() != "" {
		t.Fatal("pinned without a marker")
	}
	if err := os.WriteFile(exe+PinnedSuffix, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Install(context.Background(), &Release{Tag: "v2.0.0"}); err == nil || !strings.Contains(err.Error(), "pinned") {
		t.Fatalf("install: %v", err)
	}
	if err := u.Rollback(); err == nil || !strings.Contains(err.Error(), "pinned") {
		t.Fatalf("rollback: %v", err)
	}
	state := filepath.Join(dir, "state.json")
	runAuto(u, state)
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("the automatic check ran on a pinned copy")
	}
	if b, _ := os.ReadFile(exe); string(b) != "pinned build" {
		t.Fatalf("the binary changed: %q", b)
	}
}
