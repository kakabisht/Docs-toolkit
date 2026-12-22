package check

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

// A broken link to the site root has no name to compare, so it gets no
// "Did you mean" for a page whose name is short.
func TestNoHintForTheRoot(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "docs", "om"), 0o755)
	os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# Guide\n\n[Home](/) and [instal](instal.md) and [spec](/spec_2.0/)\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "docs", "spec.md"), []byte("# Spec\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "docs", "spec_2_0.md"), []byte("# Spec 2.0\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "docs", "om", "index.md"), []byte("# Om\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "docs", "install.md"), []byte("# Install\n"), 0o644)
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true, BaseURL: "https://lumen.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		if f.Rule == "link-missing-file" {
			got[f.Target] = f.Hint
		}
	}
	if fix := got["/"]; fix == "" || strings.Contains(fix, "Did you mean") {
		t.Errorf("root: %q, want no suggestion", fix)
	}
	if fix := got["instal.md"]; !strings.Contains(fix, "install.md") {
		t.Errorf("instal.md: %q, want install.md suggested", fix)
	}
	// .0 is part of the name, not a file extension
	if fix := got["/spec_2.0/"]; !strings.Contains(fix, "spec_2_0.md") {
		t.Errorf("/spec_2.0/: %q, want spec_2_0.md suggested", fix)
	}
}
