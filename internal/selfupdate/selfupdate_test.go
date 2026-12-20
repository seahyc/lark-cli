package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeBinary is a shell script standing in for a lark release binary.
func fakeBinary(version string) []byte {
	return []byte("#!/bin/sh\necho \"lark " + version + "\"\necho \"  commit: test\"\n")
}

func tarGz(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		body []byte
	}{{"README.md", []byte("readme")}, {name, body}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write(f.body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

type fakeGitHub struct {
	*httptest.Server
	tag      string
	archive  []byte
	sums     string
	requests int
}

// newFakeGitHub serves one release whose archive holds binary.
func newFakeGitHub(t *testing.T, tag string, binary []byte) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{tag: tag}
	name := ArchiveName(tag, runtime.GOOS, runtime.GOARCH)
	f.archive = tarGz(t, "lark", binary)
	sum := sha256.Sum256(f.archive)
	f.sums = hex.EncodeToString(sum[:]) + "  " + name + "\n" + strings.Repeat("0", 64) + "  other.tar.gz\n"
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		f.requests++
		json.NewEncoder(w).Encode(Release{Tag: "v" + f.tag, Assets: []Asset{
			{Name: name, URL: f.URL + "/dl/" + name},
			{Name: "checksums.txt", URL: f.URL + "/dl/checksums.txt"},
		}})
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "checksums.txt") {
			fmt.Fprint(w, f.sums)
			return
		}
		w.Write(f.archive)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// installed writes the "current" binary and returns an Updater for it.
func installed(t *testing.T, gh *fakeGitHub, current string) *Updater {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("self-update is unix-only")
	}
	exe := filepath.Join(t.TempDir(), "lark")
	if err := os.WriteFile(exe, fakeBinary(current), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Updater{Repo: "o/r", APIBase: gh.URL, Client: gh.Client(), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Exe: exe, Current: current}
}

func TestParseVersionAndOrder(t *testing.T) {
	for in, want := range map[string]string{"v0.14.0": "0.14.0", "1.2.3": "1.2.3", "v0.13.1-3-gabc-dirty": "0.13.1-3-gabc-dirty"} {
		v, ok := ParseVersion(in)
		if !ok || v.String() != want {
			t.Errorf("%s -> %v %v", in, v, ok)
		}
	}
	for _, bad := range []string{"dev", "", "1.2", "v1.x.3"} {
		if _, ok := ParseVersion(bad); ok {
			t.Errorf("parsed %q", bad)
		}
	}
	less := [][2]string{{"0.13.1", "0.14.0"}, {"0.14.0", "0.14.1"}, {"0.9.0", "0.10.0"}, {"0.14.0-rc1", "0.14.0"}, {"1.0.0", "2.0.0"}}
	for _, p := range less {
		a, _ := ParseVersion(p[0])
		b, _ := ParseVersion(p[1])
		if !a.Less(b) || b.Less(a) {
			t.Errorf("%s < %s failed", p[0], p[1])
		}
	}
	if IsReleaseBuild("dev") || IsReleaseBuild("0.14.0-2-gabc") || !IsReleaseBuild("0.14.0") {
		t.Error("IsReleaseBuild")
	}
}

func TestInstallSwapsAndKeepsPrevious(t *testing.T) {
	gh := newFakeGitHub(t, "0.15.0", fakeBinary("0.15.0"))
	u := installed(t, gh, "0.14.0")
	rel, err := u.Latest(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if c := u.Compare(rel); !c.Newer || c.Latest != "0.15.0" {
		t.Fatalf("compare: %+v", c)
	}
	to, err := u.Install(context.Background(), rel)
	if err != nil || to != "0.15.0" {
		t.Fatalf("install: %s %v", to, err)
	}
	if b, _ := os.ReadFile(u.Exe); !bytes.Contains(b, []byte("lark 0.15.0")) {
		t.Fatalf("binary not replaced: %s", b)
	}
	if b, _ := os.ReadFile(u.PrevPath()); !bytes.Contains(b, []byte("lark 0.14.0")) {
		t.Fatalf("previous binary not kept: %s", b)
	}
	if fi, _ := os.Stat(u.Exe); fi.Mode().Perm()&0o111 == 0 {
		t.Fatal("new binary is not executable")
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(u.Exe), ".lark-update-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temp files left: %v", leftovers)
	}
	if err := u.Rollback(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(u.Exe); !bytes.Contains(b, []byte("lark 0.14.0")) {
		t.Fatalf("rollback did not restore: %s", b)
	}
	if b, _ := os.ReadFile(u.PrevPath()); !bytes.Contains(b, []byte("lark 0.15.0")) {
		t.Fatalf("rollback did not keep the newer binary: %s", b)
	}
}

func TestInstallRefusesBadChecksum(t *testing.T) {
	gh := newFakeGitHub(t, "0.15.0", fakeBinary("0.15.0"))
	gh.sums = strings.Repeat("a", 64) + "  " + ArchiveName("0.15.0", runtime.GOOS, runtime.GOARCH) + "\n"
	u := installed(t, gh, "0.14.0")
	rel, _ := u.Latest(context.Background(), "")
	if _, err := u.Install(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("want checksum mismatch, got %v", err)
	}
	if b, _ := os.ReadFile(u.Exe); !bytes.Contains(b, []byte("lark 0.14.0")) {
		t.Fatal("binary changed after a failed install")
	}
}

func TestInstallRefusesBinaryWithWrongVersion(t *testing.T) {
	gh := newFakeGitHub(t, "0.15.0", fakeBinary("0.14.9"))
	u := installed(t, gh, "0.14.0")
	rel, _ := u.Latest(context.Background(), "")
	if _, err := u.Install(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "keeping the current one") {
		t.Fatalf("want a version check failure, got %v", err)
	}
	if b, _ := os.ReadFile(u.Exe); !bytes.Contains(b, []byte("lark 0.14.0")) {
		t.Fatal("binary changed after a failed install")
	}
	if _, err := os.Stat(u.PrevPath()); err == nil {
		t.Fatal("kept a .prev although nothing was swapped")
	}
}

func TestRunAutoUpdatesOnceAndRecordsFailures(t *testing.T) {
	gh := newFakeGitHub(t, "0.15.0", fakeBinary("0.15.0"))
	u := installed(t, gh, "0.14.0")
	state := filepath.Join(t.TempDir(), "state.json")
	runAuto(u, state)
	s := LoadState(state)
	if s.UpdatedTo != "0.15.0" || s.UpdatedFrom != "0.14.0" || s.LastError != "" || s.LastCheck.IsZero() {
		t.Fatalf("state after update: %+v", s)
	}
	if b, _ := os.ReadFile(u.Exe); !bytes.Contains(b, []byte("lark 0.15.0")) {
		t.Fatal("auto update did not install")
	}
	if _, err := os.Stat(state + ".lock"); err == nil {
		t.Fatal("lock left behind")
	}

	// A broken release is recorded once and not retried.
	gh2 := newFakeGitHub(t, "0.16.0", fakeBinary("0.16.0"))
	gh2.sums = strings.Repeat("b", 64) + "  " + ArchiveName("0.16.0", runtime.GOOS, runtime.GOARCH) + "\n"
	u.APIBase, u.Client, u.Current = gh2.URL, gh2.Client(), "0.15.0"
	runAuto(u, state)
	s = LoadState(state)
	if s.FailedVersion != "0.16.0" || !strings.Contains(s.LastError, "checksum") || s.Notified {
		t.Fatalf("state after failure: %+v", s)
	}
	before := gh2.requests
	runAuto(u, state)
	if gh2.requests != before+1 {
		t.Fatalf("expected one release lookup, got %d", gh2.requests-before)
	}
	if s2 := LoadState(state); s2.FailedVersion != "0.16.0" {
		t.Fatalf("failure forgotten: %+v", s2)
	}

	// A held lock means another updater is running: do nothing.
	os.WriteFile(state+".lock", []byte("1\n"), 0o600)
	before = gh2.requests
	runAuto(u, state)
	if gh2.requests != before {
		t.Fatal("ran while another updater held the lock")
	}
	os.Remove(state + ".lock")
}

func TestDisabledSwitches(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		env  map[string]string
		cfg  string
		want bool
	}{
		{nil, "", false},
		{map[string]string{"LARK_NO_AUTO_UPDATE": "1"}, "", true},
		{map[string]string{"LARK_NO_AUTO_UPDATE": "0"}, "", false},
		{map[string]string{"LARK_AUTO_UPDATE": "false"}, "", true},
		{nil, "false", true},
		{nil, "0", true}, // viper turns a YAML false into "0" for a string field
		{nil, "true", false},
	}
	for _, c := range cases {
		if got, _ := Disabled(env(c.env), c.cfg); got != c.want {
			t.Errorf("env %v cfg %q: got %v", c.env, c.cfg, got)
		}
	}
	if Interval(env(nil)) != DefaultInterval || Interval(env(map[string]string{"LARK_AUTO_UPDATE_INTERVAL": "2m"})) != 2*time.Minute ||
		Interval(env(map[string]string{"LARK_AUTO_UPDATE_INTERVAL": "1s"})) != DefaultInterval {
		t.Error("Interval")
	}
}

func TestChecksumFor(t *testing.T) {
	sums := []byte(strings.Repeat("c", 64) + "  lark_1.0.0_linux_amd64.tar.gz\n" + strings.Repeat("d", 64) + " *lark_1.0.0_darwin_arm64.tar.gz\n")
	if got, err := checksumFor(sums, "lark_1.0.0_darwin_arm64.tar.gz"); err != nil || got != strings.Repeat("d", 64) {
		t.Fatalf("%s %v", got, err)
	}
	if _, err := checksumFor(sums, "lark_1.0.0_linux_arm64.tar.gz"); err == nil {
		t.Fatal("found a missing entry")
	}
}

func TestStateOmitsUnsetTimes(t *testing.T) {
	b, _ := json.Marshal(State{Latest: "1.0.0"})
	if strings.Contains(string(b), "0001-01-01") {
		t.Fatalf("unset times serialised: %s", b)
	}
}

func TestRollbackCopyNeverUpdates(t *testing.T) {
	if !autoUpdatable("/home/x/.local/bin/lark") || autoUpdatable("/home/x/.local/bin/lark.prev") || autoUpdatable("/tmp/lark-old") {
		t.Fatal("autoUpdatable")
	}
	gh := newFakeGitHub(t, "0.15.0", fakeBinary("0.15.0"))
	u := installed(t, gh, "0.14.0")
	prev := u.Exe + ".prev"
	os.Rename(u.Exe, prev)
	u.Exe = prev
	rel, _ := u.Latest(context.Background(), "")
	if _, err := u.Install(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "rollback copy") {
		t.Fatalf("updated the rollback copy: %v", err)
	}
	if b, _ := os.ReadFile(prev); !bytes.Contains(b, []byte("lark 0.14.0")) {
		t.Fatal("rollback copy changed")
	}
}
