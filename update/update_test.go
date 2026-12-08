package update

import (
	"archive/tar"
	"archive/zip"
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
	"sync/atomic"
	"testing"
	"time"
)

const bin = "echo-requests"

// script is a stand-in release binary: it answers `version` like the real one.
func script(version string) []byte {
	return []byte(fmt.Sprintf("#!/bin/sh\necho \"%s %s (test, now)\"\n", bin, version))
}

func tarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write(data)
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

// fakeGitHub serves the release API and the assets, and counts API hits.
type fakeGitHub struct {
	*httptest.Server
	tag        string
	notes      string
	draft      bool
	prerelease bool
	status     int // API status override
	hits       atomic.Int32
	archive    []byte
	sumsFor    string // checksum written for the archive; the real one when empty
	noArchive  bool
	archiveURL string // override the archive URL (host trust tests)
}

func newGitHub(t *testing.T, tag string, binary []byte) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{tag: tag, notes: "## [" + tag + "]\n- something new", archive: tarGz(t, map[string][]byte{"LICENSE": []byte("x"), bin: binary})}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/tool/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		g.hits.Add(1)
		if g.status != 0 {
			w.WriteHeader(g.status)
			return
		}
		v := strings.TrimPrefix(g.tag, "v")
		ext := "tar.gz"
		if runtime.GOOS == "windows" {
			ext = "zip"
		}
		name := fmt.Sprintf("%s_%s_%s_%s.%s", bin, v, runtime.GOOS, runtime.GOARCH, ext)
		assets := []map[string]string{{"name": "checksums.txt", "browser_download_url": g.URL + "/dl/checksums.txt"}}
		if !g.noArchive {
			u := g.URL + "/dl/" + name
			if g.archiveURL != "" {
				u = g.archiveURL
			}
			assets = append(assets, map[string]string{"name": name, "browser_download_url": u})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": g.tag, "body": g.notes, "html_url": g.URL + "/releases/" + g.tag,
			"published_at": "2026-12-01T00:00:00Z", "draft": g.draft, "prerelease": g.prerelease, "assets": assets})
	})
	mux.HandleFunc("/dl/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		sum := g.sumsFor
		if sum == "" {
			h := sha256.Sum256(g.archive)
			sum = hex.EncodeToString(h[:])
		}
		v := strings.TrimPrefix(g.tag, "v")
		_, _ = fmt.Fprintf(w, "%s  %s_%s_%s_%s.tar.gz\n%s  other_file.zip\n", sum, bin, v, runtime.GOOS, runtime.GOARCH, strings.Repeat("0", 64))
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(g.archive) })
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Close)
	return g
}

// newUpdater is an Updater for an installed copy of the program in its own folder.
func newUpdater(t *testing.T, g *fakeGitHub, current string) (*Updater, string) {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, bin)
	if err := os.WriteFile(exe, script(current), 0o755); err != nil { //nolint:gosec // a test binary
		t.Fatal(err)
	}
	return New(Config{Repo: "acme/tool", Binary: bin, Current: current, APIBase: g.URL, Executable: exe,
		StatePath: filepath.Join(dir, "state", "update.json"), InContainer: func() bool { return false }}), exe
}

func TestCheckFindsOnlyNewerReleases(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		current, latest string
		available       bool
	}{
		{"0.1.0", "v0.2.0", true}, {"0.2.0", "v0.2.0", false}, {"0.3.0", "v0.2.0", false}, {"0.9.0", "v0.10.0", true},
	} {
		g := newGitHub(t, c.latest, script(strings.TrimPrefix(c.latest, "v")))
		u, _ := newUpdater(t, g, c.current)
		st, err := u.Check(ctx, false)
		if err != nil || st.Available != c.available || st.Prompt != c.available {
			t.Errorf("%s vs %s: %+v err=%v", c.current, c.latest, st, err)
		}
		if c.available && (st.Latest != strings.TrimPrefix(c.latest, "v") || !strings.Contains(st.Notes, "something new") || st.ReleaseURL == "") {
			t.Errorf("details: %+v", st)
		}
	}
}

