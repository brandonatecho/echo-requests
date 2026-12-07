package echoreq

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// VersionInfo is what Echo knows about one version of a package.
type VersionInfo struct {
	Found bool // Echo has this version (as an Echo build, or vetted upstream)
	// Version is the version Echo lists. It can carry a build suffix: the Echo build of
	// 2.18.4 is listed as 2.18.4+echo.1, and installs under the plain 2.18.4.
	Version       string
	IsEchoBuilt   bool
	IsPatched     bool // an Echo build that fixes an advisory
	IsMalicious   bool // flagged malicious: Echo does not serve it
	IsUnderReview bool // in the vetting window: not installable yet
	IsFrontier    bool
	// LatestPullable is the newest installable version of the whole package ("" if none).
	LatestPullable string
}

type versionRow struct {
	Version       string `json:"version"`
	IsFrontier    bool   `json:"isFrontier"`
	IsEchoBuilt   bool   `json:"isEchoBuilt"`
	IsPatched     bool   `json:"isPatched"`
	IsMalicious   bool   `json:"isMalicious"`
	IsUnderReview bool   `json:"isUnderReview"`
}

type versionsPage struct {
	Data       []versionRow `json:"data"`
	Pagination struct {
		TotalItems int `json:"totalItems"`
	} `json:"pagination"`
	LatestPullableVersion string `json:"latestPullableVersion"`
}

func (c *Client) versionsPage(ctx context.Context, source, name string, q url.Values) (*versionsPage, error) {
	b, err := c.Do(ctx, http.MethodGet, "/api/v2/packages/"+source+"/"+url.PathEscape(name)+"/versions?"+q.Encode(), nil)
	switch {
	case IsStatus(err, http.StatusNotFound):
		return nil, ErrNotInCatalog
	case err != nil:
		return nil, fmt.Errorf("echo versions %s/%s: %w", source, name, err)
	}
	var p versionsPage
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("echo versions %s/%s: %w", source, name, err)
	}
	return &p, nil
}

// matches reports whether a listed version is the requested one: the same string, or an Echo
// build of it (2.18.4+echo.1).
func matches(listed, want string) bool {
	want = strings.TrimPrefix(want, "v")
	l := strings.TrimPrefix(listed, "v")
	return l == want || strings.HasPrefix(l, want+"+")
}

// PackageVersion asks Echo about one exact version of a library
// (GET /api/v2/packages/{source}/{name}/versions). A package Echo does not know returns
// ErrNotInCatalog; a known package without that version returns Found=false.
func (c *Client) PackageVersion(ctx context.Context, source, name, version string) (*VersionInfo, error) {
	switch source {
	case "npm", "pypi", "maven", "golang", "nuget":
	default:
		return nil, fmt.Errorf("unsupported source %q", source)
	}
	p, err := c.versionsPage(ctx, source, name, url.Values{"search": {strings.TrimPrefix(version, "v")}, "pageSize": {"200"}})
	if err != nil {
		return nil, err
	}
	rows := p.Data
	if p.Pagination.TotalItems > len(rows) { // a very short version string matched too many: ask for it exactly
		ex, err := c.versionsPage(ctx, source, name, url.Values{"version": {version}, "pageSize": {"50"}})
		if err != nil {
			return nil, err
		}
		rows = append(rows, ex.Data...)
	}
	info := &VersionInfo{LatestPullable: p.LatestPullableVersion}
	for _, r := range rows {
		if !matches(r.Version, version) {
			continue
		}
		// prefer the Echo build, then a patched one, if several rows match
		if info.Found && !r.IsEchoBuilt && !r.IsPatched {
			continue
		}
		info.Found, info.Version = true, r.Version
		info.IsEchoBuilt, info.IsPatched, info.IsMalicious = r.IsEchoBuilt, r.IsPatched, r.IsMalicious
		info.IsUnderReview, info.IsFrontier = r.IsUnderReview, r.IsFrontier
	}
	return info, nil
}
