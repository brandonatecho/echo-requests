package manifest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ---- requirements.txt -------------------------------------------------------------------

var reqLine = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)\s*(\[[^\]]*\])?\s*(.*)$`)

func parseRequirements(_ string, data []byte) ([]Dep, []string, error) {
	var deps []Dep
	var warns []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var cont strings.Builder
	for sc.Scan() {
		line := sc.Text()
		if strings.HasSuffix(line, "\\") { // line continuation (used with --hash)
			cont.WriteString(strings.TrimSuffix(line, "\\") + " ")
			continue
		}
		line = cont.String() + line
		cont.Reset()
		if i := strings.Index(line, " #"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "-") { // -r other.txt, -e ., --index-url ...
			if strings.HasPrefix(line, "-r") || strings.HasPrefix(line, "--requirement") || strings.HasPrefix(line, "-c") || strings.HasPrefix(line, "-e") || strings.HasPrefix(line, "--editable") {
				warns = append(warns, fmt.Sprintf("%q is not followed; upload that file too", line))
			}
			continue
		}
		if i := strings.Index(line, ";"); i >= 0 { // environment marker
			line = strings.TrimSpace(line[:i])
		}
		if i := strings.Index(line, " --"); i >= 0 { // per-requirement options (--hash=...)
			line = strings.TrimSpace(line[:i])
		}
		if strings.Contains(line, "://") || strings.Contains(line, " @ ") {
			warns = append(warns, fmt.Sprintf("%q installs from a URL, so there is no registry version to check", line))
			continue
		}
		m := reqLine.FindStringSubmatch(line)
		if m == nil {
			warns = append(warns, fmt.Sprintf("%q is not a requirement line", line))
			continue
		}
		d := Dep{Source: "pypi", Name: normPyPI(m[1])}
		rest := strings.TrimSpace(m[3])
		switch {
		case rest == "":
		case strings.HasPrefix(rest, "==="), strings.HasPrefix(rest, "=="):
			v := strings.TrimSpace(strings.TrimLeft(rest, "="))
			if exact(v) && !strings.Contains(v, ",") {
				d.Version = v
			} else {
				d.Spec = rest // "==1.*" or a compound specifier
			}
		default:
			d.Spec = rest
		}
		deps = append(deps, d)
	}
	return deps, warns, sc.Err()
}

// ---- package.json / package-lock.json ----------------------------------------------------

func parsePackageJSON(_ string, data []byte) ([]Dep, []string, error) {
	var pj struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	if err := json.Unmarshal(data, &pj); err != nil {
		return nil, nil, err
	}
	var deps []Dep
	var warns []string
	for _, group := range []map[string]string{pj.Dependencies, pj.DevDependencies, pj.OptionalDependencies} {
		for name, spec := range group {
			spec = strings.TrimSpace(spec)
			switch {
			case strings.HasPrefix(spec, "npm:"): // alias: "x": "npm:real@1.2.3"
				rn, rv, ok := strings.Cut(strings.TrimPrefix(spec, "npm:"), "@")
				if i := strings.LastIndex(spec, "@"); strings.HasPrefix(spec, "npm:@") && i > 4 { // scoped real name
					rn, rv, ok = spec[4:i], spec[i+1:], true
				}
				d := Dep{Source: "npm", Name: rn}
				if ok && exact(rv) {
					d.Version = strings.TrimPrefix(rv, "v")
				} else if ok {
					d.Spec = rv
				}
				deps = append(deps, d)
			case strings.Contains(spec, "://"), strings.HasPrefix(spec, "git+"), strings.HasPrefix(spec, "file:"),
				strings.HasPrefix(spec, "link:"), strings.HasPrefix(spec, "workspace:"), strings.HasPrefix(spec, "github:"),
				strings.HasPrefix(spec, "./"), strings.HasPrefix(spec, "../"), strings.HasPrefix(spec, "/"),
				strings.Count(spec, "/") == 1 && !strings.ContainsAny(spec, " ><=~^"): // "user/repo" shorthand
				warns = append(warns, fmt.Sprintf("%s: %q does not come from the npm registry", name, spec))
			default:
				d := Dep{Source: "npm", Name: name}
				if exact(spec) {
					d.Version = strings.TrimPrefix(spec, "v")
				} else if spec != "" && spec != "*" && spec != "latest" {
					d.Spec = spec
				}
				deps = append(deps, d)
			}
		}
	}
	return deps, warns, nil
}

func parsePackageLock(_ string, data []byte) ([]Dep, []string, error) {
	var lock struct {
		Packages map[string]struct {
			Name     string `json:"name"`
			Version  string `json:"version"`
			Link     bool   `json:"link"`
			Resolved string `json:"resolved"`
		} `json:"packages"`
		Dependencies map[string]struct {
			Version string `json:"version"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, nil, err
	}
	var deps []Dep
	for key, p := range lock.Packages {
		if key == "" || p.Link || p.Version == "" {
			continue
		}
		name := p.Name
		if i := strings.LastIndex(key, "node_modules/"); name == "" && i >= 0 {
			name = key[i+len("node_modules/"):]
		}
		if name == "" || (p.Resolved != "" && !strings.HasPrefix(p.Resolved, "http")) {
			continue
		}
		deps = append(deps, Dep{Source: "npm", Name: name, Version: p.Version})
	}
	if len(lock.Packages) == 0 { // lockfileVersion 1
		for name, p := range lock.Dependencies {
			if exact(p.Version) {
				deps = append(deps, Dep{Source: "npm", Name: name, Version: p.Version})
			}
		}
	}
	return deps, nil, nil
}

