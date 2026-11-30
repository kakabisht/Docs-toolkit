package crawl

import (
	"os"
	"path/filepath"
	"testing"
)

// An Astro site has src/pages full of .astro files and its Markdown in
// src/content: the content root is the folder that holds pages.
func TestDetectContentSkipsFoldersWithoutPages(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("astro.config.mjs", "export default {}\n")
	write("src/pages/index.astro", "---\n---\n<h1>Home</h1>\n")
	write("src/content/blog/hello.md", "# Hello\n")

	if got := detectContent(root); got != "src/content" {
		t.Fatalf("detectContent = %q, want src/content", got)
	}
	s, err := LoadLocal(root, LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Pages) != 1 {
		t.Fatalf("read %d pages, want 1", len(s.Pages))
	}
}

func TestApplyRoutes(t *testing.T) {
	routes := map[string]string{"blog": "/blogs", "docs/api": "/reference/", "docs": "/guide"}
	for key, want := range map[string]string{
		"/blog/hello":    "/blogs/hello",
		"/blog":          "/blogs",
		"/blogger/x":     "/blogger/x",
		"/docs/api/auth": "/reference/auth",
		"/docs/intro":    "/guide/intro",
		"/about":         "/about",
	} {
		if got := applyRoutes(key, routes); got != want {
			t.Errorf("applyRoutes(%q) = %q, want %q", key, got, want)
		}
	}
}
