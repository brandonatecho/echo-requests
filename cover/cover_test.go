package cover

import (
	"context"
	"errors"
	"testing"

	"github.com/brandonatecho/echo-requests/echoreq"
)

func TestParsePurl(t *testing.T) {
	cases := map[string]Ref{
		"pkg:maven/com.fasterxml.jackson.core/jackson-databind@2.18.4?type=jar": {"maven", "com.fasterxml.jackson.core:jackson-databind", "2.18.4"},
		"pkg:nuget/Newtonsoft.Json@12.0.3":                                      {"nuget", "Newtonsoft.Json", "12.0.3"},
		"pkg:npm/%40angular/core@14.2.8":                                        {"npm", "@angular/core", "14.2.8"},
		"pkg:npm/lodash@4.17.21":                                                {"npm", "lodash", "4.17.21"},
		"pkg:pypi/Typing_Extensions@4.0":                                        {"pypi", "typing-extensions", "4.0"},
		"pkg:golang/github.com/gin-gonic/gin@v1.9.1":                            {"golang", "github.com/gin-gonic/gin", "v1.9.1"},
	}
	for in, want := range cases {
		got, ok := ParsePurl(in)
		if !ok || got != want {
			t.Errorf("%s: got %+v ok=%v want %+v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "pkg:deb/debian/curl@7", "pkg:maven/onlygroup", "notapurl", "pkg:cargo/x@1"} {
		if _, ok := ParsePurl(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func TestAnalyzeCountsAndNeverTreatsErrorsAsUncovered(t *testing.T) {
	bom := []byte(`{"components":[
	 {"purl":"pkg:maven/a/served@1"},
	 {"purl":"pkg:maven/a/served@2"},
	 {"purl":"pkg:maven/b/missing@1"},
	 {"purl":"pkg:nuget/Flaky@1"},
	 {"purl":"pkg:deb/debian/curl@7"},
	 {"purl":""}]}`)
	calls := 0
	lookup := func(_ context.Context, source, name string) (*echoreq.Package, error) {
		calls++
		switch name {
		case "a:served":
			return &echoreq.Package{IsVetted: true, IsEchoBuilt: true, LatestPatchedVersion: "2+echo.1"}, nil
		case "b:missing":
			return nil, echoreq.ErrNotInCatalog
		}
		return nil, errors.New("boom")
	}
	r, err := Analyze(context.Background(), bom, lookup, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Eligible != 4 || r.Covered != 2 || r.Unknown != 1 || r.Ineligible != 2 {
		t.Fatalf("%+v", r)
	}
	if calls != 3 { // served@1 and served@2 share one lookup
		t.Fatalf("lookups should be cached per package, got %d", calls)
	}
	if r.Status() != "partial" {
		t.Fatalf("status %s", r.Status())
	}
	if (&Report{Eligible: 2, Unknown: 2}).Status() != "unknown" {
		t.Fatal("all-errors must be unknown, not none")
	}
}
