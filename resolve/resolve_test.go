package resolve

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestLatestPerEcosystem(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.EscapedPath() {
		case "/npm/lodash/latest":
			_, _ = w.Write([]byte(`{"version":"4.17.21"}`))
		case "/npm/@babel%2Fcore/latest":
			_, _ = w.Write([]byte(`{"version":"7.24.0"}`))
		case "/pypi/pypi/requests/json":
			_, _ = w.Write([]byte(`{"info":{"version":"2.32.3"}}`))
		case "/maven/org/slf4j/slf4j-api/maven-metadata.xml":
			_, _ = w.Write([]byte(`<metadata><versioning><release>2.0.16</release><versions><version>2.0.16</version></versions></versioning></metadata>`))
		case "/maven/com/x/y/maven-metadata.xml": // no <release>: newest stable in the list
			_, _ = w.Write([]byte(`<metadata><versioning><versions><version>1.0</version><version>1.1</version><version>2.0-SNAPSHOT</version><version>2.0-beta</version></versions></versioning></metadata>`))
		case "/nuget/v3-flatcontainer/newtonsoft.json/index.json":
			_, _ = w.Write([]byte(`{"versions":["12.0.3","13.0.3","14.0.0-beta1"]}`))
		case "/go/github.com/!burnt!sushi/toml/@latest":
			_, _ = w.Write([]byte(`{"Version":"v1.4.0"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	r := &Resolver{Bases: map[string]string{"npm": srv.URL + "/npm", "pypi": srv.URL + "/pypi", "maven": srv.URL + "/maven", "nuget": srv.URL + "/nuget", "golang": srv.URL + "/go"}, HTTP: srv.Client()}
	ctx := context.Background()
	for _, c := range []struct{ source, name, want string }{
		{"npm", "lodash", "4.17.21"},
		{"npm", "@babel/core", "7.24.0"},
		{"pypi", "requests", "2.32.3"},
		{"maven", "org.slf4j:slf4j-api", "2.0.16"},
		{"maven", "com.x:y", "1.1"},
		{"nuget", "Newtonsoft.Json", "13.0.3"},
		{"golang", "github.com/BurntSushi/toml", "v1.4.0"},
	} {
		if got, err := r.Latest(ctx, c.source, c.name); err != nil || got != c.want {
			t.Errorf("%s/%s: got %q err=%v want %q", c.source, c.name, got, err, c.want)
		}
	}
	before := hits.Load()
	_, _ = r.Latest(ctx, "npm", "lodash")
	if hits.Load() != before {
		t.Error("answers must be cached")
	}
	if _, err := r.Latest(ctx, "npm", "private-thing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("404 must be ErrNotFound, got %v", err)
	}
	if _, err := r.Latest(ctx, "deb", "curl"); err == nil {
		t.Error("an unknown source must be an error")
	}
	if _, err := r.Latest(ctx, "maven", "no-colon"); err == nil {
		t.Error("a malformed maven name must be an error")
	}
}

func TestExistsPerEcosystem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/npm/lodash/4.17.21", "/npm/@babel%2Fcore/7.24.0", "/pypi/pypi/requests/2.31.0/json",
			"/maven/org/springframework/spring-webmvc/5.2.9.RELEASE/spring-webmvc-5.2.9.RELEASE.pom",
			"/go/google.golang.org/grpc/@v/v1.79.2.info", "/go/github.com/!burnt!sushi/toml/@v/v1.4.0.info":
			_, _ = w.Write([]byte(`{}`))
		case "/nuget/v3-flatcontainer/newtonsoft.json/index.json":
			_, _ = w.Write([]byte(`{"versions":["12.0.3","13.0.3"]}`))
		case "/maven/com/flaky/x/1.0/x-1.0.pom":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	r := &Resolver{Bases: map[string]string{"npm": srv.URL + "/npm", "pypi": srv.URL + "/pypi", "maven": srv.URL + "/maven", "nuget": srv.URL + "/nuget", "golang": srv.URL + "/go"}, HTTP: srv.Client()}
	ctx := context.Background()
	for _, c := range []struct {
		source, name, version string
		want                  bool
	}{
		{"npm", "lodash", "4.17.21", true},
		{"npm", "lodash", "9.9.9", false},
		{"npm", "@babel/core", "7.24.0", true},
		{"pypi", "requests", "2.31.0", true},
		{"pypi", "internal-thing", "1.0", false},
		{"maven", "org.springframework:spring-webmvc", "5.2.9.RELEASE", true},
		{"maven", "org.springframework:spring-webmvc", "5.2.9", false}, // published only with the suffix
		{"maven", "com.acme.internal:billing-core", "3.4.1", false},    // private
		{"golang", "google.golang.org/grpc", "v1.79.2", true},
		{"golang", "google.golang.org/grpc", "1.79.2", true}, // the proxy needs the v prefix; it is added
		{"golang", "github.com/BurntSushi/toml", "v1.4.0", true},
		{"nuget", "Newtonsoft.Json", "13.0.3", true},
		{"nuget", "Newtonsoft.Json", "13.0.3+abc", true},
		{"nuget", "Newtonsoft.Json", "99.0.0", false},
	} {
		if got, err := r.Exists(ctx, c.source, c.name, c.version); err != nil || got != c.want {
			t.Errorf("%s/%s@%s: got %v err=%v want %v", c.source, c.name, c.version, got, err, c.want)
		}
	}
	if ok, err := r.Exists(ctx, "maven", "com.flaky:x", "1.0"); err == nil || ok {
		t.Errorf("an unreachable registry is an error, not a no: ok=%v err=%v", ok, err)
	}
	if _, err := r.Exists(ctx, "deb", "curl", "7"); err == nil {
		t.Error("an unknown source must be an error")
	}
}
