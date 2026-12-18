package crawl

import (
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// Pages left out with exclude (or not kept by include) are not checked, but
// they are still published: links to them are not broken.
func TestExcludedPagesStillResolve(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"hugo.yaml":                      versionedHugo,
		"content/_index.md":              "# Home\n",
		"content/docs/v2/_index.md":      "---\ntitle: v2\n---\n",
		"content/docs/v2/2.23/_index.md": "---\ntitle: Intro\n---\n[FAQ](faq/) and [old FAQ](/docs/2.23/questions/)\n",
		"content/docs/v2/2.23/faq.md":    "---\ntitle: FAQ\naliases: [questions]\n---\n## Ports\n",
	})
	s, err := LoadLocal(root, LocalOptions{NoGit: true, Exclude: []string{"docs/v2/2.23/faq.md"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range s.Pages {
		if p.RepoPath == "content/docs/v2/2.23/faq.md" {
			t.Fatal("the excluded page is among the pages checked")
		}
	}
	intro := pageAt(t, s, "content/docs/v2/2.23/_index.md")
	for _, href := range []string{"faq/", "/docs/2.23/faq/", "/docs/2.23/questions/", "faq.md#ports"} {
		tg := s.Resolve(intro, href)
		if !tg.Exists || tg.Page == nil || tg.Page.NotChecked == "" {
			t.Errorf("%s: %+v, want the excluded page", href, tg)
		}
	}
	if tg := s.Resolve(intro, "/docs/2.23/missing/"); tg.Exists {
		t.Errorf("a missing page resolves: %+v", tg)
	}
}

// Hugo doesn't write a page whose front matter sets build.render to never or
// link (or false): it is not checked, and its title isn't compared.
func TestUnrenderedHugoPages(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"hugo.yaml":                       versionedHugo,
		"content/_index.md":               "# Home\n",
		"content/docs/v2/_index.md":       "---\ntitle: v2\n---\n",
		"content/docs/v2/2.23/_index.md":  "---\ntitle: Introduction\n---\n",
		"content/docs/v2/2.23/sidebar.md": "---\ntitle: Introduction\nsidebar_only: true\nbuild:\n  render: link\n  list: always\n---\n",
		"content/docs/v2/2.23/never.md":   "---\ntitle: Never\nbuild: {render: never}\n---\n",
		"content/docs/v2/2.23/old.md":     "---\ntitle: Old\n_build: {render: false}\n---\n",
		"content/docs/v2/2.23/shown.md":   "---\ntitle: Shown\nbuild: {render: always}\n---\n",
	})
	s, err := LoadLocal(root, LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, p := range s.Pages {
		got[p.RepoPath] = true
	}
	for _, f := range []string{"sidebar.md", "never.md", "old.md"} {
		if got["content/docs/v2/2.23/"+f] {
			t.Errorf("%s is checked, but Hugo doesn't render it", f)
		}
	}
	if !got["content/docs/v2/2.23/shown.md"] {
		t.Error("a page with build.render: always is not checked")
	}
	intro := pageAt(t, s, "content/docs/v2/2.23/_index.md")
	if tg := s.Resolve(intro, "never.md"); !tg.Exists || tg.Page == nil || tg.Page.NotChecked == "" {
		t.Errorf("a link to an unrendered page: %+v", tg)
	}
}

// Redirect rules a template generates (Jaeger's /docs/latest/* from
// layouts/index.redirects) can't be read from a file: links.redirects gives
// them in the _redirects format.
func TestConfiguredRedirects(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"hugo.yaml":                                   versionedHugo,
		"content/_index.md":                           "# Home\n",
		"content/get-involved.md":                     "# Get involved\n[Architecture](/docs/latest/architecture/)\n",
		"content/docs/v2/_index.md":                   "---\ntitle: v2\n---\n",
		"content/docs/v2/2.23/_index.md":              "---\ntitle: Intro\n---\n",
		"content/docs/v2/2.23/architecture/_index.md": "---\ntitle: Architecture\n---\n",
	})
	from := func(s *Site) *model.Page { return pageAt(t, s, "content/get-involved.md") }
	plain, err := LoadLocal(root, LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if tg := plain.Resolve(from(plain), "/docs/latest/architecture/"); tg.Exists {
		t.Fatalf("resolves without the rule: %+v", tg)
	}
	s, err := LoadLocal(root, LocalOptions{NoGit: true, Redirects: []string{"/docs/latest/* /docs/2.23/:splat 302", "/docs/latest /docs/2.23 302!"}})
	if err != nil {
		t.Fatal(err)
	}
	tg := s.Resolve(from(s), "/docs/latest/architecture/")
	if !tg.Exists || tg.Page == nil || tg.Page.Key != "/docs/2.23/architecture" || !tg.ViaAlias {
		t.Errorf("with links.redirects: %+v", tg)
	}
}
