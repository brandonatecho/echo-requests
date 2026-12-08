package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxChecksums = 1 << 20
	maxArchive   = 200 << 20
	maxBinary    = 400 << 20
)

// renameFile is os.Rename; tests replace it to exercise the Windows fallback.
var renameFile = os.Rename

// exePath is the running program, with symlinks resolved so the real file is replaced.
func (u *Updater) exePath() (string, error) {
	p := u.cfg.Executable
	if p == "" {
		var err error
		if p, err = os.Executable(); err != nil {
			return "", err
		}
	}
	return filepath.EvalSymlinks(p)
}

func (u *Updater) inContainer() bool {
	if u.cfg.InContainer != nil {
		return u.cfg.InContainer()
	}
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}

// cannotInstallLocked says why this release cannot be installed in place, or "" if it can. The folder
// check writes a probe file, so its answer is remembered.
func (u *Updater) cannotInstallLocked(l *Release) string {
	if l.ArchiveURL == "" || l.ChecksumsURL == "" {
		return fmt.Sprintf("this release has no download for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if u.inContainer() {
		return "this program runs in a container, which is replaced rather than updated in place: pull the new image instead"
	}
	exe, err := u.exePath()
	if err != nil {
		return "the running program's location could not be found: " + err.Error()
	}
	if strings.Contains(filepath.ToSlash(exe), "/Cellar/") {
		return "this program was installed by Homebrew: run `brew upgrade` instead"
	}
	if u.probe == nil {
		reason := ""
		dir := filepath.Dir(exe)
		if f, err := os.CreateTemp(dir, ".update-probe-*"); err != nil {
			reason = fmt.Sprintf("the folder %s is not writable by this user, so the program cannot replace itself: download the update and install it manually", dir)
		} else {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
		u.probe = &reason
	}
	return *u.probe
}

// cleanupOld removes the previous binary a Windows update leaves next to the new one.
func (u *Updater) cleanupOld() {
	if exe, err := u.exePath(); err == nil {
		_ = os.Remove(exe + ".old")
	}
}

// InstallResult is what a successful install did.
type InstallResult struct {
	Version         string `json:"version"`
	RestartRequired bool   `json:"restartRequired"`
}

// Install downloads the latest release for this platform, verifies it, and replaces the running
// program on disk. The running process keeps its old code until it is restarted.
func (u *Updater) Install(ctx context.Context) (*InstallResult, error) {
	u.mu.Lock()
	if u.cfg.Disabled {
		u.mu.Unlock()
		return nil, errors.New("updates are turned off: " + u.cfg.DisabledReason)
	}
	st := u.statusLocked()
	rel := u.st.Latest
	switch {
	case u.installing:
		u.mu.Unlock()
		return nil, errors.New("an update is already being installed")
	case u.installed != "":
		u.mu.Unlock()
		return nil, fmt.Errorf("version %s is already installed; restart the program to use it", u.installed)
	case !st.Available || rel == nil:
		u.mu.Unlock()
		return nil, errors.New("there is no newer release to install")
	case st.CannotInstallReason != "":
		u.mu.Unlock()
		return nil, errors.New(st.CannotInstallReason)
	}
	r := *rel
	u.installing = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.installing = false
		u.mu.Unlock()
	}()

	exe, err := u.exePath()
	if err != nil {
		return nil, err
	}

	// 1. the checksum for this platform's archive, from the same release
	var sums bytes.Buffer
	if err := u.download(ctx, r.ChecksumsURL, maxChecksums, &sums); err != nil {
		return nil, fmt.Errorf("could not download checksums.txt: %w", err)
	}
	want, err := checksumFor(sums.Bytes(), r.ArchiveName)
	if err != nil {
		return nil, err
	}

	// 2. the archive, hashed as it arrives
	arch, err := os.CreateTemp("", u.cfg.Binary+"-update-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(arch.Name()) }()
	h := sha256.New()
	if err := u.download(ctx, r.ArchiveURL, maxArchive, io.MultiWriter(arch, h)); err != nil {
		_ = arch.Close()
		return nil, fmt.Errorf("could not download %s: %w", r.ArchiveName, err)
	}
	if err := arch.Close(); err != nil {
		return nil, err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return nil, fmt.Errorf("the download does not match its checksum (expected %s, got %s): nothing was installed", want[:12], got[:12])
	}
	if u.cfg.Verify != nil {
		data, err := os.ReadFile(arch.Name())
		if err != nil {
			return nil, err
		}
		if err := u.cfg.Verify(ctx, data, sums.Bytes()); err != nil {
			return nil, fmt.Errorf("verification failed: %w", err)
		}
	}

	// 3. the binary, staged next to the one it will replace (a rename is only atomic on one volume)
	staged, err := os.CreateTemp(filepath.Dir(exe), "."+filepath.Base(exe)+".new-*")
	if err != nil {
		return nil, err
	}
	stagedPath := staged.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(stagedPath)
		}
	}()
	if err := u.extract(arch.Name(), staged); err != nil {
		_ = staged.Close()
		return nil, err
	}
	if err := staged.Close(); err != nil {
		return nil, err
	}
	mode := os.FileMode(0o755)
	if fi, err := os.Stat(exe); err == nil {
		mode = fi.Mode().Perm() | 0o111
	}
	if err := os.Chmod(stagedPath, mode); err != nil {
		return nil, err
	}

	// 4. it must run, and say it is the version we expect, before it replaces anything
	smoke := u.cfg.SmokeTest
	if smoke == nil {
		smoke = defaultSmokeTest
	}
	if err := smoke(ctx, stagedPath, r.Version); err != nil {
		return nil, fmt.Errorf("the downloaded program did not pass its self-check, so nothing was installed: %w", err)
	}

	// 5. swap
	if err := swap(exe, stagedPath); err != nil {
		return nil, fmt.Errorf("could not replace %s: %w", exe, err)
	}
	keep = true

	u.mu.Lock()
	u.installed = r.Version
	u.mu.Unlock()
	return &InstallResult{Version: r.Version, RestartRequired: true}, nil
}

