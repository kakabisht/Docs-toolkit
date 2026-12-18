package crawl

import (
	"strings"
	"testing"
)

// A project that checks its links with htmltest records its decisions in
// .htmltest.yml, as Jaeger's docs do: directories of old versions it
// doesn't check (IgnoreDirs) and URLs it never checks (IgnoreURLs). Its
// cache of results is kept in the repository.
func TestHTMLTestPolicyAndCache(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"hugo.yaml": "title: Lumen\n",
		".htmltest.yml": "DirectoryPath: public\nCacheExpires: 2190h\nIgnoreDirs:\n  - docs/1.*\nIgnoreURLs:\n" +
			"  - ^/docs/latest(/?|/architecture/)$\n  - ^https://medium.com/\n  - '[invalid'\n",
		"data/refcache.json": `{"https://lumen.example/a": {"StatusCode": 206, "LastSeen": "2026-11-05T12:07:13.1044-05:00"},
			"https://lumen.example/b": {"StatusCode": 404, "LastSeen": "2026-11-05T12:03:43.834336-05:00"}}`,
		"content/_index.md":        "# Lumen\n",
		"content/docs/1.76/cli.md": "# CLI\n",
		"content/docs/2.23/cli.md": "# CLI\n",
	})
	s, err := LoadLocal(root, LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.Policy == nil {
		t.Fatal("the htmltest configuration is not read")
	}
	if src := s.Policy.SkipsPage(pageAt(t, s, "content/docs/1.76/cli.md")); src != ".htmltest.yml" {
		t.Errorf("a page under an IgnoreDirs folder: skipped by %q", src)
	}
	if src := s.Policy.SkipsPage(pageAt(t, s, "content/docs/2.23/cli.md")); src != "" {
		t.Errorf("a page htmltest checks is skipped by %q", src)
	}
	for _, l := range []string{"/docs/latest/architecture/", "https://medium.com/lumen/post"} {
		if !s.Policy.SkipsLink(l) {
			t.Errorf("IgnoreURLs doesn't cover %s", l)
		}
	}
	if s.Policy.SkipsLink("/docs/latest/other/") {
		t.Error("an IgnoreURLs pattern matches too much")
	}
	if !strings.Contains(strings.Join(s.Notes, "\n"), "not valid Go regular expressions") {
		t.Errorf("the invalid pattern is not reported: %v", s.Notes)
	}
	if s.LinkCache == nil || s.LinkCache.File != "data/refcache.json" || s.LinkCache.Len() != 2 {
		t.Fatalf("htmltest cache: %+v", s.LinkCache)
	}
	e, ok := s.LinkCache.Lookup("https://lumen.example/a/")
	if !ok || !e.Passed() || e.When.UTC().Format("2006-01-02") != "2026-11-05" {
		t.Errorf("cached 206: %+v %v", e, ok)
	}

	// links.cache_file names a cache kept somewhere else
	writeTree(t, root, map[string]string{"ci/links.json": `{"https://lumen.example/c": {"StatusCode": 200}}`})
	s, err = LoadLocal(root, LocalOptions{NoGit: true, LinkCacheFile: "ci/links.json"})
	if err != nil {
		t.Fatal(err)
	}
	if s.LinkCache == nil || s.LinkCache.File != "ci/links.json" {
		t.Errorf("links.cache_file: %+v", s.LinkCache)
	}
}
