package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ChildEnv marks the detached updater process so it never starts another.
const ChildEnv = "LARK_UPDATE_CHILD"

const lockStale = 15 * time.Minute

// State is what the automatic check remembers, per binary.
type State struct {
	LastCheck     time.Time `json:"last_check,omitzero"`
	Latest        string    `json:"latest,omitempty"`
	CheckError    string    `json:"check_error,omitempty"` // last failed GitHub lookup (silent)
	FailedVersion string    `json:"failed_version,omitempty"`
	LastError     string    `json:"last_error,omitempty"` // last failed install (reported once)
	Notified      bool      `json:"notified,omitempty"`
	UpdatedFrom   string    `json:"updated_from,omitempty"`
	UpdatedTo     string    `json:"updated_to,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitzero"`
}

// StatePath is the state file for a binary. Each binary path gets its own, so
// several installs on one host do not share a schedule.
func StatePath(exe string) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(exe))
	return filepath.Join(dir, "lark-cli", "update-"+hex.EncodeToString(sum[:])[:12]+".json"), nil
}

// LoadState reads a state file; a missing or broken file is an empty state.
func LoadState(path string) State {
	var s State
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// SaveState writes the state file atomically.
func SaveState(path string, s State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp, err := os.CreateTemp(filepath.Dir(path), ".update-state-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	return os.Rename(tmp.Name(), path)
}

func falsy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "false", "off", "no", "disabled":
		return true
	}
	return false
}

// Disabled reports whether the automatic check is turned off, and why.
// LARK_NO_AUTO_UPDATE=1 or LARK_AUTO_UPDATE=false in the environment, or
// auto_update: false in config.yaml, turn it off.
func Disabled(getenv func(string) string, configValue string) (bool, string) {
	if v := getenv("LARK_NO_AUTO_UPDATE"); v != "" && !falsy(v) {
		return true, "LARK_NO_AUTO_UPDATE is set"
	}
	if falsy(getenv("LARK_AUTO_UPDATE")) {
		return true, "LARK_AUTO_UPDATE=" + getenv("LARK_AUTO_UPDATE")
	}
	if falsy(configValue) {
		return true, "auto_update: " + configValue + " in config.yaml"
	}
	return false, ""
}

// Interval is the check interval: DefaultInterval, or LARK_AUTO_UPDATE_INTERVAL
// (a Go duration, at least one minute) when set.
func Interval(getenv func(string) string) time.Duration {
	if d, err := time.ParseDuration(getenv("LARK_AUTO_UPDATE_INTERVAL")); err == nil && d >= time.Minute {
		return d
	}
	return DefaultInterval
}

// skipCommands never trigger the automatic check.
var skipCommands = map[string]bool{"update": true, "help": true, "completion": true, "__complete": true, "__completeNoDesc": true}

// Auto runs before a command. It does no network work itself: when a check is
// due it starts a detached `lark update --auto` and returns at once. Every
// error is swallowed, so a broken updater can never break a command. stderr
// gets one line when an earlier automatic update failed.
func Auto(current, configValue string, args []string, stderr io.Writer) {
	defer func() { _ = recover() }()
	if os.Getenv(ChildEnv) != "" || runtime.GOOS == "windows" || !IsReleaseBuild(current) {
		return
	}
	if len(args) > 0 && skipCommands[args[0]] {
		return
	}
	if off, _ := Disabled(os.Getenv, configValue); off {
		return
	}
	u, err := New(current)
	if err != nil || u.Pinned() != "" || !autoUpdatable(u.Exe) {
		return
	}
	path, err := StatePath(u.Exe)
	if err != nil {
		return
	}
	s := LoadState(path)
	if s.LastError != "" && !s.Notified {
		fmt.Fprintf(stderr, "lark: automatic update to %s failed: %s (run `lark update` to retry, `lark update --status` for details)\n", s.FailedVersion, s.LastError)
		s.Notified = true
		_ = SaveState(path, s)
	}
	now := time.Now()
	if now.Sub(s.LastCheck) < Interval(os.Getenv) {
		return
	}
	if fi, err := os.Stat(path + ".lock"); err == nil && now.Sub(fi.ModTime()) < lockStale {
		return // an updater is already running
	}
	s.LastCheck = now // claim this interval before spawning, so others skip
	if SaveState(path, s) != nil {
		return
	}
	cmd := exec.Command(u.Exe, "update", "--auto")
	cmd.Env = append(os.Environ(), ChildEnv+"=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil // /dev/null
	detach(cmd)
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

// RunAuto is the detached check: it updates when a newer release exists and
// records the outcome. It never prints.
func RunAuto(current string) {
	u, err := New(current)
	if err != nil {
		return
	}
	path, err := StatePath(u.Exe)
	if err != nil {
		return
	}
	runAuto(u, path)
}

// runAuto is RunAuto with the updater and state file given (for tests).
func runAuto(u *Updater, path string) {
	if u.Pinned() != "" {
		return
	}
	current := u.Current
	lock := path + ".lock"
	if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) >= lockStale {
		_ = os.Remove(lock)
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return // another updater holds the lock
	}
	fmt.Fprintf(f, "%d\n", os.Getpid())
	f.Close()
	defer os.Remove(lock)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s := LoadState(path)
	s.LastCheck = time.Now()
	defer func() { _ = SaveState(path, s) }()

	rel, err := u.Latest(ctx, "")
	if err != nil {
		s.CheckError = err.Error()
		return
	}
	s.CheckError = ""
	c := u.Compare(rel)
	s.Latest = c.Latest
	if !c.Newer {
		if s.FailedVersion != "" && !versionLess(s.FailedVersion, c.Latest) {
			return // keep the failure until something newer than it is installed
		}
		s.LastError, s.FailedVersion = "", ""
		return
	}
	if s.FailedVersion == c.Latest {
		return // this version failed before; wait for a newer one or a manual update
	}
	to, err := u.Install(ctx, rel)
	if err != nil {
		s.FailedVersion, s.LastError, s.Notified = c.Latest, err.Error(), false
		return
	}
	s.UpdatedFrom, s.UpdatedTo, s.UpdatedAt = strings.TrimPrefix(current, "v"), to, time.Now()
	s.FailedVersion, s.LastError, s.Notified = "", "", false
}

func versionLess(a, b string) bool {
	va, ok1 := ParseVersion(a)
	vb, ok2 := ParseVersion(b)
	return ok1 && ok2 && va.Less(vb)
}

// autoUpdatable reports whether the automatic check may run for this binary.
// Only the installed "lark" updates itself: running the rollback copy
// (lark.prev) or any other renamed copy must never replace it.
func autoUpdatable(exe string) bool {
	return filepath.Base(exe) == "lark"
}
