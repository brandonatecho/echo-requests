// Package guides lists and reads the Markdown guides embedded in the binary.
package guides

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

// Guide is one Markdown document.
type Guide struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
	File  string `json:"file"` // path inside the filesystem, e.g. docs/01-install.md
}

// ErrNotFound means no guide has that slug.
var ErrNotFound = errors.New("guide not found")

var numPrefix = regexp.MustCompile(`^\d+-`)

// List returns README.md (as "overview") first, then docs/*.md in filename order. A document's
// slug is its filename without the numeric prefix and extension ("docs/01-install.md" -> "install");
// its title is its first "# " heading.
func List(fsys fs.FS) ([]Guide, error) {
	var out []Guide
	if g, ok := load(fsys, "README.md", "overview", "Overview"); ok {
		out = append(out, g)
	}
	entries, err := fs.ReadDir(fsys, "docs")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var docs []Guide
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		slug := numPrefix.ReplaceAllString(strings.TrimSuffix(e.Name(), ".md"), "")
		if g, ok := load(fsys, "docs/"+e.Name(), slug, ""); ok {
			docs = append(docs, g)
		}
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].File < docs[j].File })
	return append(out, docs...), nil
}

func load(fsys fs.FS, file, slug, forcedTitle string) (Guide, bool) {
	b, err := fs.ReadFile(fsys, file)
	if err != nil {
		return Guide{}, false
	}
	title := forcedTitle
	if title == "" {
		title = firstHeading(b)
	}
	if title == "" {
		title = slug
	}
	return Guide{Slug: slug, Title: title, File: file}, true
}

func firstHeading(b []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(b))
	inFence := false
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if !inFence && strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

// Read returns the Markdown of the guide with the given slug.
func Read(fsys fs.FS, slug string) ([]byte, error) {
	gs, err := List(fsys)
	if err != nil {
		return nil, err
	}
	for _, g := range gs {
		if g.Slug == slug {
			return fs.ReadFile(fsys, g.File)
		}
	}
	return nil, ErrNotFound
}
