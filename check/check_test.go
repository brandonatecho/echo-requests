package check

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/brandonatecho/echo-requests/echoreq"
	"github.com/brandonatecho/echo-requests/manifest"
	"github.com/brandonatecho/echo-requests/resolve"
)

type fakeEcho struct {
	calls atomic.Int32
	// "source/name@version" -> answer
	known    map[string]*echoreq.VersionInfo
	packages map[string]bool // packages Echo carries (any version)
	existing []echoreq.RequestItem
	filed    [][]string
}

func (f *fakeEcho) PackageVersion(_ context.Context, source, name, version string) (*echoreq.VersionInfo, error) {
	f.calls.Add(1)
	if info, ok := f.known[source+"/"+name+"@"+version]; ok {
		return info, nil
	}
	if f.packages[source+"/"+name] {
		return &echoreq.VersionInfo{}, nil
	}
	if name == "flaky" {
		return nil, errors.New("boom")
	}
	return nil, echoreq.ErrNotInCatalog
}
func (f *fakeEcho) ListRequests(context.Context) ([]echoreq.RequestItem, error) {
	return f.existing, nil
}
func (f *fakeEcho) CreateLibraryRequest(_ context.Context, v []string) (int, error) {
	f.filed = append(f.filed, v)
	return 77, nil
}

func parse(t *testing.T, file, content string) *manifest.Result {
	t.Helper()
	r, err := manifest.Parse(file, []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func latest(versions map[string]string) Latest {
	return func(_ context.Context, source, name string) (string, error) {
		if v, ok := versions[source+"/"+name]; ok {
			return v, nil
		}
		return "", resolve.ErrNotFound
	}
}

func byName(r *Report) map[string]Entry {
	m := map[string]Entry{}
	for _, e := range r.Entries {
		m[e.Name+"@"+e.Checked] = e
	}
	return m
}

func TestCheckEveryStatusPinnedAndLatest(t *testing.T) {
	echo := &fakeEcho{
		known: map[string]*echoreq.VersionInfo{
			"pypi/requests@2.31.0": {Found: true, Version: "2.31.0+echo.1", IsPatched: true, IsEchoBuilt: true},
			"pypi/flask@3.0.4":     {Found: true, Version: "3.0.4", IsUnderReview: true},
			"pypi/evil@1.0.0":      {Found: true, Version: "1.0.0", IsMalicious: true},
			"pypi/django@5.1.0":    {Found: true, Version: "5.1.0"}, // the latest, resolved from upstream
		},
		packages: map[string]bool{"pypi/numpy": true}, // carried, but not at 1.24.0
	}
	c := &Checker{Echo: echo, Latest: latest(map[string]string{"pypi/django": "5.1.0", "pypi/left": "9.9.9"})}
	rep := c.Check(context.Background(), []*manifest.Result{parse(t, "requirements.txt", `
requests==2.31.0
flask==3.0.4
evil==1.0.0
numpy==1.24.0
django
left
nowhere==1.0
flaky==2.0
private-only
`)})
	got := byName(rep)
	want := map[string]Status{
		"requests@2.31.0": Patched, "flask@3.0.4": UnderReview, "evil@1.0.0": Restricted,
		"numpy@1.24.0": Missing, "django@5.1.0": Available, "left@9.9.9": Missing,
		"nowhere@1.0": Missing, "flaky@2.0": Unknown, "private-only@": Unknown,
	}
	for k, st := range want {
		if got[k].Status != st {
			t.Errorf("%s: %s (%s), want %s", k, got[k].Status, got[k].Detail, st)
		}
	}
	if got["django@5.1.0"].VersionFrom != "latest" || got["requests@2.31.0"].VersionFrom != "pinned" {
		t.Errorf("version source: %+v %+v", got["django@5.1.0"], got["requests@2.31.0"])
	}
	if got["requests@2.31.0"].EchoVersion != "2.31.0+echo.1" {
		t.Errorf("echo version: %+v", got["requests@2.31.0"])
	}
	if got["left@9.9.9"].Request != "pypi/left=9.9.9" || got["flask@3.0.4"].Request != "" || got["flaky@2.0"].Request != "" || got["private-only@"].Request != "" {
		t.Errorf("only missing entries carry a request: %+v", rep.Entries)
	}
	if rep.Counts[Missing] != 3 || rep.Entries[0].Status != Missing {
		t.Errorf("missing first, %+v", rep.Counts)
	}
}

func TestCheckDedupesAcrossFilesAndLooksUpOncePerVersion(t *testing.T) {
	echo := &fakeEcho{}
	c := &Checker{Echo: echo, Latest: latest(map[string]string{"npm/lodash": "4.17.21"})}
	rep := c.Check(context.Background(), []*manifest.Result{
		parse(t, "a/package.json", `{"dependencies":{"lodash":"4.17.21"}}`),
		parse(t, "b/package.json", `{"dependencies":{"lodash":"^4.0.0"}}`), // resolves to the same latest
		parse(t, "go.mod", "module x\nrequire github.com/a/b v1.0.0\n"),
	})
	if len(rep.Entries) != 2 || echo.calls.Load() != 2 {
		t.Fatalf("entries=%d lookups=%d: %+v", len(rep.Entries), echo.calls.Load(), rep.Entries)
	}
	if len(rep.Files) != 3 {
		t.Errorf("files: %+v", rep.Files)
	}
}

func TestRequestFilesOnlyMissingAndSkipsDuplicates(t *testing.T) {
	echo := &fakeEcho{
		known:    map[string]*echoreq.VersionInfo{"npm/ok@1.0.0": {Found: true, Version: "1.0.0"}, "npm/review@1.0.0": {Found: true, IsUnderReview: true}},
		existing: []echoreq.RequestItem{{ArtifactType: "library", RequestedValue: "NPM/Already=1.0.0"}, {ArtifactType: "image", RequestedValue: "npm/new=1.0.0"}},
	}
	c := &Checker{Echo: echo, Latest: latest(nil)}
	rep := c.Check(context.Background(), []*manifest.Result{parse(t, "package.json", `{"dependencies":{"ok":"1.0.0","review":"1.0.0","already":"1.0.0","new":"1.0.0","flaky":"1.0.0"}}`)})

	plan, err := Request(context.Background(), echo, rep, false)
	if err != nil || plan.Submitted || len(echo.filed) != 0 {
		t.Fatalf("a plan must not file: %+v %v", plan, err)
	}
	if !slices.Equal(plan.ToFile, []string{"npm/new=1.0.0"}) || !slices.Equal(plan.AlreadyRequested, []string{"npm/already=1.0.0"}) {
		t.Fatalf("an image request must not count as a library request: %+v", plan)
	}
	out, err := Request(context.Background(), echo, rep, true)
	if err != nil || !slices.Equal(out.Filed, []string{"npm/new=1.0.0"}) || out.RequestIDs[0] != 77 || len(echo.filed) != 1 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	// nothing missing: Echo is not even asked for the existing requests
	none, err := Request(context.Background(), echo, &Report{Entries: []Entry{{Status: Available}}}, true)
	if err != nil || len(none.Filed) != 0 || len(echo.filed) != 1 {
		t.Fatalf("%+v %v", none, err)
	}
}
