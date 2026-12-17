package kg

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// Collector components in YAML examples are entities, at the line that first
// defines or references one on each page, so explain finds every page whose
// examples use it. A setting under a component (protocols: grpc) is not one.
func TestCollectorComponents(t *testing.T) {
	root := t.TempDir()
	pipelines := "---\ntitle: Pipelines\n---\n\n# Pipelines\n\n```yaml\nreceivers:\n  lumen:\n    protocols:\n      grpc:\nexporters:\n  lumen/backup:\n    endpoint: example:4317\nservice:\n  pipelines:\n    traces:\n      receivers: [lumen]\n      exporters:\n        - lumen/backup\n```\n"
	backup := "---\ntitle: Backup\n---\n\n# Backup\n\n```yaml\nservice:\n  pipelines:\n    logs:\n      exporters: [lumen/backup]\n```\n"
	for rel, b := range map[string]string{"docs/index.md": "# Lumen\n\nSee [pipelines](pipelines.md) and [backup](backup.md).\n", "docs/pipelines.md": pipelines, "docs/backup.md": backup} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := crawl.LoadLocal(root, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	g := Build(s, Options{NoSimilarity: true})
	where := func(q string) string {
		x, err := g.Explain(q)
		if err != nil {
			return err.Error()
		}
		var out []string
		for _, e := range x.Mentions {
			out = append(out, fmt.Sprintf("%s:%d %s", e.File, e.Line, e.Span))
		}
		sort.Strings(out)
		return strings.Join(out, ", ")
	}
	for q, want := range map[string]string{
		"lumen exporter": "docs/backup.md:11 exporters: [lumen/backup], docs/pipelines.md:13 lumen/backup:",
		"lumen receiver": "docs/pipelines.md:9 lumen:",
		"grpc receiver":  `nothing in the graph matches "grpc receiver"`,
	} {
		if got := where(q); got != want {
			t.Errorf("%s: %s\nwant %s", q, got, want)
		}
	}
}
