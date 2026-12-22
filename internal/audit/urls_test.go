package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

// A blog post's URL carries its date by convention; a docs page's URL
// shouldn't. The URL judged is the one the page is published at.
func TestURLDates(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"docs/index.md":                  "# Lumen\n",
		"docs/2024-05/notes.md":          "# Notes\n",
		"docs/blog/2024-05-01-launch.md": "# Launch\n",
		"docs/news/2023/06/agent.md":     "# Agent\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	s, err := crawl.LoadLocal(root, crawl.LocalOptions{NoGit: true,
		Routes: map[string]string{"blog/:year-:month-:day-:slug.md": "/blog/:year/:month/:day/:slug/"}})
	if err != nil {
		t.Fatal(err)
	}
	r := Run(s, Options{Parts: []string{Structure}})
	got := map[string]string{}
	for _, d := range r.Dimensions {
		if d.ID == "urls" {
			for _, it := range d.Items {
				got[it.File] = it.Message
			}
		}
	}
	if m := got["docs/2024-05/notes.md"]; !strings.Contains(m, "a date") {
		t.Errorf("a dated docs URL: %q", m)
	}
	for _, f := range []string{"docs/blog/2024-05-01-launch.md", "docs/news/2023/06/agent.md"} {
		if m, ok := got[f]; ok {
			t.Errorf("%s: %q, want a clean URL", f, m)
		}
	}
}
