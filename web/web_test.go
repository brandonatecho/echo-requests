package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/brandonatecho/echo-requests/echoreq"
	"github.com/brandonatecho/echo-requests/update"
)

type fakeEcho struct {
	filed  [][]string
	noUser bool
}

func (f *fakeEcho) PackageVersion(_ context.Context, source, name, version string) (*echoreq.VersionInfo, error) {
	if source == "npm" && name == "lodash" {
		return &echoreq.VersionInfo{Found: true, Version: version}, nil
	}
	return nil, echoreq.ErrNotInCatalog
}
func (f *fakeEcho) ListRequests(context.Context) ([]echoreq.RequestItem, error) { return nil, nil }
func (f *fakeEcho) Status(context.Context, int) (*echoreq.RequestStatus, error) {
	return nil, errors.New("no such request")
}
func (f *fakeEcho) Whoami(context.Context) (*echoreq.Me, error) {
	if f.noUser {
		return nil, echoreq.ErrNoUser
	}
	return &echoreq.Me{Name: "Pat Example", Email: "pat@example.com"}, nil
}
func (f *fakeEcho) CreateLibraryRequest(_ context.Context, v []string) (int, error) {
	f.filed = append(f.filed, v)
	return 31, nil
}

var testUI = fstest.MapFS{
	"index.html":       {Data: []byte(`<meta property="og:image" content="__ORIGIN__/og-image.png"><div id="root"></div>`)},
	"assets/app.js":    {Data: []byte(`console.log(1)`)},
	"og-image.png":     {Data: []byte("png")},
	"site.webmanifest": {Data: []byte(`{}`)},
}

func newServer(t *testing.T) (*httptest.Server, *fakeEcho) {
	t.Helper()
	echo := &fakeEcho{}
	h := New(&Server{Echo: echo, UI: testUI, Latest: func(context.Context, string, string) (string, error) { return "9.9.9", nil }})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, echo
}

// reply is a response read and closed.
type reply struct {
	Code   int
	Header http.Header
	Body   []byte
}

func send(t *testing.T, method, url, contentType string, body io.Reader, hdr map[string]string) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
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
	return reply{resp.StatusCode, resp.Header, b}
}

func upload(t *testing.T, srv *httptest.Server, files map[string]string, list string) reply {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, content := range files {
		fw, _ := mw.CreateFormFile("files", name)
		_, _ = fw.Write([]byte(content))
	}
	if list != "" {
		_ = mw.WriteField("list", list)
	}
	_ = mw.Close()
	return send(t, http.MethodPost, srv.URL+"/api/check", mw.FormDataContentType(), &buf, nil)
}

func postJSON(t *testing.T, srv *httptest.Server, path, body string) reply {
	t.Helper()
	return send(t, http.MethodPost, srv.URL+path, "application/json", strings.NewReader(body), nil)
}

func TestUploadChecksAndOnlyPlansThenRequestFiles(t *testing.T) {
	srv, echo := newServer(t)
	resp := upload(t, srv, map[string]string{"app/package.json": `{"dependencies":{"lodash":"4.17.21","left-pad":"1.3.0","react":"^18"}}`}, "")
	var out CheckResponse
	if resp.Code != 200 || json.Unmarshal(resp.Body, &out) != nil {
		t.Fatalf("status %d: %s", resp.Code, resp.Body)
	}
	if len(echo.filed) != 0 {
		t.Fatal("a check must never file a request")
	}
	// lodash pinned and present; left-pad pinned and missing; react unpinned, so its latest (9.9.9 here) is checked and missing
	if out.Counts["available"] != 1 || out.Counts["missing"] != 2 {
		t.Fatalf("counts %+v", out.Counts)
	}
	if !slices.Equal(out.Filing.ToFile, []string{"npm/left-pad=1.3.0", "npm/react=9.9.9"}) || out.Filing.Submitted {
		t.Fatalf("filing %+v", out.Filing)
	}

	if out.FilingAs != "Pat Example <pat@example.com>" {
		t.Fatalf("the page must say who requests are filed for: %q", out.FilingAs)
	}

	body, _ := json.Marshal(map[string]any{"values": out.Filing.ToFile})
	r := postJSON(t, srv, "/api/request", string(body))
	var done struct{ Filing struct{ RequestIDs []int } }
	if r.Code != 200 || json.Unmarshal(r.Body, &done) != nil || len(echo.filed) != 1 || done.Filing.RequestIDs[0] != 31 {
		t.Fatalf("request: status %d filed %v", r.Code, echo.filed)
	}
}

