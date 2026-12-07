package manifest

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/brandonatecho/echo-requests/cover"
	"github.com/brandonatecho/echo-requests/echoreq"
)

// ParseSBOM reads the components of a CycloneDX JSON SBOM that Echo serves libraries for
// (npm, PyPI, Maven, Go, NuGet), each at the version the SBOM records. Components in other
// ecosystems (OS packages, ...) are counted in the warnings, not checked.
func ParseSBOM(file string, data []byte) (*Result, error) {
	var doc struct {
		BOMFormat  string `json:"bomFormat"`
		Components []struct {
			Purl string `json:"purl"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if doc.BOMFormat != "CycloneDX" {
		return nil, fmt.Errorf("%s: not a CycloneDX JSON SBOM (supported manifests: %s)", file, Supported)
	}
	res := &Result{File: file, Format: "CycloneDX SBOM"}
	other := 0
	seen := map[string]bool{}
	for _, c := range doc.Components {
		r, ok := cover.ParsePurl(c.Purl)
		if !ok {
			other++
			continue
		}
		k := r.Source + "\x00" + r.Name + "\x00" + r.Version
		if seen[k] {
			continue
		}
		seen[k] = true
		res.Deps = append(res.Deps, Dep{Source: r.Source, Name: r.Name, Version: r.Version, File: file})
	}
	if other > 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%d components in other ecosystems (OS packages and the like) were not checked", other))
	}
	return res, nil
}

// ParseList reads a plain list, one package per line: source/name=version, or source/name for
// "the latest". Blank lines and "#" comments are ignored. Example lines:
//
//	npm/axios=1.6.7
//	maven/org.apache.logging.log4j:log4j-core=2.17.1
//	pypi/requests
func ParseList(file string, data []byte) (*Result, error) {
	res := &Result{File: file, Format: "package list"}
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if i := strings.Index(l, " #"); i >= 0 {
			l = strings.TrimSpace(l[:i])
		}
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		src, rest, ok := strings.Cut(l, "/")
		name, ver := rest, ""
		if i := strings.LastIndex(rest, "="); i >= 0 {
			name, ver = rest[:i], rest[i+1:]
		}
		if !ok || name == "" || !isSource(src) {
			return nil, fmt.Errorf("%s: %q: expected source/name=version (or source/name) with source one of %s", file, l, strings.Join(echoreq.LibrarySources, ", "))
		}
		d := Dep{Source: src, Name: name, File: file}
		if src == "pypi" {
			d.Name = normPyPI(name)
		}
		if exact(ver) {
			d.Version = ver
		} else if ver != "" {
			d.Spec = ver
		}
		res.Deps = append(res.Deps, d)
	}
	return res, nil
}

func isSource(s string) bool {
	for _, k := range echoreq.LibrarySources {
		if s == k {
			return true
		}
	}
	return false
}

// Read parses a file of any supported kind: a manifest or lockfile chosen by its name, or
// otherwise a CycloneDX JSON SBOM.
func Read(file string, data []byte) (*Result, error) {
	if Detect(file) {
		return Parse(file, data)
	}
	if strings.HasSuffix(strings.ToLower(file), ".json") {
		return ParseSBOM(file, data)
	}
	return nil, fmt.Errorf("%s: not a supported file (supported: %s, or a CycloneDX .json SBOM)", file, Supported)
}
