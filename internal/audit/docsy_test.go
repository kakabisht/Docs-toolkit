package audit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/kg"
)

func TestAuditLeavesOutDraftsAndGeneratedLists(t *testing.T) {
	s, err := crawl.LoadLocal("../../testdata/fixtures/hugo-docsy", crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	r := Run(s, Options{Parts: []string{Structure, Findability}})
	if r.Pages != len(s.Pages)-1 {
		t.Errorf("audited %d pages, want %d: the draft is not published", r.Pages, len(s.Pages)-1)
	}
	for _, d := range r.Dimensions {
		for _, it := range d.Items {
			if it.File == "content/en/docs/unfinished.md" {
				t.Errorf("%s: item on the draft: %s", d.ID, it.Message)
			}
		}
		if d.ID != "cross-linking" {
			continue
		}
		// each docs page is in its section's page list; that is not cross-linking
		for _, it := range d.Items {
			if it.File == "content/en/docs/collector/agent.md" {
				return
			}
		}
		t.Error("agent.md is linked only from its section's page list, but cross-linking doesn't list it")
	}
}

// With Docsy's full sidebar (no sidebar_menu_compact), every page of a
// top-level section is one click from any other page of it.
func TestDocsyFullSidebarClicks(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"hugo.yaml":                    "theme: docsy\n",
		"content/_index.md":            "---\ntitle: Home\n---\n[Docs](/docs/)\n",
		"content/docs/_index.md":       "---\ntitle: Docs\nno_list: true\n---\n",
		"content/docs/a/_index.md":     "---\ntitle: A\nno_list: true\n---\n",
		"content/docs/a/b/_index.md":   "---\ntitle: B\nno_list: true\n---\n",
		"content/docs/a/b/c/_index.md": "---\ntitle: C\nno_list: true\n---\n",
		"content/blog/_index.md":       "---\ntitle: Blog\n---\n",
		"content/docs/a/b/c/deep.md":   "---\ntitle: Deep\n---\n",
		// d/ has no _index.md: in Hugo its page belongs to section c
		"content/docs/a/b/c/d/deeper.md": "---\ntitle: Deeper\n---\n",
	}
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	depth := func(compact bool) int {
		cfg := "theme: docsy\n"
		if compact {
			cfg += "params:\n  ui:\n    sidebar_menu_compact: true\n"
		}
		if err := os.WriteFile(filepath.Join(root, "hugo.yaml"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := crawl.LoadLocal(root, crawl.LocalOptions{NoGit: true})
		if err != nil {
			t.Fatal(err)
		}
		a := &auditor{s: s, g: kg.Build(s, kg.Options{NoSimilarity: true})}
		for _, p := range s.Pages {
			a.pages = append(a.pages, p)
		}
		c := a.clicks("/")
		if c["/blog"] != 1 {
			t.Errorf("compact=%v: blog is %d clicks away, want 1", compact, c["/blog"])
		}
		if c["/docs/a/b/c/d/deeper"] != c["/docs/a/b/c/deep"] {
			t.Errorf("compact=%v: the page in a folder without an index is %d clicks away, want %d like its section's other pages", compact, c["/docs/a/b/c/d/deeper"], c["/docs/a/b/c/deep"])
		}
		return c["/docs/a/b/c/deep"]
	}
	full, compact := depth(false), depth(true)
	// home -> docs -> deep (the docs sidebar lists it), not home -> deep:
	// the home page has no sidebar
	if full != 2 {
		t.Errorf("full sidebar: deep page is %d clicks away, want 2", full)
	}
	// home -> docs -> a -> b -> c -> deep
	if compact != 5 {
		t.Errorf("compact sidebar: deep page is %d clicks away, want 5", compact)
	}
}
