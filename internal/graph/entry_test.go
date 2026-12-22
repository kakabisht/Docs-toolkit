package graph

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// Without a page at /, the entry is where / or /docs/ redirects, then a
// configured entry page, then the top index: never just the shortest route.
func TestEntryPage(t *testing.T) {
	pages := map[string]string{
		"docs/specs/index.md":           "# Specs\n",
		"docs/introduction/overview.md": "# Overview\n\n[Specs](../specs/)\n",
		"docs/guides/install.md":        "# Install\n",
	}
	cases := []struct {
		name    string
		extra   map[string]string
		entries []string
		want    string
	}{
		{"redirect from /docs/", map[string]string{"_redirects": "/docs/ /docs/introduction/overview/ 302\n"}, nil, "/docs/introduction/overview"},
		{"redirect from /", map[string]string{"_redirects": "/ /docs/guides/install/ 301\n"}, nil, "/docs/guides/install"},
		{"configured", nil, []string{"/docs/guides/install/"}, "/docs/guides/install"},
		{"top index", map[string]string{"docs/index.md": "# Lumen\n"}, nil, "/docs"},
		{"nothing to go on", nil, nil, ""},
	}
	for _, c := range cases {
		files := map[string]string{}
		for k, v := range pages {
			files[k] = v
		}
		for k, v := range c.extra {
			files[k] = v
		}
		s, err := crawl.LoadLocal(tree(t, files), crawl.LocalOptions{NoGit: true, ContentDir: ".", Routes: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		s.EntryPages = c.entries
		if g := Build(s); g.Entry != c.want {
			t.Errorf("%s: entry %q, want %q", c.name, g.Entry, c.want)
		}
	}
}
