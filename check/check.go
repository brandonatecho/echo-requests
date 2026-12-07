// Package check answers, for the dependencies in a manifest, whether Echo has them, and
// builds the request for the ones it does not.
//
// A dependency the manifest pins is checked at that version. One it does not pin (no version,
// or a range) is checked at the latest version on its public registry.
package check

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/brandonatecho/echo-requests/cover"
	"github.com/brandonatecho/echo-requests/echoreq"
	"github.com/brandonatecho/echo-requests/manifest"
	"github.com/brandonatecho/echo-requests/resolve"
)

// Status is Echo's answer for one dependency at one version.
type Status string

const (
	Patched     Status = "patched"      // Echo serves an Echo build of this version that fixes advisories
	Available   Status = "available"    // Echo serves this version
	UnderReview Status = "under_review" // in Echo's vetting window; installable once review completes
	Restricted  Status = "restricted"   // Echo blocks this version (flagged malicious); never worked around
	Missing     Status = "missing"      // Echo does not have it: can be requested
	Unknown     Status = "unknown"      // could not be determined (see Detail); never requested
)

// Entry is one dependency and Echo's answer for it.
type Entry struct {
	manifest.Dep
	Checked     string `json:"checked,omitempty"`     // the version that was checked
	VersionFrom string `json:"versionFrom,omitempty"` // "pinned" or "latest"
	Status      Status `json:"status"`
	EchoVersion string `json:"echoVersion,omitempty"` // as Echo lists it, e.g. 2.18.4+echo.1
	Detail      string `json:"detail,omitempty"`
	Request     string `json:"request,omitempty"` // source/name=version to file when Missing
}

// Report is the answer for a set of manifests.
type Report struct {
	Entries  []Entry        `json:"entries"`
	Counts   map[Status]int `json:"counts"`
	Warnings []string       `json:"warnings,omitempty"` // manifest entries that were left out, and why
	Files    []FileSummary  `json:"files"`
}

// FileSummary says what one manifest contributed.
type FileSummary struct {
	File   string `json:"file"`
	Format string `json:"format"`
	Deps   int    `json:"deps"`
}

// Echo is the part of the Echo API a check needs. *echoreq.Client implements it.
type Echo interface {
	PackageVersion(ctx context.Context, source, name, version string) (*echoreq.VersionInfo, error)
}

// Latest finds the newest version of a package. *resolve.Resolver.Latest implements it.
type Latest func(ctx context.Context, source, name string) (string, error)

// Checker runs checks. Concurrency defaults to 8.
type Checker struct {
	Echo        Echo
	Latest      Latest
	Concurrency int
}

type key struct{ source, name, version string }

// Check answers for every dependency. Duplicates (the same package and checked version from
// several files) are checked once and reported once.
func (c *Checker) Check(ctx context.Context, results []*manifest.Result) *Report {
	rep := &Report{Counts: map[Status]int{}}
	var deps []manifest.Dep
	for _, r := range results {
		rep.Files = append(rep.Files, FileSummary{File: r.File, Format: r.Format, Deps: len(r.Deps)})
		for _, w := range r.Warnings {
			rep.Warnings = append(rep.Warnings, r.File+": "+w)
		}
		deps = append(deps, r.Deps...)
	}

	// Pinned versions are checked as written; the rest are resolved to the latest first.
	type job struct {
		dep      manifest.Dep
		resolved string
		from     string
		err      error
	}
	jobs := make([]*job, len(deps))
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(c.Concurrency, 8))
	for i, d := range deps {
		j := &job{dep: d, resolved: d.Version, from: "pinned"}
		jobs[i] = j
		if d.Pinned() {
			continue
		}
		j.from = "latest"
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			j.resolved, j.err = c.Latest(ctx, d.Source, d.Name)
		}()
	}
	wg.Wait()

	// one Echo lookup per distinct package version
	type answer struct {
		info *echoreq.VersionInfo
		err  error
	}
	answers := map[key]*answer{}
	var mu sync.Mutex
	for _, j := range jobs {
		if j.err != nil || j.resolved == "" {
			continue
		}
		k := key{j.dep.Source, j.dep.Name, j.resolved}
		mu.Lock()
		_, seen := answers[k]
		if !seen {
			answers[k] = &answer{}
		}
		a := answers[k]
		mu.Unlock()
		if seen {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			a.info, a.err = c.Echo.PackageVersion(ctx, k.source, k.name, k.version)
		}()
	}
	wg.Wait()

	done := map[key]bool{}
	for _, j := range jobs {
		e := Entry{Dep: j.dep, Checked: j.resolved, VersionFrom: j.from}
		switch {
		case j.err != nil:
			e.Status = Unknown
			e.Detail = "the latest version could not be found on the public registry (" + j.err.Error() + ")"
			if errors.Is(j.err, resolve.ErrNotFound) {
				e.Detail = "not found on the public registry, so there is no latest version to check; it may be a private package"
			}
		default:
			k := key{j.dep.Source, j.dep.Name, j.resolved}
			if done[k] {
				continue
			}
			done[k] = true
			classify(&e, answers[k].info, answers[k].err)
		}
		rep.Entries = append(rep.Entries, e)
	}
	sort.SliceStable(rep.Entries, func(i, j int) bool {
		a, b := rep.Entries[i], rep.Entries[j]
		if ra, rb := rank(a.Status), rank(b.Status); ra != rb {
			return ra < rb
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.Name < b.Name
	})
	for _, e := range rep.Entries {
		rep.Counts[e.Status]++
	}
	return rep
}