// swap puts the staged file at exe. Unix replaces a running program atomically; Windows refuses to,
// but lets it be renamed, so the old file is moved aside (and removed on the next start).
func swap(exe, staged string) error {
	if err := renameFile(staged, exe); err == nil {
		return nil
	}
	old := exe + ".old"
	_ = os.Remove(old)
	if err := renameFile(exe, old); err != nil {
		return err
	}
	if err := renameFile(staged, exe); err != nil {
		_ = renameFile(old, exe) // put the old one back
		return err
	}
	return nil
}

func defaultSmokeTest(ctx context.Context, p, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, p, "version").CombinedOutput() //nolint:gosec // the checksum-verified binary we just downloaded
	if err != nil {
		return fmt.Errorf("it does not run: %w", err)
	}
	if !strings.Contains(string(out), version) {
		return fmt.Errorf("it reports %q instead of version %s", strings.TrimSpace(string(out)), version)
	}
	return nil
}

// download copies a trusted URL into w, refusing more than limit bytes.
func (u *Updater) download(ctx context.Context, rawURL string, limit int64, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return err
	}
	if err := u.trusted(req.URL); err != nil {
		return err
	}
	req.Header.Set("User-Agent", u.cfg.Binary+"/"+u.cfg.Current)
	c := *u.cfg.HTTP
	c.Timeout = 10 * time.Minute // an archive is bigger than an API answer
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("larger than the %d MiB limit", limit>>20)
	}
	return nil
}

// checksumFor finds the SHA-256 of name in a checksums.txt ("<hex>  <name>" per line).
func checksumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s", name)
}

// extract writes the program binary out of the archive into dst. Only the entry named like the
// program is read, so nothing in the archive can write anywhere else.
func (u *Updater) extract(archive string, dst io.Writer) error {
	name := u.cfg.Binary
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if strings.HasSuffix(archive, ".zip") || runtime.GOOS == "windows" {
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer func() { _ = zr.Close() }()
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || path.Base(f.Name) != name {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer func() { _ = rc.Close() }()
			return copyBinary(dst, rc)
		}
		return fmt.Errorf("the archive has no %s", name)
	}
	f, err := os.Open(archive) //nolint:gosec // our own temp file
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("the archive has no %s", name)
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && path.Base(hdr.Name) == name {
			return copyBinary(dst, tr)
		}
	}
}

func copyBinary(dst io.Writer, src io.Reader) error {
	n, err := io.Copy(dst, io.LimitReader(src, maxBinary+1))
	if err != nil {
		return err
	}
	if n > maxBinary {
		return errors.New("the program in the archive is implausibly large")
	}
	if n == 0 {
		return errors.New("the program in the archive is empty")
	}
	return nil
}
