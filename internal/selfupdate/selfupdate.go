// Package selfupdate keeps the lark binary on the latest GitHub release.
//
// An update downloads the release archive for this OS and architecture,
// checks it against the release's checksums.txt, extracts the binary beside
// the running one, runs it once to confirm it starts and reports the expected
// version, keeps the old binary as "<exe>.prev" for rollback, and renames the
// new one over the old in a single step. A command already running keeps the
// old binary it started from; the next invocation runs the new one.
//
// The automatic check (see Auto) runs at most once per interval in a detached
// child process, so it never delays or breaks the command that triggered it.
// It is silent unless an update fails: the next command then prints one line
// on stderr, and that version is not retried until a newer release appears
// (or `lark update` is run by hand).
package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// DefaultRepo is the GitHub repository releases are published to.
const DefaultRepo = "seahyc/lark-cli"

// DefaultInterval is how often the automatic check runs.
const DefaultInterval = 24 * time.Hour

const maxArchive = 100 << 20 // archives are ~10 MB; refuse anything absurd

// Release is the part of a GitHub release the updater needs.
type Release struct {
	Tag    string  `json:"tag_name"`
	Assets []Asset `json:"assets"`
}

// Asset is a release file.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Updater performs checks and updates. Zero values are filled by New.
type Updater struct {
	Repo    string
	APIBase string // https://api.github.com
	Client  *http.Client
	GOOS    string
	GOARCH  string
	Exe     string // path of the binary to replace (symlinks resolved)
	Current string // running version, e.g. "0.14.0" or "v0.14.0"
	Token   string // optional GitHub token for rate limits; never printed
}

// New returns an Updater for the running binary.
func New(current string) (*Updater, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot locate the running binary: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	repo := DefaultRepo
	if r := strings.TrimSpace(os.Getenv("LARK_UPDATE_REPO")); r != "" {
		repo = r
	}
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	return &Updater{
		Repo: repo, APIBase: "https://api.github.com", Client: &http.Client{Timeout: 2 * time.Minute},
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Exe: exe, Current: current, Token: token,
	}, nil
}

// Version is a parsed release version. Pre is non-empty for anything after
// the patch number (git-describe builds, release candidates).
type Version struct {
	Major, Minor, Patch int
	Pre                 string
}

// ParseVersion reads "v1.2.3", "1.2.3" or "1.2.3-anything".
func ParseVersion(s string) (Version, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	core, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return Version{}, false
		}
		n[i] = v
	}
	return Version{n[0], n[1], n[2], pre}, true
}

// Less reports whether v sorts before w. A pre-release sorts before its release.
func (v Version) Less(w Version) bool {
	if v.Major != w.Major {
		return v.Major < w.Major
	}
	if v.Minor != w.Minor {
		return v.Minor < w.Minor
	}
	if v.Patch != w.Patch {
		return v.Patch < w.Patch
	}
	return v.Pre != "" && w.Pre == ""
}

func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// IsReleaseBuild reports whether a version string is a plain release (not
// "dev" and not a git-describe build), which is what the automatic check needs.
func IsReleaseBuild(s string) bool {
	v, ok := ParseVersion(s)
	return ok && v.Pre == ""
}

func (u *Updater) get(ctx context.Context, url string, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "lark-cli-updater")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if u.Token != "" && strings.HasPrefix(url, u.APIBase) {
		req.Header.Set("Authorization", "Bearer "+u.Token)
	}
	resp, err := u.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GET %s: response larger than %d bytes", url, limit)
	}
	return body, nil
}

// Latest returns the latest published release (or the one tagged tag).
func (u *Updater) Latest(ctx context.Context, tag string) (*Release, error) {
	path := "/releases/latest"
	if tag != "" {
		path = "/releases/tags/v" + strings.TrimPrefix(tag, "v")
	}
	body, err := u.get(ctx, u.APIBase+"/repos/"+u.Repo+path, "application/vnd.github+json", 4<<20)
	if err != nil {
		return nil, fmt.Errorf("reading the release from GitHub: %w", err)
	}
	var r Release
	if err := json.Unmarshal(body, &r); err != nil || r.Tag == "" {
		return nil, fmt.Errorf("GitHub returned no usable release")
	}
	return &r, nil
}

// ArchiveName is the goreleaser archive for a version and platform.
func ArchiveName(version, goos, goarch string) string {
	return fmt.Sprintf("lark_%s_%s_%s.tar.gz", strings.TrimPrefix(version, "v"), goos, goarch)
}

