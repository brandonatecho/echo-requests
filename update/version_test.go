package update

import "testing"

func TestParseAndCompareVersions(t *testing.T) {
	for _, bad := range []string{"", "dev", "none", "1.2", "1.2.3.4", "a.b.c", "67fd535", "v0.2.0-3-g67fd535-dirty-extra.x"[:3]} {
		if _, ok := parseVersion(bad); ok {
			t.Errorf("%q is not a release version", bad)
		}
	}
	less := func(a, b string) bool {
		x, ok1 := parseVersion(a)
		y, ok2 := parseVersion(b)
		if !ok1 || !ok2 {
			t.Fatalf("unparsable: %q %q", a, b)
		}
		return x.less(y)
	}
	for _, c := range []struct{ a, b string }{
		{"0.1.0", "0.2.0"}, {"v0.2.0", "0.10.0"}, {"1.9.9", "2.0.0"}, {"0.1.1", "0.1.2"},
		{"0.2.0-rc.1", "0.2.0"}, {"0.2.0-rc.1", "0.2.0-rc.2"}, {"0.2.0+abc", "0.2.1"},
	} {
		if !less(c.a, c.b) || less(c.b, c.a) {
			t.Errorf("%s should be older than %s, and not the reverse", c.a, c.b)
		}
	}
	if less("1.2.3", "1.2.3") || less("1.2.3+a", "v1.2.3") {
		t.Error("equal versions are not older than each other (build metadata is ignored)")
	}
	for _, local := range []string{"0.0.0-SNAPSHOT-67fd535", "v0.2.0-3-g67fd535", "v0.2.0-3-g67fd535-dirty", "0.2.0-dirty"} {
		if !isSnapshot(local) {
			t.Errorf("%s is a local build, not a release", local)
		}
	}
	for _, rel := range []string{"0.2.0", "v0.2.0", "0.2.0-rc.1", "1.0.0-beta.2"} {
		if isSnapshot(rel) {
			t.Errorf("%s is a release (or a real pre-release)", rel)
		}
	}
}