func TestUploadRefusals(t *testing.T) {
	srv, _ := newServer(t)
	for name, c := range map[string]struct {
		files map[string]string
		list  string
		code  int
	}{
		"nothing":     {nil, "", 400},
		"unsupported": {map[string]string{"notes.md": "x"}, "", 422},
		"empty":       {map[string]string{"requirements.txt": "# nothing\n"}, "", 422},
		"bad list":    {nil, "axios", 422},
		"broken json": {map[string]string{"package.json": "{"}, "", 422},
	} {
		if resp := upload(t, srv, c.files, c.list); resp.Code != c.code {
			t.Errorf("%s: status %d, want %d", name, resp.Code, c.code)
		}
	}
	// a request for something that is not source/name=version, or not JSON, is refused
	for _, body := range []string{`{"values":["axios"]}`, `{"values":["deb/curl=7.0"]}`, `{"values":[]}`, `{"values":["npm/a=1"],"extra":1}`} {
		if r := postJSON(t, srv, "/api/request", body); r.Code != 400 {
			t.Errorf("%s: status %d", body, r.Code)
		}
	}
	if r := send(t, http.MethodPost, srv.URL+"/api/request", "text/plain", strings.NewReader(`{"values":["npm/a=1"]}`), nil); r.Code != http.StatusUnsupportedMediaType {
		t.Errorf("plain text must be refused, got %d", r.Code)
	}
}

func TestGuardRefusesCrossSiteAndForeignHost(t *testing.T) {
	echo := &fakeEcho{}
	srv := httptest.NewServer(New(&Server{Echo: echo, AllowedHosts: []string{"localhost:8090"}}))
	defer srv.Close()
	if r := send(t, http.MethodGet, srv.URL+"/", "", nil, nil); r.Code != http.StatusForbidden {
		t.Errorf("a foreign Host header must be refused, got %d", r.Code)
	}

	srv2 := httptest.NewServer(New(&Server{Echo: echo, UI: testUI}))
	defer srv2.Close()
	r := send(t, http.MethodPost, srv2.URL+"/api/request", "application/json", strings.NewReader(`{"values":["npm/a=1"]}`), map[string]string{"Origin": "https://evil.example"})
	if r.Code != http.StatusForbidden || len(echo.filed) != 0 {
		t.Errorf("a cross-site POST must be refused, got %d", r.Code)
	}

	r = send(t, http.MethodGet, srv2.URL+"/", "", nil, nil)
	if r.Code != 200 || !strings.Contains(r.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("index: %d %q", r.Code, r.Header.Get("Content-Security-Policy"))
	}
}

func TestServesTheBuiltUI(t *testing.T) {
	srv, _ := newServer(t)
	r := send(t, http.MethodGet, srv.URL+"/", "", nil, nil)
	if r.Code != 200 || !strings.Contains(string(r.Body), srv.URL+"/og-image.png") || strings.Contains(string(r.Body), "__ORIGIN__") {
		t.Fatalf("the link-preview URLs must be absolute: %d %s", r.Code, r.Body)
	}
	for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy"} {
		if r.Header.Get(h) == "" {
			t.Errorf("index is missing %s", h)
		}
	}
	// a Host that is not a plain host[:port] can never reach the markup
	r = send(t, http.MethodGet, srv.URL+"/", "", nil, map[string]string{"X-Forwarded-Proto": "https"})
	if !strings.Contains(string(r.Body), "https://127.0.0.1:") {
		t.Errorf("X-Forwarded-Proto should give an https origin: %s", r.Body)
	}
	if got := origin(&http.Request{Host: `evil"><script>`}); got != "http://localhost" {
		t.Errorf("hostile Host header: %q", got)
	}
	if r = send(t, http.MethodGet, srv.URL+"/assets/app.js", "", nil, nil); r.Code != 200 || string(r.Body) != "console.log(1)" {
		t.Errorf("assets are served as they are: %d %s", r.Code, r.Body)
	}
	if r = send(t, http.MethodGet, srv.URL+"/site.webmanifest", "", nil, nil); r.Header.Get("Content-Type") != "application/manifest+json" {
		t.Errorf("the web manifest needs its own content type, got %q", r.Header.Get("Content-Type"))
	}
	if r = send(t, http.MethodGet, srv.URL+"/some/client/route", "", nil, nil); r.Code != 200 || !strings.Contains(string(r.Body), `id="root"`) {
		t.Errorf("unknown routes fall back to the app: %d", r.Code)
	}
	for _, p := range []string{"/assets/missing.js", "/api/nope"} {
		if r = send(t, http.MethodGet, srv.URL+p, "", nil, nil); r.Code != 404 {
			t.Errorf("%s must be a 404, not the app: %d", p, r.Code)
		}
	}
}

