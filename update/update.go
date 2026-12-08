// Package update lets a program that ships as GitHub release archives update itself: it finds the
// latest release, remembers a version the user skipped, and installs a newer one in place.
//
// What it trusts, and what it does not:
//   - It only talks to github.com hosts over HTTPS (the release API, and the asset downloads GitHub
//     redirects to). The repository is fixed by the program, never chosen at run time.
//   - A download is accepted only if its SHA-256 matches checksums.txt from the same release. That
//     guards against corrupt or truncated downloads. It does NOT guard against a tampered release:
//     whoever can change a release's assets can change the binary and its checksum together. Verify
//     the cosign signature by hand (see the install guide) if that matters; an in-app signature check
//     can be added behind Config.Verify.
//   - The new binary must print its own version before it replaces the running one.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Config says what to update and where from.
type Config struct {
	Repo    string // GitHub owner/name that publishes the releases, e.g. "brandonatecho/echo-requests"
	Binary  string // the program's name: the archive prefix and the binary inside it
	Current string // the running version: a release version such as 0.2.0, or anything else for a dev build
	// StatePath is a JSON file that remembers the skipped version and the last check, so a restart does
	// not forget a skip or ask GitHub again straight away. Empty keeps the state in memory only.
	StatePath string
	// Disabled turns every check off (a user opt-out); the reason is shown in the status.
	Disabled       bool
	DisabledReason string

	// The rest is for tests and unusual setups.
	APIBase     string                                                     // default https://api.github.com
	HTTP        *http.Client                                               // default: 30 s timeout, redirects limited to trusted hosts
	Executable  string                                                     // the running binary's path; os.Executable when empty
	TrustHost   func(host string) bool                                     // hosts downloads may come from; GitHub's by default
	InContainer func() bool                                                // whether the program runs in a container; detected by default
	SmokeTest   func(ctx context.Context, path, version string) error      // runs the new binary before it is installed; default runs `<binary> version`
	Verify      func(ctx context.Context, archive, checksums []byte) error // optional extra check, e.g. a signature
	Now         func() time.Time
}

// Release is a published version.
type Release struct {
	Version      string    `json:"version"` // without the leading v
	Tag          string    `json:"tag"`
	Notes        string    `json:"notes"`
	URL          string    `json:"url"`
	PublishedAt  time.Time `json:"publishedAt"`
	ArchiveURL   string    `json:"archiveUrl,omitempty"`   // this platform's archive; empty if the release has none
	ChecksumsURL string    `json:"checksumsUrl,omitempty"` // checksums.txt
	ArchiveName  string    `json:"archiveName,omitempty"`
}

// Status is what the UI needs to show.
type Status struct {
	Current        string    `json:"current"`
	Disabled       bool      `json:"disabled"`
	DisabledReason string    `json:"disabledReason,omitempty"`
	Checking       bool      `json:"checking"`
	CheckedAt      time.Time `json:"checkedAt,omitempty"`
	Error          string    `json:"error,omitempty"` // the last check failed; never fatal

	Latest      string    `json:"latest,omitempty"`
	Available   bool      `json:"available"` // a newer release exists, skipped or not
	Skipped     bool      `json:"skipped"`   // the user skipped that version
	Prompt      bool      `json:"prompt"`    // show the startup prompt: available, not skipped, not installed yet
	Notes       string    `json:"notes,omitempty"`
	ReleaseURL  string    `json:"releaseUrl,omitempty"`
	PublishedAt time.Time `json:"publishedAt,omitempty"`

	CanInstall          bool   `json:"canInstall"`
	CannotInstallReason string `json:"cannotInstallReason,omitempty"`
	// Installed is the version that was installed and is waiting for a restart to take effect.
	Installed string `json:"installed,omitempty"`
}

type persisted struct {
	Skipped   string    `json:"skipped,omitempty"`
	CheckedAt time.Time `json:"checkedAt,omitempty"`
	Latest    *Release  `json:"latest,omitempty"`
}

