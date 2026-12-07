package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brandonatecho/echo-requests/resolve"
)

// capture runs fn and returns what it wrote to standard output.
func capture(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	ferr := fn()
	_ = w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b), ferr
}

func fakeEcho(t *testing.T) (posted *[]string) {
	t.Helper()
	posted = new([]string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/auth/token":
			_, _ = w.Write([]byte(`{"token":"jwt"}`))
		case r.URL.Path == "/api/v2/packages/npm/lodash/versions":
			_, _ = w.Write([]byte(`{"data":[{"version":"4.17.21","isEchoBuilt":true,"isPatched":true}],"pagination":{"totalItems":1}}`))
		case strings.HasPrefix(r.URL.Path, "/api/v2/packages/"):
			http.NotFound(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/requests":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/requests":
			b, _ := io.ReadAll(r.Body)
			*posted = append(*posted, string(b))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":11}`))
		case r.URL.Path == "/api/v2/auth/me":
			_, _ = w.Write([]byte(`{"name":"Pat Example","email":"pat@example.com"}`))
		case r.URL.Path == "/api/v2/requests/status/11":
			_, _ = w.Write([]byte(`{"requestId":11,"artifactType":"library","status":"pending","items":[{"id":1,"requestedValue":"npm/left-pad=1.3.0","status":"pending"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	// a fake public registry: left-pad 1.3.0 is published, anything else is not
	reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/left-pad/1.3.0" || r.URL.Path == "/lodash/4.17.21" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(reg.Close)
	old := resolve.Defaults["npm"]
	resolve.Defaults["npm"] = reg.URL
	t.Cleanup(func() { resolve.Defaults["npm"] = old })
	t.Setenv("ECHO_KEY_NAME", "n")
	t.Setenv("ECHO_KEY", "k")
	t.Setenv("ECHO_API", srv.URL)
	return posted
}

func TestPlanFilesNothingSubmitFiles(t *testing.T) {
	posted := fakeEcho(t)
	vals := filepath.Join(t.TempDir(), "values.txt")
	if err := os.WriteFile(vals, []byte("# deps\nnpm/lodash=4.17.21\nnpm/left-pad=1.3.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	out, err := capture(t, func() error { return cmdRun(ctx, []string{"--values", vals}, false) })
	if err != nil || len(*posted) != 0 || !strings.Contains(out, "Would request from Echo (1): npm/left-pad=1.3.0") || !strings.Contains(out, "Echo has it, with a patched build") || !strings.Contains(out, "Nothing was filed") {
		t.Fatalf("plan must file nothing: err=%v posted=%v\n%s", err, *posted, out)
	}

	out, err = capture(t, func() error { return cmdRun(ctx, []string{"--values", vals}, true) })
	if err != nil || len(*posted) != 1 || !strings.Contains((*posted)[0], `"npm/left-pad=1.3.0"`) || strings.Contains((*posted)[0], "lodash") || !strings.Contains(out, "request id(s): 11") {
		t.Fatalf("submit must file only the uncovered value: err=%v posted=%v\n%s", err, *posted, out)
	}

	if !strings.Contains(out, "Requests are filed for: Pat Example <pat@example.com>") {
		t.Fatalf("submit says who the request is filed for:\n%s", out)
	}

	// a private package is reported, and never requested
	priv := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(priv, []byte("npm/@acme/internal-ui=2.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(*posted)
	out, err = capture(t, func() error { return cmdRun(ctx, []string{"--values", priv}, true) })
	if err != nil || len(*posted) != before || !strings.Contains(out, "not on the public registry") || strings.Contains(out, "Requested from Echo") {
		t.Fatalf("a private package must not be requested: err=%v\n%s", err, out)
	}

	// a manifest file works the same way as a list, and --fail-on-missing turns "missing" into a failing exit
	pkg := filepath.Join(t.TempDir(), "package.json")
	if err := os.WriteFile(pkg, []byte(`{"dependencies":{"lodash":"4.17.21","left-pad":"1.3.0"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = capture(t, func() error { return cmdRun(ctx, []string{"--fail-on-missing", pkg}, false) })
	if err == nil || !strings.Contains(err.Error(), "missing from Echo") || !strings.Contains(out, "Echo does not have it (1)") {
		t.Fatalf("fail-on-missing: err=%v\n%s", err, out)
	}

	out, err = capture(t, func() error { return cmdStatus(ctx, []string{"11"}) })
	if err != nil || !strings.Contains(out, "received, waiting for Echo's review") {
		t.Fatalf("status: err=%v\n%s", err, out)
	}
}

func TestRequiresCredentialsAndInput(t *testing.T) {
	t.Setenv("ECHO_KEY_NAME", "")
	t.Setenv("ECHO_KEY", "")
	if err := cmdRun(context.Background(), []string{"--values", "-"}, false); err == nil {
		// --values - reads stdin; with no key the run must still refuse before any request
		t.Fatal("missing credentials must be an error")
	}
	if err := cmdRun(context.Background(), nil, false); err == nil || !strings.Contains(err.Error(), "needs") {
		t.Fatalf("no input must be an error, got %v", err)
	}
}
