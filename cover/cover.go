// Package echocover reports which components of a CycloneDX BOM Echo covers (vets or builds),
// so builds can be pointed at Echo's patched libraries.
package cover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/brandonatecho/echo-requests/echoreq"
)

// Lookup resolves one package in the Echo catalog.
type Lookup func(ctx context.Context, source, name string) (*echoreq.Package, error)

// Item is one distinct package in the BOM.
type Item struct {
	Source        string `json:"source"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Covered       bool   `json:"covered"`
	EchoBuilt     bool   `json:"echoBuilt,omitempty"`
	LatestPatched string `json:"latestPatched,omitempty"`
	Malicious     bool   `json:"maliciousHistory,omitempty"`
	Error         string `json:"error,omitempty"` // lookup failed: coverage unknown, not "uncovered"
}

// Report summarises coverage over the ecosystems Echo serves libraries for.
type Report struct {
	Eligible   int    `json:"eligible"`   // distinct npm/pypi/maven/golang/nuget packages
	Covered    int    `json:"covered"`    // of those, vetted or built by Echo
	Unknown    int    `json:"unknown"`    // lookups that failed; not counted as uncovered
	Ineligible int    `json:"ineligible"` // components in other ecosystems (deb, os, ...)
	Items      []Item `json:"items"`
}

// Status is "full", "partial" or "none" (or "unknown" if nothing could be checked).
func (r *Report) Status() string {
	checked := r.Eligible - r.Unknown
	switch {
	case checked <= 0:
		return "unknown"
	case r.Covered == checked:
		return "full"
	case r.Covered == 0:
		return "none"
	}
	return "partial"
}

// Ref is a package identity extracted from a purl.
type Ref struct{ Source, Name, Version string }

// ParsePurl maps a package URL to Echo's catalog naming:
// maven "group:artifact", nuget id, npm "@scope/name", pypi normalised name, golang module path.
func ParsePurl(purl string) (Ref, bool) {
	rest, ok := strings.CutPrefix(purl, "pkg:")
	if !ok {
		return Ref{}, false
	}
	rest, _, _ = strings.Cut(rest, "#")
	rest, _, _ = strings.Cut(rest, "?")
	typ, rest, ok := strings.Cut(rest, "/")
	if !ok {
		return Ref{}, false
	}
	path, ver, _ := strings.Cut(rest, "@")
	// golang versions are "@v1.2.3"; npm scopes are encoded as %40 so the first "@" is the version separator
	path, err := url.PathUnescape(path)
	if err != nil || path == "" {
		return Ref{}, false
	}
	if v, err := url.PathUnescape(ver); err == nil {
		ver = v
	}
	switch typ {
	case "maven":
		g, a, ok := strings.Cut(path, "/")
		if !ok || a == "" {
			return Ref{}, false
		}
		return Ref{"maven", g + ":" + a, ver}, true
	case "nuget":
		return Ref{"nuget", path, ver}, true
	case "npm":
		return Ref{"npm", path, ver}, true
	case "pypi":
		n := strings.ToLower(strings.NewReplacer("_", "-", ".", "-").Replace(path))
		return Ref{"pypi", n, ver}, true
	case "golang":
		return Ref{"golang", path, ver}, true
	}
	return Ref{}, false
}

// BOMPurls lists the package URL of every component of a CycloneDX BOM (empty when absent).
func BOMPurls(bom []byte) ([]string, error) {
	var doc struct {
		Components []struct {
			Purl string `json:"purl"`
		} `json:"components"`
	}
	if err := json.Unmarshal(bom, &doc); err != nil {
		return nil, fmt.Errorf("parse bom: %w", err)
	}
	purls := make([]string, len(doc.Components))
	for i, c := range doc.Components {
		purls[i] = c.Purl
	}
	return purls, nil
}

// Analyze checks every distinct eligible component of a CycloneDX BOM against the catalog.
func Analyze(ctx context.Context, bom []byte, lookup Lookup, concurrency int) (*Report, error) {
	purls, err := BOMPurls(bom)
	if err != nil {
		return nil, err
	}
	return AnalyzePurls(ctx, purls, lookup, concurrency)
}

// AnalyzePurls is Analyze for a list of package URLs (components without a purl are counted
// as ineligible).
func AnalyzePurls(ctx context.Context, purls []string, lookup Lookup, concurrency int) (*Report, error) {
	var refs []Ref
	ineligible := 0
	for _, purl := range purls {
		r, ok := ParsePurl(purl)
		if !ok {
			ineligible++
			continue
		}
		refs = append(refs, r)
	}
	rep, err := AnalyzeRefs(ctx, refs, lookup, concurrency)
	if err != nil {
		return nil, err
	}
	rep.Ineligible = ineligible
	return rep, nil
}

// ParseValues turns source/name=version lines into refs. Blank lines and lines starting
// with "#" are ignored; a line that does not parse is an error naming it.
func ParseValues(lines []string) ([]Ref, error) {
	var refs []Ref
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		src, name, ver, ok := echoreq.ParseRequestValue(l)
		if !ok || !slices.Contains(echoreq.LibrarySources, src) {
			return nil, fmt.Errorf("%q: expected source/name=version with source one of %s", l, strings.Join(echoreq.LibrarySources, ", "))
		}
		refs = append(refs, Ref{Source: src, Name: name, Version: ver})
	}
	return refs, nil
}

// AnalyzeRefs checks every distinct package in refs against the catalog, one lookup per
// package however many versions are listed.
func AnalyzeRefs(ctx context.Context, refs []Ref, lookup Lookup, concurrency int) (*Report, error) {
	seen := map[string]bool{}
	rep := &Report{}
	var uniq []Ref
	for _, r := range refs {
		k := r.Source + "\x00" + r.Name + "\x00" + r.Version
		if seen[k] {
			continue
		}
		seen[k] = true
		uniq = append(uniq, r)
	}
	refs = uniq
	if concurrency < 1 {
		concurrency = 1
	}
	items := make([]Item, len(refs))
	cache := map[string]*echoreq.Package{}
	errs := map[string]error{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, concurrency)
	for i, r := range refs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			key := r.Source + "\x00" + r.Name
			mu.Lock()
			p, hit := cache[key]
			e, ehit := errs[key]
			mu.Unlock()
			if !hit && !ehit {
				p, e = lookup(ctx, r.Source, r.Name)
				mu.Lock()
				cache[key], errs[key] = p, e
				mu.Unlock()
			}
			it := Item{Source: r.Source, Name: r.Name, Version: r.Version}
			switch {
			case e == nil && p != nil:
				it.Covered, it.EchoBuilt, it.LatestPatched, it.Malicious = p.Covered(), p.IsEchoBuilt, p.LatestPatchedVersion, p.HasMaliciousHistory
			case errors.Is(e, echoreq.ErrNotInCatalog):
			default:
				if e != nil {
					it.Error = e.Error()
				}
			}
			items[i] = it
		}()
	}
	wg.Wait()
	sort.Slice(items, func(i, j int) bool {
		if items[i].Covered != items[j].Covered {
			return !items[i].Covered // uncovered first
		}
		return items[i].Source+items[i].Name < items[j].Source+items[j].Name
	})
	rep.Items, rep.Eligible = items, len(items)
	for _, it := range items {
		switch {
		case it.Error != "":
			rep.Unknown++
		case it.Covered:
			rep.Covered++
		}
	}
	return rep, nil
}
