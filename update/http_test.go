package update

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func serveAPI(t *testing.T, u *Updater, restart func()) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, u, restart)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func call(t *testing.T, method, url string, body string, hdr map[string]string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func TestStatusEndpointAndSkip(t *testing.T) {
	skipOnWindows(t)
	g := newGitHub(t, "v0.2.0", script("0.2.0"))
	u, _ := newUpdater(t, g, "0.1.0")
	srv := serveAPI(t, u, nil)

	var st Status
	code, b := call(t, http.MethodGet, srv.URL+"/api/update?refresh=1", "", nil)
	if code != 200 || json.Unmarshal(b, &st) != nil || !st.Available || !st.Prompt || st.Latest != "0.2.0" || st.Current != "0.1.0" || !st.CanInstall {
		t.Fatalf("status: %d %s", code, b)
	}
	if code, _ = call(t, http.MethodPost, srv.URL+"/api/update/skip", `{"version":"9.9.9"}`, nil); code != http.StatusConflict {
		t.Errorf("skipping a version that is not the latest: %d", code)
	}
	if code, _ = call(t, http.MethodPost, srv.URL+"/api/update/skip", `{"nope":1}`, nil); code != http.StatusBadRequest {
		t.Errorf("a malformed skip: %d", code)
	}
	code, b = call(t, http.MethodPost, srv.URL+"/api/update/skip", `{"version":"0.2.0"}`, nil)
	st = Status{}
	if code != 200 || json.Unmarshal(b, &st) != nil || !st.Skipped || st.Prompt || !st.Available {
		t.Fatalf("skip: %d %s", code, b)
	}
}

func TestInstallAndRestartOnlyFromThisMachine(t *testing.T) {
	skipOnWindows(t)
	g := newGitHub(t, "v0.2.0", script("0.2.0"))
	u, exe := newUpdater(t, g, "0.1.0")
	restarted := make(chan struct{}, 1)
	srv := serveAPI(t, u, func() { restarted <- struct{}{} })
	if code, _ := call(t, http.MethodGet, srv.URL+"/api/update?refresh=1", "", nil); code != 200 {
		t.Fatal(code)
	}

	// through a proxy (or from another host) nothing can be installed, and the status says so
	proxied := map[string]string{"X-Forwarded-For": "203.0.113.9"}
	var st Status
	_, b := call(t, http.MethodGet, srv.URL+"/api/update", "", proxied)
	if json.Unmarshal(b, &st) != nil || st.CanInstall || !strings.Contains(st.CannotInstallReason, "machine the program runs on") || !st.Available {
		t.Fatalf("a proxied status offers no install: %s", b)
	}
	for _, path := range []string{"/api/update/install", "/api/update/restart"} {
		if code, _ := call(t, http.MethodPost, srv.URL+path, "", proxied); code != http.StatusForbidden {
			t.Errorf("%s through a proxy: %d", path, code)
		}
	}
	if b, _ := os.ReadFile(exe); !bytes.Equal(b, script("0.1.0")) {
		t.Fatal("a refused install changes nothing")
	}

	// nothing installed yet: nothing to restart into
	if code, _ := call(t, http.MethodPost, srv.URL+"/api/update/restart", "", nil); code != http.StatusConflict {
		t.Errorf("restart before install: %d", code)
	}
	// a direct request from this machine installs, then restarts
	code, b := call(t, http.MethodPost, srv.URL+"/api/update/install", "", nil)
	var res InstallResult
	if code != 200 || json.Unmarshal(b, &res) != nil || res.Version != "0.2.0" || !res.RestartRequired {
		t.Fatalf("install: %d %s", code, b)
	}
	if b, _ := os.ReadFile(exe); !bytes.Equal(b, script("0.2.0")) {
		t.Fatal("installed")
	}
	if code, _ = call(t, http.MethodPost, srv.URL+"/api/update/install", "", nil); code != http.StatusConflict {
		t.Errorf("a second install: %d", code)
	}
	if code, _ = call(t, http.MethodPost, srv.URL+"/api/update/restart", "", nil); code != http.StatusAccepted {
		t.Fatalf("restart: %d", code)
	}
	select {
	case <-restarted:
	case <-time.After(3 * time.Second):
		t.Fatal("restart was never called")
	}
	_, b = call(t, http.MethodGet, srv.URL+"/api/update", "", nil)
	st = Status{}
	if json.Unmarshal(b, &st) != nil || st.Installed != "0.2.0" || st.Prompt {
		t.Fatalf("status after install: %s", b)
	}
}

func TestRestartWithoutAHandlerSaysSo(t *testing.T) {
	skipOnWindows(t)
	g := newGitHub(t, "v0.2.0", script("0.2.0"))
	u, _ := newUpdater(t, g, "0.1.0")
	srv := serveAPI(t, u, nil)
	call(t, http.MethodGet, srv.URL+"/api/update?refresh=1", "", nil)
	call(t, http.MethodPost, srv.URL+"/api/update/install", "", nil)
	if code, b := call(t, http.MethodPost, srv.URL+"/api/update/restart", "", nil); code != http.StatusConflict || !strings.Contains(string(b), "start it again by hand") {
		t.Errorf("%d %s", code, b)
	}
}

func TestFromThisMachine(t *testing.T) {
	for _, c := range []struct {
		remote string
		hdr    map[string]string
		want   bool
	}{
		{"127.0.0.1:5000", nil, true}, {"[::1]:5000", nil, true}, {"10.0.0.7:5000", nil, false}, {"203.0.113.9:1", nil, false},
		{"127.0.0.1:5000", map[string]string{"X-Forwarded-For": "1.2.3.4"}, false},
		{"127.0.0.1:5000", map[string]string{"Forwarded": "for=1.2.3.4"}, false},
		{"127.0.0.1:5000", map[string]string{"X-Real-Ip": "1.2.3.4"}, false},
		{"garbage", nil, false},
	} {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", http.NoBody)
		r.RemoteAddr = c.remote
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if got := fromThisMachine(r); got != c.want {
			t.Errorf("%s %v: %v", c.remote, c.hdr, got)
		}
	}
}