// Updater finds, remembers and installs updates. It is safe for concurrent use.
type Updater struct {
	cfg Config

	mu         sync.Mutex
	st         persisted
	lastErr    string
	checking   bool
	checkDone  chan struct{}
	installing bool
	installed  string
	probe      *string // remembered answer of the "can this folder be written" check
}

const (
	cacheTTL      = time.Hour        // a normal check reuses an answer this fresh
	forceTTL      = 30 * time.Second // "check now" still does not hammer GitHub
	recheckPeriod = 6 * time.Hour
)

// New returns an Updater and loads the remembered state.
func New(cfg Config) *Updater {
	if cfg.APIBase == "" {
		cfg.APIBase = "https://api.github.com"
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	u := &Updater{cfg: cfg}
	if cfg.TrustHost == nil {
		api := hostOf(cfg.APIBase)
		u.cfg.TrustHost = func(h string) bool { return h == api || isGitHubHost(h) }
	}
	if cfg.HTTP == nil {
		u.cfg.HTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: u.checkRedirect}
	}
	if _, ok := parseVersion(cfg.Current); !ok || isSnapshot(cfg.Current) {
		u.cfg.Disabled = true
		if u.cfg.DisabledReason == "" {
			u.cfg.DisabledReason = "this is a development or snapshot build, not a release"
		}
	}
	u.load()
	return u
}

func hostOf(raw string) string {
	p, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(p.Hostname())
}

// isGitHubHost is where GitHub serves releases from: the site, the API, and the CDN that release
// assets redirect to.
func isGitHubHost(h string) bool {
	h = strings.ToLower(h)
	return h == "github.com" || h == "api.github.com" || strings.HasSuffix(h, ".githubusercontent.com")
}

// checkRedirect keeps every hop of a download on a trusted host, over HTTPS (or plain HTTP only to
// a host the caller explicitly trusts, which only tests do).
func (u *Updater) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	return u.trusted(req.URL)
}

func (u *Updater) trusted(raw *url.URL) error {
	if !u.cfg.TrustHost(strings.ToLower(raw.Hostname())) {
		return fmt.Errorf("refusing to download from %s: not a GitHub host", raw.Hostname())
	}
	if raw.Scheme != "https" && (raw.Scheme != "http" || hostOf(u.cfg.APIBase) != strings.ToLower(raw.Hostname())) {
		return fmt.Errorf("refusing a non-HTTPS download from %s", raw.Hostname())
	}
	return nil
}

func (u *Updater) load() {
	if u.cfg.StatePath == "" {
		return
	}
	b, err := os.ReadFile(u.cfg.StatePath)
	if err != nil {
		return
	}
	var p persisted
	if json.Unmarshal(b, &p) == nil {
		u.st = p
	}
}

// save is best effort: failing to remember a skip must never break the app.
func (u *Updater) save() {
	if u.cfg.StatePath == "" {
		return
	}
	b, err := json.MarshalIndent(u.st, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(u.cfg.StatePath), 0o700); err != nil {
		return
	}
	tmp := u.cfg.StatePath + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, u.cfg.StatePath)
	}
}

// Status is the current state without any network access.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.statusLocked()
}

func (u *Updater) statusLocked() Status {
	s := Status{Current: u.cfg.Current, Disabled: u.cfg.Disabled, DisabledReason: u.cfg.DisabledReason,
		Checking: u.checking, CheckedAt: u.st.CheckedAt, Error: u.lastErr, Installed: u.installed}
	if u.cfg.Disabled {
		return s
	}
	cur, _ := parseVersion(u.cfg.Current)
	if l := u.st.Latest; l != nil {
		if lv, ok := parseVersion(l.Version); ok && cur.less(lv) {
			s.Latest, s.Available, s.Notes, s.ReleaseURL, s.PublishedAt = l.Version, true, l.Notes, l.URL, l.PublishedAt
			s.Skipped = u.st.Skipped == l.Version
			s.Prompt = !s.Skipped && u.installed == ""
			if reason := u.cannotInstallLocked(l); reason != "" {
				s.CannotInstallReason = reason
			} else {
				s.CanInstall = u.installed == ""
			}
		}
	}
	return s
}

