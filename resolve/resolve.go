// Package resolve finds the latest version of a package from its ecosystem's public registry,
// for dependencies a manifest does not pin.
//
// Only the package name is sent, to the ecosystem's own public registry (the same request
// "npm install" or "pip install" makes). A package that lives only on a private registry is not
// found there; the caller reports it as unresolved.
package resolve

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Default public registry endpoints.
var Defaults = map[string]string{
	"npm":    "https://registry.npmjs.org",
	"pypi":   "https://pypi.org",
	"maven":  "https://repo1.maven.org/maven2",
	"nuget":  "https://api.nuget.org",
	"golang": "https://proxy.golang.org",
}

// ErrNotFound means the registry does not know the package.
var ErrNotFound = errors.New("not found on the public registry")

// Resolver looks up latest versions. It is safe for concurrent use and caches answers.
type Resolver struct {
	Bases map[string]string // registry base URL per source; Defaults when nil
	HTTP  *http.Client

	mu    sync.Mutex
	cache map[string]result
}

type result struct {
	v   string
	err error
}

// New returns a Resolver using the public registries.
func New() *Resolver {
	return &Resolver{HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (r *Resolver) base(source string) (string, error) {
	b := Defaults[source]
	if r.Bases != nil && r.Bases[source] != "" {
		b = r.Bases[source]
	}
	if b == "" {
		return "", fmt.Errorf("no public registry known for %q", source)
	}
	return strings.TrimRight(b, "/"), nil
}

func (r *Resolver) getBody(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := r.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

// Latest returns the newest stable version of a package. name is in Echo's catalog naming:
// npm "@scope/name", PyPI normalized, Maven "group:artifact", NuGet id, Go module path.
func (r *Resolver) Latest(ctx context.Context, source, name string) (string, error) {
	key := source + "\x00" + name
	r.mu.Lock()
	if r.cache == nil {
		r.cache = map[string]result{}
	}
	if c, ok := r.cache[key]; ok {
		r.mu.Unlock()
		return c.v, c.err
	}
	r.mu.Unlock()
	v, err := r.latest(ctx, source, name)
	if ctx.Err() == nil { // do not cache a cancellation
		r.mu.Lock()
		r.cache[key] = result{v, err}
		r.mu.Unlock()
	}
	return v, err
}

func (r *Resolver) latest(ctx context.Context, source, name string) (string, error) {
	base, err := r.base(source)
	if err != nil {
		return "", err
	}
	switch source {
	case "npm":
		b, err := r.getBody(ctx, base+"/"+url.PathEscape(name)+"/latest")
		if err != nil {
			return "", err
		}
		var d struct {
			Version string `json:"version"`
		}
		return nonEmpty(json.Unmarshal(b, &d), d.Version)
	case "pypi":
		b, err := r.getBody(ctx, base+"/pypi/"+url.PathEscape(name)+"/json")
		if err != nil {
			return "", err
		}
		var d struct {
			Info struct {
				Version string `json:"version"`
			} `json:"info"`
		}
		return nonEmpty(json.Unmarshal(b, &d), d.Info.Version)
	case "maven":
		g, a, ok := strings.Cut(name, ":")
		if !ok {
			return "", fmt.Errorf("maven name %q is not group:artifact", name)
		}
		b, err := r.getBody(ctx, base+"/"+strings.ReplaceAll(g, ".", "/")+"/"+a+"/maven-metadata.xml")
		if err != nil {
			return "", err
		}
		var d struct {
			Versioning struct {
				Release  string   `xml:"release"`
				Latest   string   `xml:"latest"`
				Versions []string `xml:"versions>version"`
			} `xml:"versioning"`
		}
		if err := xml.Unmarshal(b, &d); err != nil {
			return "", err
		}
		v := d.Versioning.Release
		if v == "" {
			for _, c := range d.Versioning.Versions { // newest-last; skip snapshots and pre-releases
				if stable(c) {
					v = c
				}
			}
		}
		return nonEmpty(nil, v)
	case "nuget":
		b, err := r.getBody(ctx, base+"/v3-flatcontainer/"+url.PathEscape(strings.ToLower(name))+"/index.json")
		if err != nil {
			return "", err
		}
		var d struct {
			Versions []string `json:"versions"`
		}
		if err := json.Unmarshal(b, &d); err != nil {
			return "", err
		}
		v := ""
		for _, c := range d.Versions { // ascending order
			if stable(c) {
				v = c
			}
		}
		return nonEmpty(nil, v)
	case "golang":
		b, err := r.getBody(ctx, base+"/"+goEscape(name)+"/@latest")
		if err != nil {
			return "", err
		}
		var d struct {
			Version string `json:"Version"`
		}
		return nonEmpty(json.Unmarshal(b, &d), d.Version)
	}
	return "", fmt.Errorf("no public registry known for %q", source)
}

func nonEmpty(err error, v string) (string, error) {
	switch {
	case err != nil:
		return "", err
	case v == "":
		return "", errors.New("the registry returned no version")
	}
	return v, nil
}

// stable reports whether v has no pre-release suffix.
func stable(v string) bool {
	return !strings.ContainsAny(v, "-") && !strings.Contains(strings.ToUpper(v), "SNAPSHOT")
}

// goEscape is the module proxy's case encoding: an upper-case letter becomes "!" and its
// lower-case form.
func goEscape(p string) string {
	var b strings.Builder
	for _, c := range p {
		if unicode.IsUpper(c) {
			b.WriteByte('!')
			b.WriteRune(unicode.ToLower(c))
		} else {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Exists reports whether the public registry publishes this exact version of a package. Echo builds
// only what is on the public registries: a private or internal package, or a version that was never
// published, is refused ("Echo couldn't find the package or that version in its ecosystem's public
// registry"), so asking for it only wastes a request. A registry that cannot be reached returns an
// error, which is not the same as "no".
func (r *Resolver) Exists(ctx context.Context, source, name, version string) (bool, error) {
	key := "exists\x00" + source + "\x00" + name + "\x00" + version
	r.mu.Lock()
	if r.cache == nil {
		r.cache = map[string]result{}
	}
	if c, ok := r.cache[key]; ok {
		r.mu.Unlock()
		return c.v == "yes", c.err
	}
	r.mu.Unlock()
	ok, err := r.exists(ctx, source, name, version)
	if ctx.Err() == nil {
		v := "no"
		if ok {
			v = "yes"
		}
		r.mu.Lock()
		r.cache[key] = result{v, err}
		r.mu.Unlock()
	}
	return ok, err
}

func (r *Resolver) exists(ctx context.Context, source, name, version string) (bool, error) {
	base, err := r.base(source)
	if err != nil {
		return false, err
	}
	probe := func(u string) (bool, error) {
		_, err := r.getBody(ctx, u)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	switch source {
	case "npm":
		return probe(base + "/" + url.PathEscape(name) + "/" + url.PathEscape(version))
	case "pypi":
		return probe(base + "/pypi/" + url.PathEscape(name) + "/" + url.PathEscape(version) + "/json")
	case "maven":
		g, a, ok := strings.Cut(name, ":")
		if !ok {
			return false, fmt.Errorf("maven name %q is not group:artifact", name)
		}
		// the validator Echo uses fetches the POM at exactly this path
		return probe(base + "/" + strings.ReplaceAll(g, ".", "/") + "/" + a + "/" + version + "/" + a + "-" + version + ".pom")
	case "golang":
		if !strings.HasPrefix(version, "v") {
			version = "v" + version // the Go proxy only knows v-prefixed versions
		}
		return probe(base + "/" + goEscape(name) + "/@v/" + goEscape(version) + ".info")
	case "nuget":
		b, err := r.getBody(ctx, base+"/v3-flatcontainer/"+url.PathEscape(strings.ToLower(name))+"/index.json")
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		var d struct {
			Versions []string `json:"versions"`
		}
		if err := json.Unmarshal(b, &d); err != nil {
			return false, err
		}
		want := strings.ToLower(strings.SplitN(version, "+", 2)[0])
		for _, v := range d.Versions {
			if strings.ToLower(strings.SplitN(v, "+", 2)[0]) == want {
				return true, nil
			}
		}
		return false, nil
	}
	return false, fmt.Errorf("no public registry known for %q", source)
}
