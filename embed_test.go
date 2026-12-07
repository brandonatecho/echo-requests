package echorequests

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/brandonatecho/echo-requests/internal/guides"
)

var mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// The guides are what customers read inside the app, so a broken cross-link or a missing
// heading is a product bug.
func TestEmbeddedGuidesAreWellFormed(t *testing.T) {
	gs, err := guides.List(Docs)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) < 7 || gs[0].Slug != "overview" {
		t.Fatalf("expected the overview plus the guides, got %+v", gs)
	}
	seen := map[string]bool{}
	files := map[string]bool{}
	for _, g := range gs {
		if seen[g.Slug] {
			t.Errorf("duplicate slug %q", g.Slug)
		}
		seen[g.Slug] = true
		files[g.File] = true
		if g.Title == g.Slug {
			t.Errorf("%s has no top-level heading", g.File)
		}
	}
	for _, g := range gs {
		b, err := fs.ReadFile(Docs, g.File)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range mdLink.FindAllStringSubmatch(string(b), -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			path, _, _ := strings.Cut(target, "#")
			if !strings.HasSuffix(path, ".md") {
				continue // images and non-doc links are not checked here
			}
			// links are relative to the file: README links as docs/x.md, guides link as x.md
			resolved := path
			if g.File != "README.md" {
				resolved = "docs/" + strings.TrimPrefix(path, "./")
			}
			if path == "CONTRIBUTING.md" || path == "docs/CONTRIBUTING.md" {
				continue // GitHub-only file, not embedded
			}
			if !files[resolved] {
				t.Errorf("%s links to %q, which is not an embedded guide", g.File, target)
			}
		}
	}
}
