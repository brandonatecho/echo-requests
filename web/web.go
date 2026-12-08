// Package web serves a small page where a customer uploads a manifest (requirements.txt,
// package.json, ...), sees which dependencies Echo has, and requests the ones it does not.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	echorequests "github.com/brandonatecho/echo-requests"
	"github.com/brandonatecho/echo-requests/check"
	"github.com/brandonatecho/echo-requests/echoreq"
	"github.com/brandonatecho/echo-requests/internal/guides"
	"github.com/brandonatecho/echo-requests/manifest"
	"github.com/brandonatecho/echo-requests/update"
)

// dist is the built UI (ui/, built with `make ui`). Only dist/.gitkeep is tracked, so the embed
// always has a directory; without a build the server answers 503 for the page and still serves the API.
//
//go:embed all:dist
var distFS embed.FS

const (
	maxUpload = 8 << 20 // per request, all files together
	maxFiles  = 40
	maxValues = 2000
)

// Echo is what the server needs from Echo. *echoreq.Client implements it.
type Echo interface {
	check.Echo
	check.Service
	Whoami(ctx context.Context) (*echoreq.Me, error)
}

// Server is the upload page and its API. Requests are filed with the Echo access key the
// server was started with.
type Server struct {
	Echo   Echo
	Latest check.Latest
	// Upstream confirms a version is on the public registry before it can be requested; nil skips it.
	Upstream check.Exists
	// AllowedHosts, when set, restricts the server to requests whose Host header names one of
	// these (host or host:port). It stops a web page the user visits from reaching a server on
	// localhost through DNS rebinding.
	AllowedHosts []string
	// UI is the built web UI; the embedded build when nil.
	UI fs.FS
	// Docs is the filesystem the Docs tab reads (README.md and docs/*.md); the binary's embedded guides when nil.
	Docs fs.FS
	// Update, when set, adds the update API (see the update package): the page prompts for a newer
	// release and can install it. Restart is what "restart now" does after an install.
	Update  *update.Updater
	Restart func()

	mux *http.ServeMux
}

// New returns the handler.
func New(s *Server) http.Handler {
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("GET /api/healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	s.mux.HandleFunc("POST /api/check", s.check)
	s.mux.HandleFunc("POST /api/request", s.request)
	s.mux.HandleFunc("GET /api/docs", s.docsList)
	s.mux.HandleFunc("GET /api/docs/{slug}", s.docsGet)
	if s.Update != nil {
		update.Register(s.mux, s.Update, s.Restart)
	}
	if s.Docs == nil {
		s.Docs = echorequests.Docs
	}
	if s.UI == nil {
		if sub, err := fs.Sub(distFS, "dist"); err == nil {
			s.UI = sub
		}
	}
	s.mux.HandleFunc("GET /", s.static)
	return s.guard(s.mux)
}

// csp is what the page needs and nothing more: its own scripts, styles and fonts, and calls to
// its own API. The inline script applies the saved theme before first paint.
const csp = "default-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// static serves the built UI: files as they are, and index.html for any other path (the app has
// one page) with the __ORIGIN__ placeholder of the link-preview tags filled in.
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p != "" && p != "index.html" {
		if st, err := fs.Stat(s.UI, p); err == nil && !st.IsDir() {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if strings.HasSuffix(p, ".webmanifest") {
				w.Header().Set("Content-Type", "application/manifest+json") // the platform has no mapping for it
			}
			http.FileServerFS(s.UI).ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "api/") || strings.Contains(path.Base(p), ".") {
			http.NotFound(w, r)
			return
		}
	}
	b, err := fs.ReadFile(s.UI, "index.html")
	if err != nil {
		http.Error(w, "the web UI is not built into this binary (run `make ui`); the API still works", http.StatusServiceUnavailable)
		return
	}
	b = bytes.ReplaceAll(b, []byte("__ORIGIN__"), []byte(origin(r)))
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(b) //nolint:gosec // our own index.html; the only substitution is a validated host
}

// hostRe accepts a host name, IPv4 address or bracketed IPv6 address with an optional port.
var hostRe = regexp.MustCompile(`^(?:[A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(?::[0-9]{1,5})?$`)

// origin is the scheme and host the page was reached on, for absolute link-preview URLs. Behind a
// TLS-terminating proxy it honors X-Forwarded-Proto. A Host header that is not a plain host[:port]
// is replaced, so it can never inject markup into the page.
func origin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if !hostRe.MatchString(host) {
		host = "localhost"
	}
	return scheme + "://" + host
}

