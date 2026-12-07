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
	"strings"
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
	Missing     Status = "missing"      // Echo does not have it, and the public registry does: can be requested
	NotPublic   Status = "not_public"   // not on the ecosystem's public registry (private package, or never published): Echo only builds public packages, so never requested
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

// Exists reports whether the public registry publishes an exact version. *resolve.Resolver.Exists
// implements it.
type Exists func(ctx context.Context, source, name, version string) (bool, error)

// Checker runs checks. Concurrency defaults to 8.
type Checker struct {
	Echo   Echo
	Latest Latest
	// Upstream, when set, confirms that a version Echo does not have is published on the public
	// registry before it can be requested. Echo only builds public packages, so a private package or a
	// version that was never published would be refused. Without it nothing is verified.
	Upstream    Exists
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
	c.verifyUpstream(ctx, rep.Entries, sem)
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
	case NotPublic:
		return 2
	case Unknown:
		return 3
	case UnderReview:
		return 4
	case Available:
		return 5
	}
	return 6
}

// verifyUpstream confirms, for each pinned version Echo is missing, that the public registry
// publishes it. A version that is not there becomes NotPublic and is never requested. Maven is the
// one ecosystem where the same release can be spelled two ways: Spring before 5.3 is published with a
// ".RELEASE" suffix, so 5.2.9 is looked up as 5.2.9.RELEASE and the request uses what the registry has.
// A registry that cannot be reached leaves the entry Missing, with a note, rather than blocking it.
func (c *Checker) verifyUpstream(ctx context.Context, entries []Entry, sem chan struct{}) {
	if c.Upstream == nil {
		return
	}
	var wg sync.WaitGroup
	for i := range entries {
		e := &entries[i]
		if e.Status != Missing || e.VersionFrom != "pinned" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ok, err := c.Upstream(ctx, e.Source, e.Name, e.Checked)
			switch {
			case err != nil:
				e.Detail += " (could not confirm it is on the public registry: " + err.Error() + ")"
				return
			case ok:
				return
			}
			if e.Source == "maven" && !strings.HasSuffix(e.Checked, ".RELEASE") {
				twin := e.Checked + ".RELEASE"
				if tok, terr := c.Upstream(ctx, e.Source, e.Name, twin); terr == nil && tok {
					was := e.Checked
					info, perr := c.Echo.PackageVersion(ctx, e.Source, e.Name, twin)
					e.Checked, e.Request, e.EchoVersion = twin, "", ""
					classify(e, info, perr)
					e.Detail = "the public registry publishes " + was + " as " + twin + "; " + e.Detail
					return
				}
			}
			e.Status, e.Request, e.EchoVersion = NotPublic, "", ""
			e.Detail = "not found on the public registry (a private or internal package, or a version that was never published). Echo only builds public packages, so it is not requested"
		}()
	}
	wg.Wait()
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
		e.Request = echoreq.RequestValue(e.Source, e.Name, requestVersion(e.Source, e.Checked))
	}
}

// requestVersion is the spelling Echo needs: Go versions carry the "v" prefix (the module proxy only
// knows v1.2.3, so a bare 1.2.3 would be refused).
func requestVersion(source, v string) string {
	if source == "golang" && !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

// RequestedState is where a value that was already requested stands, so it is not just "left out":
// a request Echo is not adding (with the reason) reads very differently from one still in review.
type RequestedState struct {
	Value         string `json:"value"`
	RequestID     int    `json:"requestId"`
	Status        string `json:"status,omitempty"` // pending | accepted | completed | failed; empty if it could not be read
	FailureReason string `json:"failureReason,omitempty"`
}

// Filing is what asking Echo for the missing dependencies did (or, for a plan, would do).
type Filing struct {
	Submitted        bool             `json:"submitted"` // false: nothing was filed
	ToFile           []string         `json:"toFile"`
	AlreadyRequested []string         `json:"alreadyRequested"`
	AlreadyDetail    []RequestedState `json:"alreadyDetail"`
	Filed            []string         `json:"filed"`
	RequestIDs       []int            `json:"requestIds"`
	Refused          []cover.Skip     `json:"refused"`
}

// Service is what Request needs from Echo. *echoreq.Client implements it.
type Service interface {
	ListRequests(ctx context.Context) ([]echoreq.RequestItem, error)
	CreateLibraryRequest(ctx context.Context, values []string) (int, error)
	Status(ctx context.Context, requestID int) (*echoreq.RequestStatus, error)
}

// Request asks Echo for the Missing entries, leaving out values the account already requested (and
// saying where each of those stands). Without submit it only reports what it would file. Restricted,
// under-review, not-public and unknown entries are never requested.
func Request(ctx context.Context, svc Service, rep *Report, submit bool) (*Filing, error) {
	f := &Filing{Submitted: submit, ToFile: []string{}, AlreadyRequested: []string{}, AlreadyDetail: []RequestedState{}, Filed: []string{}, RequestIDs: []int{}, Refused: []cover.Skip{}}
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
	have := map[string]echoreq.RequestItem{}
	for _, it := range items {
		if it.ArtifactType == "library" {
			have[cover.RequestKey(it.RequestedValue)] = it
		}
	}
	seen := map[string]bool{}
	for _, v := range want {
		k := cover.RequestKey(v)
		if seen[k] {
			continue
		}
		seen[k] = true
		if it, ok := have[k]; ok {
			f.AlreadyRequested = append(f.AlreadyRequested, v)
			f.AlreadyDetail = append(f.AlreadyDetail, RequestedState{Value: v, RequestID: it.RequestID})
		} else {
			f.ToFile = append(f.ToFile, v)
		}
	}
	sort.Strings(f.ToFile)
	sort.Strings(f.AlreadyRequested)
	sort.Slice(f.AlreadyDetail, func(i, j int) bool { return f.AlreadyDetail[i].Value < f.AlreadyDetail[j].Value })
	fillStates(ctx, svc, f.AlreadyDetail)
	if !submit || len(f.ToFile) == 0 {
		return f, nil
	}
	f.Filed, f.RequestIDs, f.Refused, err = cover.File(ctx, svc, f.ToFile)
	return f, err
}

// fillStates reads where each already-requested value stands. Best effort: a value whose state cannot
// be read keeps an empty Status.
func fillStates(ctx context.Context, svc Service, states []RequestedState) {
	byRequest := map[int]*echoreq.RequestStatus{}
	for i := range states {
		id := states[i].RequestID
		st, done := byRequest[id]
		if !done {
			st, _ = svc.Status(ctx, id) // nil on error
			byRequest[id] = st
		}
		if st == nil {
			continue
		}
		for _, it := range st.Items {
			if cover.RequestKey(it.RequestedValue) == cover.RequestKey(states[i].Value) {
				states[i].Status, states[i].FailureReason = it.Status, it.FailureReason
			}
		}
	}
}
