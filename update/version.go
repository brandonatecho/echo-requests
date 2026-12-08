package update

import (
	"regexp"
	"strconv"
	"strings"
)

// semver is a version like 1.2.3 or 1.2.3-rc.1 (a leading "v" and +build metadata are ignored).
type semver struct {
	major, minor, patch int
	pre                 string // "" for a release
}

// parseVersion reads vMAJOR.MINOR.PATCH[-pre][+meta]. Anything else (a commit hash, "dev", the
// output of git describe) is not a release version.
func parseVersion(s string) (semver, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "+")
	core, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p == "" {
			return semver{}, false
		}
		n[i] = v
	}
	return semver{n[0], n[1], n[2], pre}, true
}

// less reports whether a is an older version than b. A pre-release is older than its release.
func (a semver) less(b semver) bool {
	for _, p := range [][2]int{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if p[0] != p[1] {
			return p[0] < p[1]
		}
	}
	switch {
	case a.pre == b.pre:
		return false
	case a.pre == "":
		return false
	case b.pre == "":
		return true
	}
	return a.pre < b.pre
}

// describeSuffix matches what `git describe` appends to a tag for a build that is not exactly the tag:
// v0.2.0-3-g67fd535, v0.2.0-3-g67fd535-dirty, v0.2.0-dirty.
var describeSuffix = regexp.MustCompile(`-(\d+-g[0-9a-f]{4,}|dirty)(-dirty)?$`)

// isSnapshot reports whether a version came from a local or snapshot build rather than a release.
func isSnapshot(s string) bool {
	return strings.Contains(strings.ToUpper(s), "SNAPSHOT") || describeSuffix.MatchString(s)
}