// LoopbackHosts are the Host values for a server bound to addr on this machine.
func LoopbackHosts(addr string) []string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	var hs []string
	for _, h := range []string{"localhost", "127.0.0.1", "[::1]"} {
		hs = append(hs, h, h+":"+port)
	}
	return hs
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(s.AllowedHosts) > 0 {
			ok := false
			for _, h := range s.AllowedHosts {
				if strings.EqualFold(h, r.Host) {
					ok = true
				}
			}
			if !ok {
				writeErr(w, http.StatusForbidden, "unexpected Host header")
				return
			}
		}
		if r.Method == http.MethodPost {
			// a cross-site page cannot make the browser send a same-origin Origin
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || !strings.EqualFold(u.Host, r.Host) {
					writeErr(w, http.StatusForbidden, "cross-site request refused")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// CheckResponse is the answer to an upload.
type CheckResponse struct {
	*check.Report
	Filing *check.Filing `json:"filing"` // what a request would file; nothing has been filed
	// FilingAs says who a request would be filed for, when there is something to file.
	FilingAs string `json:"filingAs,omitempty"`
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil { //nolint:gosec // the body is capped by http.MaxBytesReader above
		writeErr(w, http.StatusBadRequest, "could not read the upload (files must be under 8 MiB in total): "+err.Error())
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	fhs := r.MultipartForm.File["files"]
	list := strings.TrimSpace(r.FormValue("list"))
	if len(fhs) == 0 && list == "" {
		writeErr(w, http.StatusBadRequest, "upload at least one file, or paste a list")
		return
	}
	if len(fhs) > maxFiles {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("at most %d files", maxFiles))
		return
	}
	var results []*manifest.Result
	for _, fh := range fhs {
		f, err := fh.Open()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		b, err := io.ReadAll(io.LimitReader(f, maxUpload))
		_ = f.Close()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		// a path from the browser is only a label; the name picks the format
		res, err := manifest.Read(fh.Filename, b)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		results = append(results, res)
	}
	if list != "" {
		res, err := manifest.ParseList("pasted list", []byte(list))
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		results = append(results, res)
	}
	total := 0
	for _, res := range results {
		total += len(res.Deps)
	}
	if total == 0 {
		writeErr(w, http.StatusUnprocessableEntity, "no dependencies were found in what you uploaded")
		return
	}
	if total > maxValues {
		writeErr(w, http.StatusUnprocessableEntity, fmt.Sprintf("%d dependencies is more than the %d this page checks at once", total, maxValues))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	rep := (&check.Checker{Echo: s.Echo, Latest: s.Latest, Upstream: s.Upstream}).Check(ctx, results)
	filing, err := check.Request(ctx, s.Echo, rep, false)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "could not read your existing requests: "+err.Error())
		return
	}
	resp := CheckResponse{Report: rep, Filing: filing}
	if len(filing.ToFile) > 0 {
		resp.FilingAs = echoreq.FilingAs(ctx, s.Echo)
	}
	writeJSON(w, http.StatusOK, resp)
}

type requestBody struct {
	Values []string `json:"values"`
}

// request files the given source/name=version values. Echo checks the format again.
func (s *Server) request(w http.ResponseWriter, r *http.Request) {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeErr(w, http.StatusUnsupportedMediaType, "send application/json")
		return
	}
	var in requestBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if len(in.Values) == 0 || len(in.Values) > maxValues {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("send between 1 and %d values", maxValues))
		return
	}
	rep := &check.Report{Counts: map[check.Status]int{}}
	for _, v := range in.Values {
		src, name, ver, ok := echoreq.ParseRequestValue(v)
		if !ok || !isLibrarySource(src) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("%q is not source/name=version with an exact version", v))
			return
		}
		rep.Entries = append(rep.Entries, check.Entry{Dep: manifest.Dep{Source: src, Name: name}, Checked: ver, Status: check.Missing, Request: echoreq.RequestValue(src, name, ver)})
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	filing, err := check.Request(ctx, s.Echo, rep, true)
	if err != nil {
		var ae *echoreq.APIError
		code := http.StatusBadGateway
		if errors.As(err, &ae) && ae.Status == http.StatusForbidden {
			code = http.StatusForbidden
		}
		if filing != nil && len(filing.Filed) > 0 {
			writeJSON(w, code, map[string]any{"error": err.Error(), "filing": filing})
			return
		}
		writeErr(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"filing": filing})
}

func (s *Server) docsList(w http.ResponseWriter, _ *http.Request) {
	gs, err := guides.List(s.Docs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, gs)
}

func (s *Server) docsGet(w http.ResponseWriter, r *http.Request) {
	b, err := guides.Read(s.Docs, r.PathValue("slug")) // slugs are matched against the list, never used as paths
	switch {
	case errors.Is(err, guides.ErrNotFound):
		writeErr(w, http.StatusNotFound, "guide not found")
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err.Error())
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b) //nolint:gosec // embedded guides, served as text/markdown with nosniff
	}
}

func isLibrarySource(s string) bool {
	for _, k := range echoreq.LibrarySources {
		if s == k {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
