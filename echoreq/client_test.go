package echoreq

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPackageLookup(t *testing.T) {
	tokens := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/auth/token":
			if u, p, ok := r.BasicAuth(); !ok || u != "n" || p != "k" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			tokens++
			_, _ = w.Write([]byte(`{"token":"jwt` + strings.Repeat("x", tokens) + `"}`))
		case r.URL.EscapedPath() == "/api/v2/packages/maven/com.a:b":
			if r.Header.Get("Authorization") == "Bearer jwtx" { // first token is "expired"
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"name":"com.a:b","source":"maven","isVetted":true,"isEchoBuilt":true,"latestPatchedVersion":"1.2+echo.1"}`))
		case r.URL.EscapedPath() == "/api/v2/packages/npm/@scope%2Fpkg":
			_, _ = w.Write([]byte(`{"isVetted":true,"isEchoBuilt":false,"latestPatchedVersion":["9.9"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New("n", "k")
	c.Base = srv.URL
	ctx := context.Background()
	p, err := c.Package(ctx, "maven", "com.a:b")
	if err != nil || !p.Covered() || p.LatestPatchedVersion != "1.2+echo.1" {
		t.Fatalf("p=%+v err=%v", p, err)
	}
	if tokens != 2 {
		t.Fatalf("an expired JWT should trigger exactly one re-exchange, got %d exchanges", tokens)
	}
	if p, err = c.Package(ctx, "npm", "@scope/pkg"); err != nil || p.LatestPatchedVersion != "9.9" {
		t.Fatalf("array-form latestPatchedVersion: %+v %v", p, err)
	}
	if _, err = c.Package(ctx, "maven", "nope:nope"); !errors.Is(err, ErrNotInCatalog) {
		t.Fatalf("404 must be ErrNotInCatalog, got %v", err)
	}
	if _, err = c.Package(ctx, "deb", "curl"); err == nil {
		t.Fatal("unsupported source must be rejected")
	}
}

func TestBadKeyIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	c := New("n", "wrong")
	c.Base = srv.URL
	_, err := c.ListRequests(context.Background())
	if err == nil || !IsStatus(err, http.StatusUnauthorized) {
		t.Fatalf("a rejected key must surface as a 401, got %v", err)
	}
}
