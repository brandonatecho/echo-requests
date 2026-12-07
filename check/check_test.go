package check

import (
	"context"
	"errors"
	"slices"
	"strings"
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
	statuses map[int]*echoreq.RequestStatus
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
func (f *fakeEcho) Status(_ context.Context, id int) (*echoreq.RequestStatus, error) {
	if st, ok := f.statuses[id]; ok {
		return st, nil
	}
	return nil, errors.New("no such request")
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

// public is a fake public registry: the exact versions it publishes, as source/name@version.
func public(published ...string) Exists {
	set := map[string]bool{}
	for _, p := range published {
		set[p] = true
	}
	return func(_ context.Context, source, name, version string) (bool, error) {
		if strings.Contains(name, "flaky") {
			return false, errors.New("registry unreachable")
		}
		return set[source+"/"+name+"@"+version], nil
	}
}

func TestPrivateAndUnpublishedVersionsAreNotRequested(t *testing.T) {
	echo := &fakeEcho{}
	c := &Checker{Echo: echo, Latest: latest(nil), Upstream: public("npm/left-pad@1.3.0", "maven/org.x:y@1.0")}
	rep := c.Check(context.Background(), []*manifest.Result{
		parse(t, "package.json", `{"dependencies":{"left-pad":"1.3.0","@acme/internal-ui":"2.0.0","ghost":"9.9.9"}}`),
		parse(t, "pom.xml", `<project><dependencies>
		  <dependency><groupId>org.x</groupId><artifactId>y</artifactId><version>1.0</version></dependency>
		  <dependency><groupId>com.acme.internal</groupId><artifactId>billing-core</artifactId><version>3.4.1</version></dependency>
		  <dependency><groupId>flaky</groupId><artifactId>flaky</artifactId><version>1.0</version></dependency></dependencies></project>`),
	})
	got := byName(rep)
	if got["left-pad@1.3.0"].Status != Missing || got["org.x:y@1.0"].Status != Missing {
		t.Errorf("published versions stay requestable: %+v", rep.Entries)
	}
	for _, k := range []string{"@acme/internal-ui@2.0.0", "ghost@9.9.9", "com.acme.internal:billing-core@3.4.1"} {
		if e := got[k]; e.Status != NotPublic || e.Request != "" || e.Detail == "" {
			t.Errorf("%s must be not_public and never requested: %+v", k, e)
		}
	}
	// the registry being unreachable proves nothing: it stays requestable, with a note
	if e := got["flaky:flaky@1.0"]; e.Status != Missing || e.Request == "" || !strings.Contains(e.Detail, "could not confirm") {
		t.Errorf("an unreachable registry must not block: %+v", e)
	}
	plan, _ := Request(context.Background(), echo, rep, false)
	if !slices.Equal(plan.ToFile, []string{"maven/flaky:flaky=1.0", "maven/org.x:y=1.0", "npm/left-pad=1.3.0"}) {
		t.Errorf("only public (or unverifiable) versions are requested: %v", plan.ToFile)
	}
}

func TestMavenReleaseSuffixTwin(t *testing.T) {
	// Spring before 5.3 is published only as 5.2.9.RELEASE: the request must use that spelling, and a
	// request already filed under it counts as filed.
	echo := &fakeEcho{
		known:    map[string]*echoreq.VersionInfo{"maven/org.springframework:spring-core@4.3.5.RELEASE": {Found: true, Version: "4.3.5.RELEASE"}},
		existing: []echoreq.RequestItem{{ArtifactType: "library", RequestedValue: "maven/org.springframework:spring-webmvc=5.2.9.RELEASE", RequestID: 9}},
	}
	c := &Checker{Echo: echo, Latest: latest(nil), Upstream: public(
		"maven/org.springframework:spring-webmvc@5.2.9.RELEASE", "maven/org.springframework:spring-core@4.3.5.RELEASE", "maven/org.springframework:spring-beans@5.2.9.RELEASE")}
	rep := c.Check(context.Background(), []*manifest.Result{parse(t, "pom.xml", `<project><dependencies>
	  <dependency><groupId>org.springframework</groupId><artifactId>spring-webmvc</artifactId><version>5.2.9</version></dependency>
	  <dependency><groupId>org.springframework</groupId><artifactId>spring-core</artifactId><version>4.3.5</version></dependency>
	  <dependency><groupId>org.springframework</groupId><artifactId>spring-beans</artifactId><version>5.2.9</version></dependency></dependencies></project>`)})
	got := byName(rep)
	if e := got["org.springframework:spring-core@4.3.5.RELEASE"]; e.Status != Available || !strings.Contains(e.Detail, "4.3.5 as 4.3.5.RELEASE") {
		t.Errorf("the twin is checked against Echo, and Echo has it: %+v", e)
	}
	if e := got["org.springframework:spring-beans@5.2.9.RELEASE"]; e.Status != Missing || e.Request != "maven/org.springframework:spring-beans=5.2.9.RELEASE" {
		t.Errorf("the request uses the published spelling: %+v", e)
	}
	plan, _ := Request(context.Background(), echo, rep, false)
	if !slices.Equal(plan.ToFile, []string{"maven/org.springframework:spring-beans=5.2.9.RELEASE"}) || len(plan.AlreadyRequested) != 1 {
		t.Errorf("the bare spelling of an already-filed .RELEASE request is a duplicate: %+v", plan)
	}
}

func TestGoVersionsAreRequestedWithTheVPrefix(t *testing.T) {
	echo := &fakeEcho{}
	list, _ := manifest.ParseList("list", []byte("golang/google.golang.org/grpc=1.79.2\ngolang/github.com/x/y=v0.4.0\n"))
	c := &Checker{Echo: echo, Latest: latest(nil), Upstream: public("golang/google.golang.org/grpc@1.79.2", "golang/github.com/x/y@v0.4.0")}
	rep := c.Check(context.Background(), []*manifest.Result{list})
	plan, _ := Request(context.Background(), echo, rep, false)
	if !slices.Equal(plan.ToFile, []string{"golang/github.com/x/y=v0.4.0", "golang/google.golang.org/grpc=v1.79.2"}) {
		t.Errorf("a bare Go version is refused by the module proxy; add the v: %v", plan.ToFile)
	}
}

func TestAlreadyRequestedSaysWhereEachOneStands(t *testing.T) {
	echo := &fakeEcho{
		existing: []echoreq.RequestItem{
			{ArtifactType: "library", RequestedValue: "npm/gone=1.0.0", RequestID: 5},
			{ArtifactType: "library", RequestedValue: "npm/waiting=1.0.0", RequestID: 6},
			{ArtifactType: "library", RequestedValue: "npm/unreadable=1.0.0", RequestID: 7},
		},
		statuses: map[int]*echoreq.RequestStatus{
			5: {RequestID: 5, Items: []echoreq.StatusItem{{RequestedValue: "npm/gone=1.0.0", Status: "failed", FailureReason: "Echo couldn't find the package in the public registry"}}},
			6: {RequestID: 6, Items: []echoreq.StatusItem{{RequestedValue: "npm/waiting=1.0.0", Status: "pending"}}},
		},
	}
	c := &Checker{Echo: echo, Latest: latest(nil)}
	rep := c.Check(context.Background(), []*manifest.Result{parse(t, "package.json", `{"dependencies":{"gone":"1.0.0","waiting":"1.0.0","unreadable":"1.0.0"}}`)})
	f, err := Request(context.Background(), echo, rep, false)
	if err != nil || len(f.ToFile) != 0 || len(f.AlreadyDetail) != 3 {
		t.Fatalf("%+v %v", f, err)
	}
	st := map[string]RequestedState{}
	for _, a := range f.AlreadyDetail {
		st[a.Value] = a
	}
	if a := st["npm/gone=1.0.0"]; a.Status != "failed" || !strings.Contains(a.FailureReason, "public registry") || a.RequestID != 5 {
		t.Errorf("a rejected request must say so, with Echo's reason: %+v", a)
	}
	if st["npm/waiting=1.0.0"].Status != "pending" || st["npm/unreadable=1.0.0"].Status != "" {
		t.Errorf("states: %+v", st)
	}
}