// ---- go.mod -----------------------------------------------------------------------------

func parseGoMod(_ string, data []byte) ([]Dep, []string, error) {
	var deps []Dep
	sc := bufio.NewScanner(bytes.NewReader(data))
	inBlock, inOther := false, false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "":
		case line == ")":
			inBlock, inOther = false, false
		case strings.HasPrefix(line, "require ("):
			inBlock = true
		case strings.HasSuffix(line, "(") && !strings.HasPrefix(line, "require"):
			inOther = true // replace ( / exclude ( / retract (
		case inOther:
		case inBlock, strings.HasPrefix(line, "require "):
			line = strings.TrimSpace(strings.TrimPrefix(line, "require "))
			f := strings.Fields(line)
			if len(f) >= 2 && strings.HasPrefix(f[1], "v") {
				deps = append(deps, Dep{Source: "golang", Name: f[0], Version: f[1]})
			}
		}
	}
	return deps, nil, sc.Err()
}

// ---- pom.xml ----------------------------------------------------------------------------

func parsePOM(_ string, data []byte) ([]Dep, []string, error) {
	var pom struct {
		Properties struct {
			Inner []struct {
				XMLName xml.Name
				Value   string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"properties"`
		Parent struct {
			Version string `xml:"version"`
		} `xml:"parent"`
		Version string `xml:"version"`
		Deps    []struct {
			Group    string `xml:"groupId"`
			Artifact string `xml:"artifactId"`
			Version  string `xml:"version"`
			Scope    string `xml:"scope"`
		} `xml:"dependencies>dependency"`
		Managed []struct {
			Group    string `xml:"groupId"`
			Artifact string `xml:"artifactId"`
			Version  string `xml:"version"`
		} `xml:"dependencyManagement>dependencies>dependency"`
	}
	if err := xml.Unmarshal(data, &pom); err != nil {
		return nil, nil, err
	}
	props := map[string]string{"project.version": firstNonEmpty(pom.Version, pom.Parent.Version)}
	for _, p := range pom.Properties.Inner {
		props[p.XMLName.Local] = strings.TrimSpace(p.Value)
	}
	managed := map[string]string{}
	for _, m := range pom.Managed {
		managed[m.Group+":"+m.Artifact] = m.Version
	}
	subst := func(v string) string {
		v = strings.TrimSpace(v)
		for range 4 { // property values may refer to other properties
			if !strings.Contains(v, "${") {
				break
			}
			for k, pv := range props {
				v = strings.ReplaceAll(v, "${"+k+"}", pv)
			}
		}
		return v
	}
	var deps []Dep
	var warns []string
	for _, d := range pom.Deps {
		name := strings.TrimSpace(d.Group) + ":" + strings.TrimSpace(d.Artifact)
		v := subst(firstNonEmpty(d.Version, managed[name]))
		dep := Dep{Source: "maven", Name: name}
		switch {
		case v == "":
			warns = append(warns, name+": version comes from a parent POM or BOM that was not uploaded, so the latest is checked instead")
		case exact(v):
			dep.Version = v
		case strings.Contains(v, "${"):
			warns = append(warns, fmt.Sprintf("%s: version %q refers to a property that is not defined in this file, so the latest is checked instead", name, v))
		default:
			dep.Spec = v
		}
		deps = append(deps, dep)
	}
	return deps, warns, nil
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---- NuGet ------------------------------------------------------------------------------

func parseCSProj(_ string, data []byte) ([]Dep, []string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var deps []Dep
	var warns []string
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, nil, err
		}
		el, ok := tok.(xml.StartElement)
		if !ok || (el.Name.Local != "PackageReference" && el.Name.Local != "PackageVersion") {
			continue
		}
		var id, ver string
		for _, a := range el.Attr {
			switch a.Name.Local {
			case "Include", "Update":
				id = a.Value
			case "Version", "VersionOverride":
				ver = a.Value
			}
		}
		if id == "" {
			continue
		}
		d := Dep{Source: "nuget", Name: id}
		switch {
		case ver == "":
		case strings.Contains(ver, "$("):
			warns = append(warns, fmt.Sprintf("%s: version %q is an MSBuild property, so the latest is checked instead", id, ver))
		case exact(ver):
			d.Version = ver
		default:
			d.Spec = ver // "[1.0,2.0)" and the like
		}
		deps = append(deps, d)
	}
	return deps, warns, nil
}

func parsePackagesConfig(_ string, data []byte) ([]Dep, []string, error) {
	var pc struct {
		Packages []struct {
			ID      string `xml:"id,attr"`
			Version string `xml:"version,attr"`
		} `xml:"package"`
	}
	if err := xml.Unmarshal(data, &pc); err != nil {
		return nil, nil, err
	}
	var deps []Dep
	for _, p := range pc.Packages {
		if p.ID != "" {
			deps = append(deps, Dep{Source: "nuget", Name: p.ID, Version: p.Version})
		}
	}
	return deps, nil, nil
}

// ---- Python lockfiles -------------------------------------------------------------------

func parsePipfileLock(_ string, data []byte) ([]Dep, []string, error) {
	var lock struct {
		Default map[string]struct {
			Version string `json:"version"`
			Index   string `json:"index"`
			Git     string `json:"git"`
		} `json:"default"`
		Develop map[string]struct {
			Version string `json:"version"`
			Git     string `json:"git"`
		} `json:"develop"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, nil, err
	}
	var deps []Dep
	add := func(name, version, git string) {
		if git != "" {
			return
		}
		deps = append(deps, Dep{Source: "pypi", Name: normPyPI(name), Version: strings.TrimPrefix(version, "==")})
	}
	for n, p := range lock.Default {
		add(n, p.Version, p.Git)
	}
	for n, p := range lock.Develop {
		add(n, p.Version, p.Git)
	}
	return deps, nil, nil
}

func parsePoetryLock(_ string, data []byte) ([]Dep, []string, error) {
	var deps []Dep
	var name, version, srcType string
	flush := func() {
		// a git/url/directory/file dependency has no registry version to check
		if name != "" && version != "" && srcType == "" {
			deps = append(deps, Dep{Source: "pypi", Name: normPyPI(name), Version: version})
		}
		name, version, srcType = "", "", ""
	}
	section := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "[[package]]":
			flush()
			section = "package"
		case strings.HasPrefix(line, "["):
			section = strings.Trim(line, "[]") // package.dependencies, package.source, metadata, ...
		case section == "package" && strings.HasPrefix(line, "name"):
			name = tomlString(line)
		case section == "package" && strings.HasPrefix(line, "version"):
			version = tomlString(line)
		case section == "package.source" && strings.HasPrefix(line, "type"):
			if v := tomlString(line); v == "git" || v == "url" || v == "directory" || v == "file" {
				srcType = v
			}
		}
	}
	flush()
	sort.SliceStable(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })
	return deps, nil, sc.Err()
}

func tomlString(line string) string {
	_, v, ok := strings.Cut(line, "=")
	if !ok {
		return ""
	}
	return strings.Trim(strings.TrimSpace(v), `"'`)
}