func TestNoBuiltUIStillServesTheAPI(t *testing.T) {
	srv := httptest.NewServer(New(&Server{Echo: &fakeEcho{}, UI: fstest.MapFS{}}))
	defer srv.Close()
	if r := send(t, http.MethodGet, srv.URL+"/", "", nil, nil); r.Code != http.StatusServiceUnavailable || !strings.Contains(string(r.Body), "make ui") {
		t.Errorf("an unbuilt UI must say how to build it: %d %s", r.Code, r.Body)
	}
	if r := send(t, http.MethodGet, srv.URL+"/api/healthz", "", nil, nil); r.Code != 200 {
		t.Errorf("healthz: %d", r.Code)
	}
}

func TestDocsEndpoints(t *testing.T) {
	srv := httptest.NewServer(New(&Server{Echo: &fakeEcho{}, UI: testUI, Docs: fstest.MapFS{
		"README.md":       {Data: []byte("# Echo Requests\n")},
		"docs/01-use.md":  {Data: []byte("# Use it\n")},
		"docs/secret.txt": {Data: []byte("not a guide")},
	}}))
	defer srv.Close()
	r := send(t, http.MethodGet, srv.URL+"/api/docs", "", nil, nil)
	if r.Code != 200 || !strings.Contains(string(r.Body), `"slug":"overview"`) || !strings.Contains(string(r.Body), `"slug":"use"`) {
		t.Fatalf("list: %d %s", r.Code, r.Body)
	}
	r = send(t, http.MethodGet, srv.URL+"/api/docs/use", "", nil, nil)
	if r.Code != 200 || string(r.Body) != "# Use it\n" || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/markdown") || r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("guide: %d %q %v", r.Code, r.Body, r.Header)
	}
	for _, slug := range []string{"missing", "..%2FREADME.md", "secret.txt"} {
		if r = send(t, http.MethodGet, srv.URL+"/api/docs/"+slug, "", nil, nil); r.Code != 404 {
			t.Errorf("%s must be a 404, got %d", slug, r.Code)
		}
	}
}

func TestFilingAsForAnOrganizationKey(t *testing.T) {
	echo := &fakeEcho{noUser: true}
	srv := httptest.NewServer(New(&Server{Echo: echo, UI: testUI}))
	defer srv.Close()
	r := upload(t, srv, map[string]string{"package.json": `{"dependencies":{"left-pad":"1.3.0"}}`}, "")
	var out CheckResponse
	if r.Code != 200 || json.Unmarshal(r.Body, &out) != nil || !strings.Contains(out.FilingAs, "organization") {
		t.Fatalf("an organization key has no user, and the page says so: %d %q", r.Code, out.FilingAs)
	}
	// nothing to file: no one is named
	r = upload(t, srv, map[string]string{"package.json": `{"dependencies":{"lodash":"4.17.21"}}`}, "")
	out = CheckResponse{}
	if json.Unmarshal(r.Body, &out) != nil || out.FilingAs != "" {
		t.Errorf("filingAs only appears when there is something to file: %q", out.FilingAs)
	}
}

func TestUpdateAPIExistsOnlyWhenConfigured(t *testing.T) {
	without := httptest.NewServer(New(&Server{Echo: &fakeEcho{}, UI: testUI}))
	defer without.Close()
	if r := send(t, http.MethodGet, without.URL+"/api/update", "", nil, nil); r.Code != http.StatusNotFound {
		t.Errorf("no updater, no update API: %d", r.Code)
	}
	// a development build is never offered an update, but the API answers and says why
	upd := update.New(update.Config{Repo: "acme/tool", Binary: "tool", Current: "dev"})
	with := httptest.NewServer(New(&Server{Echo: &fakeEcho{}, UI: testUI, Update: upd}))
	defer with.Close()
	r := send(t, http.MethodGet, with.URL+"/api/update", "", nil, nil)
	var st update.Status
	if r.Code != 200 || json.Unmarshal(r.Body, &st) != nil || !st.Disabled || st.Prompt || st.Current != "dev" {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	// the cross-site guard covers the update POSTs like every other POST
	r = send(t, http.MethodPost, with.URL+"/api/update/skip", "application/json", strings.NewReader(`{"version":"1.0.0"}`), map[string]string{"Origin": "https://evil.example"})
	if r.Code != http.StatusForbidden {
		t.Errorf("a cross-site skip must be refused, got %d", r.Code)
	}
}