func (r *Release) asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Check compares the running version with a release.
type Check struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"update_available"`
	Exe     string `json:"binary"`
}

// Compare reports whether rel is newer than the running version. An
// unparseable running version (a dev build) counts as older.
func (u *Updater) Compare(rel *Release) Check {
	c := Check{Current: u.Current, Latest: strings.TrimPrefix(rel.Tag, "v"), Exe: u.Exe}
	latest, ok := ParseVersion(rel.Tag)
	if !ok {
		return c
	}
	cur, ok := ParseVersion(u.Current)
	c.Newer = !ok || cur.Less(latest)
	return c
}

// Install downloads rel, verifies it and swaps it in. It returns the new version.
func (u *Updater) Install(ctx context.Context, rel *Release) (string, error) {
	if why := u.Pinned(); why != "" {
		return "", errors.New(why)
	}
	if u.GOOS == "windows" {
		return "", fmt.Errorf("self-update is not supported on Windows; download the release zip by hand")
	}
	version := strings.TrimPrefix(rel.Tag, "v")
	name := ArchiveName(version, u.GOOS, u.GOARCH)
	archive, ok := rel.asset(name)
	if !ok {
		return "", fmt.Errorf("release %s has no %s", rel.Tag, name)
	}
	sums, ok := rel.asset("checksums.txt")
	if !ok {
		return "", fmt.Errorf("release %s has no checksums.txt; refusing an unverifiable update", rel.Tag)
	}
	sumBody, err := u.get(ctx, sums.URL, "", 1<<20)
	if err != nil {
		return "", err
	}
	want, err := checksumFor(sumBody, name)
	if err != nil {
		return "", err
	}
	data, err := u.get(ctx, archive.URL, "", maxArchive)
	if err != nil {
		return "", err
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return "", fmt.Errorf("checksum mismatch for %s: refusing to install", name)
	}
	bin, err := extractBinary(data, "lark")
	if err != nil {
		return "", err
	}
	if err := u.swap(ctx, bin, version); err != nil {
		return "", err
	}
	return version, nil
}

func checksumFor(sums []byte, name string) (string, error) {
	for _, line := range strings.Split(string(sums), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			if len(f[0]) != 64 {
				break
			}
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s", name)
}

func extractBinary(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("reading archive: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("archive has no %s binary", name)
		}
		if err != nil {
			return nil, fmt.Errorf("reading archive: %w", err)
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == name && filepath.Dir(filepath.Clean(h.Name)) == "." {
			return io.ReadAll(io.LimitReader(tr, maxArchive))
		}
	}
}

// PrevPath is where the replaced binary is kept.
func (u *Updater) PrevPath() string { return u.Exe + ".prev" }

// PinnedSuffix names the marker file that whoever pins a release writes next to
// the binary. A pinned copy is replaced by its installer and by nothing else.
const PinnedSuffix = ".pinned"

// Pinned says why this copy must not replace itself, or "" when it may.
func (u *Updater) Pinned() string {
	// Anything but a clear "no such file" counts as pinned.
	if _, err := os.Lstat(u.Exe + PinnedSuffix); errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return "this copy is pinned by " + u.Exe + PinnedSuffix + "; change the pin where it is deployed"
}

// swap writes bin beside the running binary, checks it runs, keeps the old
// binary as <exe>.prev and renames the new one into place.
func (u *Updater) swap(ctx context.Context, bin []byte, version string) error {
	if strings.HasSuffix(u.Exe, ".prev") {
		return fmt.Errorf("%s is the rollback copy; run the update from the installed lark binary", u.Exe)
	}
	dir := filepath.Dir(u.Exe)
	tmp, err := os.CreateTemp(dir, ".lark-update-*")
	if err != nil {
		return fmt.Errorf("cannot write beside %s (is the folder writable?): %w", u.Exe, err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once renamed
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}
	if err := verifyRuns(ctx, tmpPath, version); err != nil {
		return err
	}
	prev := u.PrevPath()
	_ = os.Remove(prev)
	if err := os.Link(u.Exe, prev); err != nil {
		if err := copyFile(u.Exe, prev); err != nil {
			return fmt.Errorf("cannot keep the current binary for rollback: %w", err)
		}
	}
	if err := os.Rename(tmpPath, u.Exe); err != nil {
		return fmt.Errorf("cannot replace %s: %w", u.Exe, err)
	}
	return nil
}

// verifyRuns runs the new binary's version command and checks the version.
func verifyRuns(ctx context.Context, path, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return fmt.Errorf("the downloaded binary does not run (%v); keeping the current one", err)
	}
	first, _, _ := strings.Cut(string(out), "\n")
	if strings.TrimSpace(first) != "lark "+version {
		return fmt.Errorf("the downloaded binary reports %q, expected %q; keeping the current one", strings.TrimSpace(first), "lark "+version)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Rollback swaps <exe>.prev and the current binary.
func (u *Updater) Rollback() error {
	if why := u.Pinned(); why != "" {
		return errors.New(why)
	}
	prev := u.PrevPath()
	if _, err := os.Stat(prev); err != nil {
		return fmt.Errorf("no previous binary at %s", prev)
	}
	tmp := u.Exe + ".rollback"
	_ = os.Remove(tmp)
	if err := os.Rename(u.Exe, tmp); err != nil {
		return err
	}
	if err := os.Rename(prev, u.Exe); err != nil {
		_ = os.Rename(tmp, u.Exe)
		return err
	}
	return os.Rename(tmp, prev)
}
