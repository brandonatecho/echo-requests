package cover

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/brandonatecho/echo-requests/echoreq"
)

func TestPlanRequests(t *testing.T) {
	rep := &Report{Items: []Item{
		{Source: "npm", Name: "lodash", Version: "4.17.21", Covered: true},
		{Source: "npm", Name: "left-pad", Version: "1.3.0"},
		{Source: "npm", Name: "axios", Version: "1.6.7"},
		{Source: "golang", Name: "github.com/x/y", Version: "v1.2.3"},
		{Source: "pypi", Name: "flaky", Version: "1.0", Error: "boom"},
		{Source: "nuget", Name: "NoVersion", Version: ""},
		{Source: "npm", Name: "left-pad", Version: "1.3.0"},
	}}
	// Echo stores Go versions normalized with a v prefix, and may differ in case
	p := PlanRequests(rep, []string{"NPM/Axios=1.6.7", "golang/github.com/x/y=1.2.3"})
	if want := []string{"npm/left-pad=1.3.0"}; !slices.Equal(p.ToFile, want) {
		t.Fatalf("toFile=%v want %v", p.ToFile, want)
	}
	if len(p.AlreadyRequested) != 2 {
		t.Fatalf("already=%v", p.AlreadyRequested)
	}
	if len(p.Skipped) != 2 || !strings.Contains(p.Skipped[0].Reason+p.Skipped[1].Reason, "lookup failed") {
		t.Fatalf("a failed lookup and a missing version must be skipped, not requested: %+v", p.Skipped)
	}
}

func TestParseValues(t *testing.T) {
	refs, err := ParseValues([]string{"# comment", "", "npm/axios=1.6.7", "  maven/a:b=2  "})
	if err != nil || len(refs) != 2 || refs[1] != (Ref{"maven", "a:b", "2"}) {
		t.Fatalf("refs=%+v err=%v", refs, err)
	}
	for _, bad := range []string{"axios", "deb/curl=7.0", "npm/axios"} {
		if _, err := ParseValues([]string{bad}); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

type fakeSvc struct {
	covered  map[string]bool
	existing []echoreq.RequestItem
	calls    [][]string
	create   func(values []string) (int, error)
}

func (f *fakeSvc) Package(_ context.Context, _, name string) (*echoreq.Package, error) {
	if f.covered[name] {
		return &echoreq.Package{IsVetted: true}, nil
	}
	return nil, echoreq.ErrNotInCatalog
}
func (f *fakeSvc) ListRequests(context.Context) ([]echoreq.RequestItem, error) {
	return f.existing, nil
}
func (f *fakeSvc) CreateLibraryRequest(_ context.Context, v []string) (int, error) {
	f.calls = append(f.calls, v)
	return f.create(v)
}

func refs(vals ...string) []Ref {
	r, _ := ParseValues(vals)
	return r
}

func TestRunDryRunFilesNothing(t *testing.T) {
	f := &fakeSvc{covered: map[string]bool{"lodash": true}, create: func([]string) (int, error) { t.Fatal("dry run must not file"); return 0, nil }}
	out, err := Run(context.Background(), f, refs("npm/lodash=4", "npm/left-pad=1"), false)
	if err != nil || out.Submitted || len(out.Plan.ToFile) != 1 || len(f.calls) != 0 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestRunDropsRefusedValuesAndRetries(t *testing.T) {
	f := &fakeSvc{create: func(v []string) (int, error) {
		if slices.Contains(v, "npm/bad=1") {
			return 0, &echoreq.APIError{Status: 400, Invalid: []echoreq.InvalidItem{{Index: slices.Index(v, "npm/bad=1"), Value: "npm/bad=1", Reason: "nope"}}}
		}
		return 9, nil
	}}
	out, err := Run(context.Background(), f, refs("npm/a=1", "npm/bad=1", "npm/c=1"), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 || len(f.calls[1]) != 2 {
		t.Fatalf("expected a retry without the refused value: %v", f.calls)
	}
	if !slices.Equal(out.Filed, []string{"npm/a=1", "npm/c=1"}) || len(out.Refused) != 1 || out.RequestIDs[0] != 9 {
		t.Fatalf("out=%+v", out)
	}
}

func TestRunReportsPartialProgressOnFailure(t *testing.T) {
	n := 0
	f := &fakeSvc{create: func([]string) (int, error) {
		if n++; n == 2 {
			return 0, &echoreq.APIError{Status: 403, Path: "/api/v2/requests"}
		}
		return n, nil
	}}
	var many []string
	for i := range echoreq.MaxRequestValues + 5 {
		many = append(many, "npm/p"+string(rune('a'+i%26))+strings.Repeat("x", i/26)+"=1")
	}
	out, err := Run(context.Background(), f, refs(many...), true)
	if err == nil || !echoreq.IsStatus(err, 403) || len(out.Filed) != echoreq.MaxRequestValues {
		t.Fatalf("the first batch is filed and the failure reported: filed=%d err=%v", len(out.Filed), err)
	}
}

// End to end against a fake Echo: catalog lookup, duplicate detection and filing.
func TestRunAgainstFakeEcho(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/auth/token":
			_, _ = w.Write([]byte(`{"token":"jwt"}`))
		case strings.HasPrefix(r.URL.Path, "/api/v2/packages/npm/lodash"):
			_, _ = w.Write([]byte(`{"isVetted":true}`))
		case strings.HasPrefix(r.URL.Path, "/api/v2/packages/"):
			http.NotFound(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/requests":
			_, _ = w.Write([]byte(`[{"requestId":1,"id":1,"artifactType":"library","requestedValue":"npm/axios=1.6.7","isLive":false}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/requests":
			posts.Add(1)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":5}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := echoreq.New("n", "k")
	c.Base = srv.URL
	purls := []string{"pkg:npm/lodash@4.17.21", "pkg:npm/axios@1.6.7", "pkg:npm/left-pad@1.3.0", "pkg:deb/debian/curl@7"}
	out, err := RunPurls(context.Background(), c, purls, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Filed, []string{"npm/left-pad=1.3.0"}) || posts.Load() != 1 || out.Coverage.Ineligible != 1 {
		t.Fatalf("out=%+v posts=%d", out, posts.Load())
	}
}

func TestRequestKeyTreatsMavenReleaseTwinsAsOne(t *testing.T) {
	if RequestKey("maven/org.springframework:spring-webmvc=5.2.9") != RequestKey("MAVEN/org.springframework:spring-webmvc=5.2.9.RELEASE") {
		t.Error("5.2.9 and 5.2.9.RELEASE are one Spring release")
	}
	if RequestKey("maven/a:b=1.0.RELEASE") == RequestKey("maven/a:b=1.1") {
		t.Error("different versions stay different")
	}
	if RequestKey("npm/x=1.0.RELEASE") == RequestKey("npm/x=1.0") {
		t.Error("the suffix is a Maven convention only")
	}
}