// Skip remembers that the user does not want this version. A newer release prompts again.
func (u *Updater) Skip(version string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.Latest == nil || u.st.Latest.Version != strings.TrimPrefix(version, "v") {
		return fmt.Errorf("%s is not the latest release", version)
	}
	u.st.Skipped = u.st.Latest.Version
	u.save()
	return nil
}

// Check asks GitHub for the latest release. A fresh cached answer is reused unless force is set, and
// even a forced check is not repeated within half a minute. A failure is recorded in the status and
// returned; it never changes what is already known.
func (u *Updater) Check(ctx context.Context, force bool) (Status, error) {
	if u.cfg.Disabled {
		return u.Status(), nil
	}
	u.mu.Lock()
	age := u.cfg.Now().Sub(u.st.CheckedAt)
	ttl := cacheTTL
	if force {
		ttl = forceTTL
	}
	if !u.st.CheckedAt.IsZero() && age >= 0 && age < ttl && u.lastErr == "" {
		s := u.statusLocked()
		u.mu.Unlock()
		return s, nil
	}
	if u.checking { // join the check that is already running
		done := u.checkDone
		u.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
		}
		return u.Status(), nil
	}
	u.checking, u.checkDone = true, make(chan struct{})
	u.mu.Unlock()

	rel, err := u.fetchLatest(ctx)

	u.mu.Lock()
	defer u.mu.Unlock()
	u.checking = false
	close(u.checkDone)
	if err != nil {
		u.lastErr = err.Error()
		return u.statusLocked(), err
	}
	u.lastErr = ""
	u.st.CheckedAt = u.cfg.Now()
	u.st.Latest = rel // nil when the project has no release yet
	u.save()
	return u.statusLocked(), nil
}

// Wait blocks until a check in progress finishes, or d passes, and returns the status.
func (u *Updater) Wait(ctx context.Context, d time.Duration) Status {
	u.mu.Lock()
	done, running := u.checkDone, u.checking
	u.mu.Unlock()
	if running {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
		case <-ctx.Done():
		}
	}
	return u.Status()
}

// Start checks now and then every few hours until ctx ends, in the background. It also removes the
// previous binary a Windows update leaves behind.
func (u *Updater) Start(ctx context.Context) {
	if u.cfg.Disabled {
		return
	}
	u.cleanupOld()
	go func() {
		for {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, _ = u.Check(cctx, false) // the error is in the status
			cancel()
			t := time.NewTimer(recheckPeriod)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
	}()
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// archiveName is the GoReleaser archive for this platform.
func (u *Updater) archiveName(version string) string {
	ext := "tar.gz"
	if runtime.GOOS == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("%s_%s_%s_%s.%s", u.cfg.Binary, version, runtime.GOOS, runtime.GOARCH, ext)
}

func (u *Updater) fetchLatest(ctx context.Context) (*Release, error) {
	endpoint := strings.TrimRight(u.cfg.APIBase, "/") + "/repos/" + u.cfg.Repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, err
	}
	if err := u.trusted(req.URL); err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", u.cfg.Binary+"/"+u.cfg.Current)
	resp, err := u.cfg.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, nil // no release published yet
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("GitHub is limiting requests from this network right now; try again later")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered HTTP %d", resp.StatusCode)
	}
	var gr ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&gr); err != nil {
		return nil, fmt.Errorf("could not read GitHub's answer: %w", err)
	}
	if gr.Draft || gr.Prerelease {
		return nil, nil // /releases/latest never returns these; be safe
	}
	v := strings.TrimPrefix(gr.TagName, "v")
	if _, ok := parseVersion(v); !ok {
		return nil, fmt.Errorf("the latest release has an unusable version %q", gr.TagName)
	}
	rel := &Release{Version: v, Tag: gr.TagName, Notes: gr.Body, URL: gr.HTMLURL, PublishedAt: gr.PublishedAt}
	want := u.archiveName(v)
	for _, a := range gr.Assets {
		switch a.Name {
		case want:
			rel.ArchiveURL, rel.ArchiveName = a.URL, a.Name
		case "checksums.txt":
			rel.ChecksumsURL = a.URL
		}
	}
	return rel, nil
}