func TestCheckHandlesGitHubMisbehaving(t *testing.T) {
	ctx := context.Background()
	g := newGitHub(t, "v0.2.0", script("0.2.0"))
	u, _ := newUpdater(t, g, "0.1.0")

	g.status = http.StatusNotFound // no release published yet
	if st, err := u.Check(ctx, true); err != nil || st.Available || st.Error != "" {
		t.Fatalf("no releases is not an error: %+v %v", st, err)
	}
	g.status = http.StatusForbidden
	u2, _ := newUpdater(t, g, "0.1.0")
	if st, err := u2.Check(ctx, true); err == nil || !strings.Contains(st.Error, "limiting requests") || st.Available {
		t.Fatalf("a rate limit is reported plainly and never fatal: %+v %v", st, err)
	}
	g.status = http.StatusInternalServerError
	if _, err := u2.Check(ctx, true); err == nil {
		t.Fatal("a server error is an error")
	}
	g.status = 0
	g.prerelease = true
	u3, _ := newUpdater(t, g, "0.1.0")
	if st, _ := u3.Check(ctx, true); st.Available {
		t.Fatal("a pre-release is never offered")
	}
	g.prerelease, g.tag = false, "nightly"
	u4, _ := newUpdater(t, g, "0.1.0")
	if _, err := u4.Check(ctx, true); err == nil {
		t.Fatal("an unusable tag is an error, not an update")
	}
}

func TestCheckIsCachedAndForceIsThrottled(t *testing.T) {
	ctx := context.Background()
	g := newGitHub(t, "v0.2.0", script("0.2.0"))
	u, _ := newUpdater(t, g, "0.1.0")
	now := time.Now()
	u.cfg.Now = func() time.Time { return now }
	for range 3 {
		if _, err := u.Check(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	if g.hits.Load() != 1 {
		t.Fatalf("a fresh answer is reused: %d hits", g.hits.Load())
	}
	_, _ = u.Check(ctx, true)
	if g.hits.Load() != 1 {
		t.Fatalf("a forced check right after one does not hit GitHub again: %d", g.hits.Load())
	}
	now = now.Add(time.Minute)
	_, _ = u.Check(ctx, true)
	if g.hits.Load() != 2 {
		t.Fatalf("a forced check after the throttle does: %d", g.hits.Load())
	}
	now = now.Add(2 * time.Hour)
	_, _ = u.Check(ctx, false)
	if g.hits.Load() != 3 {
		t.Fatalf("a stale answer is refreshed: %d", g.hits.Load())
	}
	// a restart keeps the cache: the new process knows the update without asking
	u2 := New(u.cfg)
	if st := u2.Status(); !st.Available || st.Latest != "0.2.0" {
		t.Fatalf("remembered across restarts: %+v", st)
	}
}

func TestDevAndDisabledBuildsNeverCheck(t *testing.T) {
	g := newGitHub(t, "v9.9.9", script("9.9.9"))
	for _, cur := range []string{"dev", "none", "0.0.0-SNAPSHOT-67fd535", "v0.2.0-3-g67fd535-dirty"} {
		u, _ := newUpdater(t, g, cur)
		st, err := u.Check(context.Background(), true)
		if err != nil || !st.Disabled || st.Available || st.Prompt || st.DisabledReason == "" {
			t.Errorf("%q: %+v %v", cur, st, err)
		}
	}
	u := New(Config{Repo: "acme/tool", Binary: bin, Current: "0.1.0", APIBase: g.URL, Disabled: true, DisabledReason: "turned off by the user"})
	if st, _ := u.Check(context.Background(), true); !st.Disabled || st.DisabledReason != "turned off by the user" {
		t.Errorf("%+v", st)
	}
	if g.hits.Load() != 0 {
		t.Fatalf("a disabled updater must not contact GitHub, got %d requests", g.hits.Load())
	}
}

func TestSkipIsRememberedUntilANewerRelease(t *testing.T) {
	ctx := context.Background()
	g := newGitHub(t, "v0.2.0", script("0.2.0"))
	u, _ := newUpdater(t, g, "0.1.0")
	if st, _ := u.Check(ctx, false); !st.Prompt {
		t.Fatal("first sight prompts")
	}
	if err := u.Skip("0.3.0"); err == nil {
		t.Error("skipping a version that is not the latest is refused")
	}
	if err := u.Skip("v0.2.0"); err != nil {
		t.Fatal(err)
	}
	if st := u.Status(); !st.Available || !st.Skipped || st.Prompt {
		t.Fatalf("a skipped update stays findable but stops prompting: %+v", st)
	}
	// after a restart it is still skipped
	if st := New(u.cfg).Status(); !st.Skipped || st.Prompt || !st.Available {
		t.Fatalf("skip survives a restart: %+v", st)
	}
	// a newer release prompts again
	g.tag = "v0.3.0"
	u2 := New(u.cfg)
	u2.cfg.Now = func() time.Time { return time.Now().Add(time.Hour) } // past the throttle on a forced check
	if st, _ := u2.Check(ctx, true); st.Skipped || !st.Prompt || st.Latest != "0.3.0" {
		t.Fatalf("a newer release prompts again: %+v", st)
	}
}

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake release binary is a shell script")
	}
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

func TestInstallReplacesTheBinaryAfterVerifying(t *testing.T) {
	skipOnWindows(t)
	ctx := context.Background()
	g := newGitHub(t, "v0.2.0", script("0.2.0"))
	u, exe := newUpdater(t, g, "0.1.0")
	if _, err := u.Check(ctx, false); err != nil {
		t.Fatal(err)
	}
	if st := u.Status(); !st.CanInstall {
		t.Fatalf("an owned, writable install can be updated: %+v", st)
	}
	res, err := u.Install(ctx)
	if err != nil || res.Version != "0.2.0" || !res.RestartRequired {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	got, _ := os.ReadFile(exe)
	if !bytes.Equal(got, script("0.2.0")) {
		t.Fatalf("the binary on disk is the new one: %q", got)
	}
	if fi, _ := os.Stat(exe); fi.Mode().Perm()&0o111 == 0 {
		t.Error("the new binary is executable")
	}
	if names := listDir(t, filepath.Dir(exe)); len(names) != 2 { // the binary and the state folder
		t.Errorf("no staging files are left behind: %v", names)
	}
	if st := u.Status(); st.Installed != "0.2.0" || st.Prompt || st.CanInstall {
		t.Fatalf("after installing: awaiting a restart, no more prompting: %+v", st)
	}
	if _, err := u.Install(ctx); err == nil || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("installing twice is refused: %v", err)
	}
}

func TestInstallRefusesAnythingThatDoesNotVerify(t *testing.T) {
	skipOnWindows(t)
	ctx := context.Background()
	check := func(name string, mutate func(g *fakeGitHub), wantErr string) {
		t.Helper()
		g := newGitHub(t, "v0.2.0", script("0.2.0"))
		mutate(g)
		u, exe := newUpdater(t, g, "0.1.0")
		if _, err := u.Check(ctx, false); err != nil {
			t.Fatal(err)
		}
		_, err := u.Install(ctx)
		if err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("%s: want an error containing %q, got %v", name, wantErr, err)
		}
		if got, _ := os.ReadFile(exe); !bytes.Equal(got, script("0.1.0")) {
			t.Errorf("%s: the installed program must be untouched, got %q", name, got)
		}
		if names := listDir(t, filepath.Dir(exe)); len(names) != 2 {
			t.Errorf("%s: staging files left behind: %v", name, names)
		}
		if st := u.Status(); st.Installed != "" || !st.Prompt {
			t.Errorf("%s: a failed install is not an installed update: %+v", name, st)
		}
	}
	check("checksum mismatch", func(g *fakeGitHub) { g.sumsFor = strings.Repeat("a", 64) }, "does not match its checksum")
	check("wrong version inside", func(g *fakeGitHub) { g.archive = tarGz(t, map[string][]byte{bin: script("0.0.1")}) }, "self-check")
	check("not a program", func(g *fakeGitHub) { g.archive = tarGz(t, map[string][]byte{bin: []byte("MZ not runnable")}) }, "self-check")
	check("no binary in archive", func(g *fakeGitHub) { g.archive = tarGz(t, map[string][]byte{"README.md": []byte("x")}) }, "no "+bin)
	check("untrusted host", func(g *fakeGitHub) { g.archiveURL = "http://evil.example.test/" + bin + ".tar.gz" }, "not a GitHub host")
}

