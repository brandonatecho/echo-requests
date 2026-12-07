package echoreq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseRequestValue(t *testing.T) {
	ok := map[string][3]string{
		"npm/axios=1.6.7":                          {"npm", "axios", "1.6.7"},
		"npm/@babel/core=7.0.0":                    {"npm", "@babel/core", "7.0.0"},
		"maven/org.apache:log4j-core=2.17.1":       {"maven", "org.apache:log4j-core", "2.17.1"},
		" golang/github.com/gin-gonic/gin=v1.9.1 ": {"golang", "github.com/gin-gonic/gin", "v1.9.1"},
	}
	for in, want := range ok {
		s, n, v, good := ParseRequestValue(in)
		if !good || [3]string{s, n, v} != want {
			t.Errorf("%q: got %q %q %q %v", in, s, n, v, good)
		}
	}
	for _, bad := range []string{"", "axios", "npm/axios", "npm/axios=", "npm/=1", "/axios=1"} {
		if _, _, _, good := ParseRequestValue(bad); good {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func fakeEcho(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/token" {
			_, _ = w.Write([]byte(`{"token":"jwt"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer jwt" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	c := New("n", "k")
	c.Base = srv.URL
	return c
}

func TestCreateLibraryRequest(t *testing.T) {
	var got map[string]any
	c := fakeEcho(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v2/requests" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":42,"artifactType":"library"}`))
	})
	id, err := c.CreateLibraryRequest(context.Background(), []string{"npm/axios=1.6.7"})
	if err != nil || id != 42 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	if got["type"] != "library" || len(got["requestedValues"].([]any)) != 1 {
		t.Fatalf("body %v", got)
	}
}

func TestCreateLibraryRequestInvalidItemsAnd403(t *testing.T) {
	status := http.StatusBadRequest
	c := fakeEcho(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"statusCode":400,"message":"bad","invalidItems":[{"index":1,"value":"npm/x=latest","reason":"needs an exact version","example":"npm/x=1.0.0"}]}`))
	})
	_, err := c.CreateLibraryRequest(context.Background(), []string{"npm/a=1", "npm/x=latest"})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 400 || len(ae.Invalid) != 1 || ae.Invalid[0].Index != 1 {
		t.Fatalf("invalidItems must be surfaced: %#v", err)
	}
	status = http.StatusForbidden
	if _, err = c.CreateLibraryRequest(context.Background(), []string{"npm/a=1"}); !IsStatus(err, 403) {
		t.Fatalf("403 must be reported, got %v", err)
	}
	if _, err = c.CreateLibraryRequest(context.Background(), nil); err == nil {
		t.Fatal("empty values must be rejected before any call")
	}
}

func TestListRequestsAndStatus(t *testing.T) {
	c := fakeEcho(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/requests":
			_, _ = w.Write([]byte(`[{"requestId":7,"id":70,"artifactType":"library","requestedValue":"npm/axios=1.6.7","isLive":false,"repository":["npm/axios"],"requestedVersion":["1.6.7"],"uploadedAt":null}]`))
		case "/api/v2/requests/status/7":
			_, _ = w.Write([]byte(`{"requestId":7,"artifactType":"library","status":"failed","items":[{"id":70,"requestedValue":"npm/axios=1.6.7","status":"failed","failureReason":"not in the public registry"}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	items, err := c.ListRequests(context.Background())
	if err != nil || len(items) != 1 || items[0].RequestedValue != "npm/axios=1.6.7" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	st, err := c.Status(context.Background(), 7)
	if err != nil || st.Status != "failed" || st.Items[0].FailureReason == "" {
		t.Fatalf("st=%+v err=%v", st, err)
	}
	if _, err = c.Status(context.Background(), 8); !IsStatus(err, 404) {
		t.Fatalf("unknown request must be a 404, got %v", err)
	}
}

func TestPackageVersion(t *testing.T) {
	c := fakeEcho(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/packages/maven/com.a:b/versions" && r.URL.EscapedPath() != "/api/v2/packages/maven/com.a:b/versions" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("search") {
		case "2.18.4":
			_, _ = w.Write([]byte(`{"data":[{"version":"2.18.4","isEchoBuilt":false,"isPatched":false,"isMalicious":false,"isUnderReview":false,"isFrontier":false},{"version":"2.18.4+echo.1","isEchoBuilt":true,"isPatched":true,"isMalicious":false,"isUnderReview":false,"isFrontier":false},{"version":"2.18.41","isEchoBuilt":false,"isPatched":false,"isMalicious":true,"isUnderReview":false,"isFrontier":false}],"pagination":{"totalItems":3},"latestPullableVersion":"2.19.0"}`))
		case "3.0.0":
			_, _ = w.Write([]byte(`{"data":[{"version":"3.0.0","isUnderReview":true}],"pagination":{"totalItems":1}}`))
		default:
			_, _ = w.Write([]byte(`{"data":[],"pagination":{"totalItems":0},"latestPullableVersion":"2.19.0"}`))
		}
	})
	ctx := context.Background()
	v, err := c.PackageVersion(ctx, "maven", "com.a:b", "2.18.4")
	if err != nil || !v.Found || v.Version != "2.18.4+echo.1" || !v.IsPatched || v.IsMalicious || v.LatestPullable != "2.19.0" {
		t.Fatalf("the Echo build must win, and 2.18.41 must not match 2.18.4: %+v %v", v, err)
	}
	if v, err = c.PackageVersion(ctx, "maven", "com.a:b", "3.0.0"); err != nil || !v.Found || !v.IsUnderReview {
		t.Fatalf("under review: %+v %v", v, err)
	}
	if v, err = c.PackageVersion(ctx, "maven", "com.a:b", "9.9.9"); err != nil || v.Found || v.LatestPullable != "2.19.0" {
		t.Fatalf("a known package without that version: %+v %v", v, err)
	}
	if _, err = c.PackageVersion(ctx, "maven", "no:such", "1"); !errors.Is(err, ErrNotInCatalog) {
		t.Fatalf("an unknown package must be ErrNotInCatalog, got %v", err)
	}
}

func TestWhoamiAndFilingAs(t *testing.T) {
	status := http.StatusOK
	c := fakeEcho(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/auth/me" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"name":"Pat Example","email":"pat@example.com","userId":"u1"}`))
	})
	ctx := context.Background()
	if got := FilingAs(ctx, c); got != "Pat Example <pat@example.com>" {
		t.Fatalf("personal key: %q", got)
	}
	status = http.StatusForbidden
	if _, err := c.Whoami(ctx); !errors.Is(err, ErrNoUser) {
		t.Fatalf("an organization key has no user: %v", err)
	}
	if got := FilingAs(ctx, c); !strings.Contains(got, "organization") {
		t.Fatalf("org key wording: %q", got)
	}
	status = http.StatusInternalServerError
	if got := FilingAs(ctx, c); got != "" {
		t.Fatalf("a failed lookup must not invent a name: %q", got)
	}
}
