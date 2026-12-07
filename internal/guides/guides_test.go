package guides

import (
	"errors"
	"testing"
	"testing/fstest"
)

func fsys() fstest.MapFS {
	return fstest.MapFS{
		"README.md":           {Data: []byte("# Echo Requests\n\nintro\n")},
		"docs/02-setup.md":    {Data: []byte("# Set up things\n\n```sh\n# not a heading\n```\n")},
		"docs/01-install.md":  {Data: []byte("some preface\n# Install\n")},
		"docs/notes.txt":      {Data: []byte("ignored")},
		"docs/03-untitled.md": {Data: []byte("no heading here")},
	}
}

func TestListOrderSlugsAndTitles(t *testing.T) {
	gs, err := List(fsys())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range gs {
		got = append(got, g.Slug+"|"+g.Title)
	}
	want := []string{"overview|Overview", "install|Install", "setup|Set up things", "untitled|untitled"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestReadOnlyServesListedGuides(t *testing.T) {
	if b, err := Read(fsys(), "install"); err != nil || string(b) != "some preface\n# Install\n" {
		t.Fatalf("%q %v", b, err)
	}
	// slugs are matched against the list: path-like input never reaches the filesystem
	for _, bad := range []string{"../README.md", "docs/01-install.md", "..", "", "notes", "01-install"} {
		if _, err := Read(fsys(), bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: want ErrNotFound, got %v", bad, err)
		}
	}
}