func TestInstallIsRefusedWhereItCannotWork(t *testing.T) {
	skipOnWindows(t)
	ctx := context.Background()
	g := newGitHub(t, "v0.2.0", script("0.2.0"))

	u, _ := newUpdater(t, g, "0.1.0")
	u.cfg.InContainer = func() bool { return true }
	st, _ := u.Check(ctx, false)
	if st.CanInstall || !strings.Contains(st.CannotInstallReason, "container") || !st.Available {
		t.Fatalf("a container is told to pull the new image: %+v", st)
	}
	if _, err := u.Install(ctx); err == nil {
		t.Fatal("install is refused in a container")
	}

	if os.Geteuid() != 0 {
		u2, exe := newUpdater(t, g, "0.1.0")
		if err := os.Chmod(filepath.Dir(exe), 0o555); err != nil { //nolint:gosec // a test folder
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(filepath.Dir(exe), 0o755) }) //nolint:gosec // restore so the folder can be removed
		st, _ = u2.Check(ctx, false)
		if st.CanInstall || !strings.Contains(st.CannotInstallReason, "not writable") {
			t.Fatalf("a read-only install folder: %+v", st)
		}
	}

	g.noArchive = true
	u3, _ := newUpdater(t, g, "0.1.0")
	st, _ = u3.Check(ctx, false)
	if st.CanInstall || !strings.Contains(st.CannotInstallReason, runtime.GOOS+"/"+runtime.GOARCH) || !st.Prompt {
		t.Fatalf("a release without a build for this platform still prompts, but cannot install: %+v", st)
	}
}