func rank(s Status) int {
	switch s {
	case Missing:
		return 0
	case Restricted:
		return 1
	case Unknown:
		return 2
	case UnderReview:
		return 3
	case Available:
		return 4
	}
	return 5
}

func classify(e *Entry, info *echoreq.VersionInfo, err error) {
	switch {
	case errors.Is(err, echoreq.ErrNotInCatalog):
		e.Status, e.Detail = Missing, "Echo does not carry this package"
	case err != nil:
		e.Status, e.Detail = Unknown, "the Echo lookup failed: "+err.Error()
	case !info.Found:
		e.Status, e.Detail = Missing, "Echo carries the package but not this version"
	case info.IsMalicious:
		e.Status, e.EchoVersion = Restricted, info.Version
		e.Detail = "Echo blocks this version (flagged malicious); pick another version"
	case info.IsUnderReview:
		e.Status, e.EchoVersion = UnderReview, info.Version
		e.Detail = "in Echo's vetting window; most reviews complete within 48 hours"
	case info.IsPatched:
		e.Status, e.EchoVersion = Patched, info.Version
		e.Detail = "Echo serves a patched build of this version"
	default:
		e.Status, e.EchoVersion = Available, info.Version
	}
	if e.Status == Missing {
		e.Request = echoreq.RequestValue(e.Source, e.Name, e.Checked)
	}
}

// Filing is what asking Echo for the missing dependencies did (or, for a plan, would do).
type Filing struct {
	Submitted        bool         `json:"submitted"` // false: nothing was filed
	ToFile           []string     `json:"toFile"`
	AlreadyRequested []string     `json:"alreadyRequested"`
	Filed            []string     `json:"filed"`
	RequestIDs       []int        `json:"requestIds"`
	Refused          []cover.Skip `json:"refused"`
}

// Service is what Request needs from Echo. *echoreq.Client implements it.
type Service interface {
	ListRequests(ctx context.Context) ([]echoreq.RequestItem, error)
	CreateLibraryRequest(ctx context.Context, values []string) (int, error)
}

// Request asks Echo for the Missing entries, leaving out values the account already requested.
// Without submit it only reports what it would file. Restricted, under-review and unknown
// entries are never requested.
func Request(ctx context.Context, svc Service, rep *Report, submit bool) (*Filing, error) {
	f := &Filing{Submitted: submit, ToFile: []string{}, AlreadyRequested: []string{}, Filed: []string{}, RequestIDs: []int{}, Refused: []cover.Skip{}}
	var want []string
	for _, e := range rep.Entries {
		if e.Status == Missing {
			want = append(want, e.Request)
		}
	}
	if len(want) == 0 {
		return f, nil
	}
	items, err := svc.ListRequests(ctx)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, it := range items {
		if it.ArtifactType == "library" {
			have[cover.RequestKey(it.RequestedValue)] = true
		}
	}
	for _, v := range want {
		if have[cover.RequestKey(v)] {
			f.AlreadyRequested = append(f.AlreadyRequested, v)
		} else {
			f.ToFile = append(f.ToFile, v)
		}
	}
	sort.Strings(f.ToFile)
	sort.Strings(f.AlreadyRequested)
	if !submit || len(f.ToFile) == 0 {
		return f, nil
	}
	f.Filed, f.RequestIDs, f.Refused, err = cover.File(ctx, svc, f.ToFile)
	return f, err
}
