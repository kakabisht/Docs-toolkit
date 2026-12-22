package check

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

// The site serves several versions of its docs, and the run reads one. A
// link to another version the site still serves is not checked, and said
// so; a link to a version it no longer serves is broken, and the message
// names the version.
func TestPublishedVersions(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "docs", "agent", "latest"), 0o755)
	os.WriteFile(filepath.Join(dir, "docs", "agent", "latest", "migrate.md"), []byte("# Migrate\n\n"+
		"[old](/agent/2.55/migrate/) [older](/agent/2.0/migrate/) [here](/agent/latest/gone/) [ok](/agent/latest/migrate/)\n"), 0o644)
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true,
		Published: []crawl.PublishedVersions{{Route: "/agent/:version/", Names: []string{"latest", "3.1", "2.55"}}}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]finding.Finding{}
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		if strings.HasPrefix(f.Rule, "link-") {
			got[f.Target] = f
		}
	}
	if f := got["/agent/2.55/migrate/"]; f.Rule != "link-other-version" || f.Severity != finding.Info || !strings.Contains(f.Message, "2.55") {
		t.Errorf("published version: %+v", f)
	}
	if f := got["/agent/2.0/migrate/"]; f.Rule != "link-missing-file" || !strings.Contains(f.Message, "version 2.0") {
		t.Errorf("retired version: %+v", f)
	}
	if f := got["/agent/latest/gone/"]; f.Rule != "link-missing-file" || strings.Contains(f.Message, "version") {
		t.Errorf("a missing page in the version read: %+v", f)
	}
	if f, ok := got["/agent/latest/migrate/"]; ok {
		t.Errorf("a page that exists: %+v", f)
	}
}