func TestSwapFallsBackToRenamingTheRunningProgram(t *testing.T) {
	dir := t.TempDir()
	exe, staged := filepath.Join(dir, "tool.exe"), filepath.Join(dir, "tool.exe.new")
	_ = os.WriteFile(exe, []byte("old"), 0o755)    //nolint:gosec // test
	_ = os.WriteFile(staged, []byte("new"), 0o755) //nolint:gosec // test

	real := renameFile
	t.Cleanup(func() { renameFile = real })
	// Windows: replacing a running program in place is refused, moving it aside is allowed
	renameFile = func(from, to string) error {
		if to == exe && from == staged {
			if _, err := os.Stat(exe); err == nil {
				return os.ErrPermission
			}
		}
		return real(from, to)
	}
	if err := swap(exe, staged); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatalf("new program in place: %q", b)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old" {
		t.Fatalf("the old one is kept aside: %q", b)
	}
	u := New(Config{Repo: "a/b", Binary: "tool", Current: "0.1.0", Executable: exe})
	u.cleanupOld()
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Fatal("the old program is removed on the next start")
	}

	// if the second rename fails, the old program is put back
	_ = os.WriteFile(staged, []byte("new2"), 0o755) //nolint:gosec // test
	calls := 0
	renameFile = func(from, to string) error {
		calls++
		if from == staged {
			return os.ErrPermission
		}
		return real(from, to)
	}
	if err := swap(exe, staged); err == nil {
		t.Fatal("a failed swap is an error")
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatalf("the program is left as it was: %q", b)
	}
}

func TestChecksumLookupAndExtraction(t *testing.T) {
	sums := []byte(strings.Repeat("a", 64) + "  tool_1.0.0_linux_amd64.tar.gz\n" + strings.Repeat("B", 64) + " *tool_1.0.0_windows_amd64.zip\njunk\n")
	if h, err := checksumFor(sums, "tool_1.0.0_linux_amd64.tar.gz"); err != nil || h != strings.Repeat("a", 64) {
		t.Errorf("%q %v", h, err)
	}
	if h, err := checksumFor(sums, "tool_1.0.0_windows_amd64.zip"); err != nil || h != strings.Repeat("b", 64) {
		t.Errorf("binary-mode lines and upper case: %q %v", h, err)
	}
	if _, err := checksumFor(sums, "tool_9.9.9_linux_amd64.tar.gz"); err == nil {
		t.Error("a missing entry is an error")
	}

	// only the entry named like the program is read: a traversal path in the archive writes nothing
	u := New(Config{Repo: "a/b", Binary: "tool", Current: "0.1.0"})
	dir := t.TempDir()
	p := filepath.Join(dir, "a.tar.gz")
	_ = os.WriteFile(p, tarGz(t, map[string][]byte{"../../evil": []byte("x"), "nested/dir/tool": []byte("the program"), "tool.txt": []byte("no")}), 0o600)
	var out bytes.Buffer
	if runtime.GOOS != "windows" {
		if err := u.extract(p, &out); err != nil || out.String() != "the program" {
			t.Fatalf("%q %v", out.String(), err)
		}
	}
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("pkg/tool.exe")
	_, _ = w.Write([]byte("win program"))
	_ = zw.Close()
	zp := filepath.Join(dir, "a.zip")
	_ = os.WriteFile(zp, zbuf.Bytes(), 0o600)
	if runtime.GOOS == "windows" {
		out.Reset()
		if err := u.extract(zp, &out); err != nil || out.String() != "win program" {
			t.Fatalf("zip: %q %v", out.String(), err)
		}
	}
}

func TestOnlyGitHubHostsAreTrusted(t *testing.T) {
	for host, want := range map[string]bool{
		"github.com": true, "api.github.com": true, "objects.githubusercontent.com": true, "release-assets.githubusercontent.com": true,
		"evil.example.com": false, "github.com.evil.example": false, "githubusercontent.com.evil.test": false, "notgithub.com": false,
	} {
		if got := isGitHubHost(host); got != want {
			t.Errorf("%s: %v", host, got)
		}
	}
	u := New(Config{Repo: "a/b", Binary: "tool", Current: "0.1.0"})
	for raw, ok := range map[string]bool{"https://github.com/x": true, "http://github.com/x": false, "https://evil.example/x": false} {
		p, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, http.NoBody)
		if err := u.trusted(p.URL); (err == nil) != ok {
			t.Errorf("%s: err=%v", raw, err)
		}
	}
}
