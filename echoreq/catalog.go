package echoreq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// ErrNotInCatalog means Echo has no record of the package.
var ErrNotInCatalog = errors.New("package not in Echo catalog")

// Package is the subset of Echo's package record used for coverage reporting.
type Package struct {
	Name                 string
	Source               string
	IsVetted             bool
	IsEchoBuilt          bool
	HasMaliciousHistory  bool
	LatestPatchedVersion string
}

// Covered reports whether Echo vets or builds this package. A package can still resolve
// through Echo's index as an upstream passthrough without being covered.
func (p *Package) Covered() bool { return p.IsVetted || p.IsEchoBuilt }

// LibrarySources are the ecosystems Echo serves libraries for.
var LibrarySources = []string{"npm", "pypi", "maven", "golang", "nuget"}

// Package looks one package up in the Echo catalog (GET /api/v2/packages/{source}/{name}).
// source is one of LibrarySources. A package Echo does not know returns ErrNotInCatalog.
func (c *Client) Package(ctx context.Context, source, name string) (*Package, error) {
	switch source {
	case "npm", "pypi", "maven", "golang", "nuget":
	default:
		return nil, fmt.Errorf("unsupported source %q", source)
	}
	b, err := c.Do(ctx, http.MethodGet, "/api/v2/packages/"+source+"/"+url.PathEscape(name), nil)
	switch {
	case IsStatus(err, http.StatusNotFound):
		return nil, ErrNotInCatalog
	case err != nil:
		return nil, fmt.Errorf("echo catalog %s/%s: %w", source, name, err)
	}
	var body struct {
		Name                 string          `json:"name"`
		Source               string          `json:"source"`
		IsVetted             bool            `json:"isVetted"`
		IsEchoBuilt          bool            `json:"isEchoBuilt"`
		HasMaliciousHistory  bool            `json:"hasMaliciousHistory"`
		LatestPatchedVersion json.RawMessage `json:"latestPatchedVersion"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return nil, fmt.Errorf("echo catalog %s/%s: %w", source, name, err)
	}
	return &Package{
		Name: body.Name, Source: body.Source, IsVetted: body.IsVetted, IsEchoBuilt: body.IsEchoBuilt,
		HasMaliciousHistory: body.HasMaliciousHistory, LatestPatchedVersion: firstString(body.LatestPatchedVersion),
	}, nil
}

// firstString accepts the API's string-or-array encoding of latestPatchedVersion.
func firstString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var a []string
	if json.Unmarshal(raw, &a) == nil && len(a) > 0 {
		return a[0]
	}
	return ""
}
