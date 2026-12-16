package kg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

// Docsy writes a list of a section's pages on its section page, so a section
// page is not a dead end; drafts are not published, so they are not nodes.
func TestDocsyListsAndDrafts(t *testing.T) {
	s, err := crawl.LoadLocal("../../testdata/fixtures/hugo-docsy", crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	g := Build(s, Options{NoSimilarity: true})
	if g.Node(PageID("/docs/unfinished")) != nil {
		t.Error("the draft is a node")
	}
	st := g.ComputeStats(10)
	for _, p := range st.DeadEnds {
		if p == PageID("/docs") || p == PageID("/docs/collector") {
			t.Errorf("%s lists its pages (Docsy), but is a dead end", p)
		}
	}
	generated := 0
	for _, e := range g.Edges {
		if e.Type == ELinksTo && e.Span == "generated: section page list" {
			generated++
		}
	}
	if generated == 0 {
		t.Error("no edges from section page lists")
	}
}

// Text reused through an include is written once: pages that share only an
// include don't overlap. Text copied into two pages does.
func TestIncludedTextIsNotOverlap(t *testing.T) {
	shared := "Send your telemetry to the OpenTelemetry Collector first, so that it is exported correctly, retried when a backend is down and batched before it leaves the host. "
	root := t.TempDir()
	for rel, body := range map[string]string{
		"hugo.yaml":                       "title: x\n",
		"content/_index.md":               "---\ntitle: Home\n---\n",
		"content/docs/_includes/intro.md": shared + shared + "\n",
		"content/docs/go.md":              "---\ntitle: Go\n---\n\n{{% include intro.md %}}\n\nGo has its own exporter package with a small API.\n",
		"content/docs/rust.md":            "---\ntitle: Rust\n---\n\n{{% include intro.md %}}\n\nRust uses a crate per exporter, built on async runtimes.\n",
		"content/docs/copy-a.md":          "---\ntitle: Copy A\n---\n\n" + shared + shared + "\n",
		"content/docs/copy-b.md":          "---\ntitle: Copy B\n---\n\n" + shared + shared + "\n",
	} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := crawl.LoadLocal(root, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if p := s.Page("/docs/go"); p == nil || len(p.Includes) != 1 || p.Includes[0].Path == "" {
		t.Fatalf("the include did not resolve: %+v", p)
	}
	overlaps := map[[2]string]bool{}
	for _, e := range Build(s, Options{}).Edges {
		if e.Type == EOverlaps {
			overlaps[[2]string{e.From, e.To}] = true
			overlaps[[2]string{e.To, e.From}] = true
		}
	}
	if overlaps[[2]string{PageID("/docs/go"), PageID("/docs/rust")}] {
		t.Error("go and rust overlap through the include they share")
	}
	if !overlaps[[2]string{PageID("/docs/copy-a"), PageID("/docs/copy-b")}] {
		t.Error("the pages with copied text don't overlap")
	}
}
