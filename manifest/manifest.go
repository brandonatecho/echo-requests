// Package manifest reads dependency manifests and lockfiles (requirements.txt, package.json,
// go.mod, pom.xml, ...) and returns the library packages they name, with the exact version
// when the file pins one.
package manifest

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Dep is one dependency named by a manifest.
type Dep struct {
	Source  string `json:"source"`            // npm | pypi | maven | golang | nuget
	Name    string `json:"name"`              // as Echo's catalog spells it (maven group:artifact, pypi normalized)
	Version string `json:"version,omitempty"` // exact version; empty when the file does not pin one
	Spec    string `json:"spec,omitempty"`    // the constraint as written, when it is not an exact version
	File    string `json:"file"`
}

// Pinned reports whether the manifest names one exact version.
func (d Dep) Pinned() bool { return d.Version != "" }

// Result is what one file yielded.
type Result struct {
	File     string   `json:"file"`
	Format   string   `json:"format"`
	Deps     []Dep    `json:"deps"`
	Warnings []string `json:"warnings,omitempty"` // entries that were left out, and why
}

type parser struct {
	format string
	parse  func(file string, data []byte) ([]Dep, []string, error)
}

// Supported lists the file names Parse understands.
const Supported = "requirements*.txt, package.json, package-lock.json, go.mod, pom.xml, *.csproj, packages.config, Pipfile.lock, poetry.lock"

func pick(file string) (parser, bool) {
	full := strings.ToLower(strings.ReplaceAll(file, `\`, "/"))
	base := path.Base(full)
	switch {
	case base == "package.json":
		return parser{"package.json", parsePackageJSON}, true
	case base == "package-lock.json" || base == "npm-shrinkwrap.json":
		return parser{"package-lock.json", parsePackageLock}, true
	case base == "go.mod":
		return parser{"go.mod", parseGoMod}, true
	case base == "pom.xml":
		return parser{"pom.xml", parsePOM}, true
	case strings.HasSuffix(base, ".csproj") || strings.HasSuffix(base, ".fsproj") || strings.HasSuffix(base, ".vbproj") || base == "directory.packages.props":
		return parser{"msbuild project", parseCSProj}, true
	case base == "packages.config":
		return parser{"packages.config", parsePackagesConfig}, true
	case base == "pipfile.lock":
		return parser{"Pipfile.lock", parsePipfileLock}, true
	case base == "poetry.lock":
		return parser{"poetry.lock", parsePoetryLock}, true
	case strings.HasSuffix(base, ".txt") && (strings.Contains(full, "requirements") || strings.Contains(full, "constraints")):
		return parser{"requirements.txt", parseRequirements}, true
	}
	return parser{}, false
}

// Detect reports whether Parse understands a file with this name.
func Detect(file string) bool { _, ok := pick(file); return ok }

// Parse reads one manifest. The format is chosen from the file name. Duplicate packages are
// merged; the same package at two versions is kept at both.
func Parse(file string, data []byte) (*Result, error) {
	p, ok := pick(file)
	if !ok {
		return nil, fmt.Errorf("%s: not a supported manifest (supported: %s)", file, Supported)
	}
	deps, warns, err := p.parse(file, data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	seen := map[string]bool{}
	var out []Dep
	for _, d := range deps {
		d.File = file
		k := d.Source + "\x00" + d.Name + "\x00" + d.Version + "\x00" + d.Spec
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Name < out[j].Name
	})
	return &Result{File: file, Format: p.format, Deps: out, Warnings: warns}, nil
}

var pypiNorm = regexp.MustCompile(`[-_.]+`)

// normPyPI is PEP 503 name normalization, which is how Echo's catalog names PyPI packages.
func normPyPI(n string) string { return strings.ToLower(pypiNorm.ReplaceAllString(n, "-")) }

// exact reports whether v is a single concrete version rather than a range, tag, URL or
// wildcard.
func exact(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, "*^~<>=|, ()[]{}$:/@ \t") {
		return false
	}
	switch strings.ToLower(v) {
	case "latest", "next", "beta", "alpha", "canary", "rc", "dev", "main", "master", "x":
		return false
	}
	for _, seg := range strings.Split(v, ".") {
		if seg == "x" || seg == "X" {
			return false // 1.x
		}
	}
	return v[0] >= '0' && v[0] <= '9' || (v[0] == 'v' && len(v) > 1 && v[1] >= '0' && v[1] <= '9')
}
