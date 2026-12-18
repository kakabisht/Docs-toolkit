package check

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

// TestHugoDocsySite checks a site in the style of opentelemetry.io and
// expects none of the false positives docsbot reported on it before:
// mounted pages and images, redirects, other languages, _includes folders,
// comment shortcodes, markdownlint comments, decorative images and the
// project's own link-check policy. include_shortcodes names the project
// shortcode that wraps an include, as a docsbot.yml for the site would.
func TestHugoDocsySite(t *testing.T) {
	s, err := crawl.LoadLocal("../../testdata/fixtures/hugo-docsy", crawl.LocalOptions{NoGit: true,
		IncludeShortcodes: map[string]string{"docs/languages/exporters/intro": "exporters/intro.md"}})
	if err != nil {
		t.Fatal(err)
	}
	fs := Run(context.Background(), s, Options{Offline: true})
	got := map[string][]finding.Finding{}
	for _, f := range fs {
		got[f.Rule] = append(got[f.Rule], f)
	}
	for _, rule := range []string{"image-missing", "include-missing", "heading-skipped-level", "content-todo"} {
		for _, f := range got[rule] {
			t.Errorf("false positive: %s %s:%d %s", f.Rule, f.File, f.Line, f.Message)
		}
	}
	// the one missing anchor is in a {{ if }} block of an included file: it
	// renders only on pages that pass the parameter, so it is info
	if m := got["link-missing-anchor"]; len(m) != 1 || m[0].File != "content/en/docs/_includes/exporters/intro.md" || m[0].Severity != finding.Info ||
		!strings.Contains(m[0].Message, "{{ if }}") {
		t.Errorf("link-missing-anchor: %+v, want one, as info, in the conditional block of exporters/intro.md", m)
	}
	// the one broken link is on a post the project's link checker skips
	if m := got["link-missing-file"]; len(m) != 1 || m[0].File != "content/en/blog/2019/old.md" || m[0].Severity != finding.Info ||
		!strings.Contains(m[0].Message, "link_check_exclude_path") {
		t.Errorf("link-missing-file: %+v, want one, as info, on the 2019 post", m)
	}
	// alt="" is decorative; ![](...) has no alt text
	if m := got["image-missing-alt"]; len(m) != 1 || m[0].File != "content/en/docs/collector/lint.md" {
		t.Errorf("image-missing-alt: %+v, want only the Markdown image in lint.md", m)
	}
	redirects := 0
	for _, f := range got["link-redirect"] {
		if f.File == "content/en/docs/collector/agent.md" {
			redirects++
		}
	}
	if redirects != 3 {
		t.Errorf("link-redirect on agent.md: %d, want 3 (front matter, _redirects, netlify.toml): %+v", redirects, got["link-redirect"])
	}
	if m := got["content-todo-mention"]; len(m) != 1 || m[0].File != "content/en/blog/2025/new.md" {
		t.Errorf("content-todo-mention: %+v, want the post that writes about a TODO", m)
	}
	orphans := map[string]bool{}
	for _, f := range got["page-orphan"] {
		orphans[f.File] = true
	}
	if !orphans["content/en/docs/hidden.md"] || len(orphans) != 1 {
		t.Errorf("orphans %v, want only hidden.md (toc_hide and hide_summary keep it out of the sidebar and the section list)", orphans)
	}
}

func TestIgnoreFragments(t *testing.T) {
	s, err := crawl.LoadLocal("../../testdata/fixtures/hugo-docsy", crawl.LocalOptions{NoGit: true, NoProjectPolicy: true})
	if err != nil {
		t.Fatal(err)
	}
	// without the project's lychee exclude, #type-Foo on the spec page is missing
	has := func(fs []finding.Finding) bool {
		for _, f := range fs {
			if f.Rule == "link-missing-anchor" && strings.Contains(f.Target, "#type-") {
				return true
			}
		}
		return false
	}
	if !has(Run(context.Background(), s, Options{Offline: true})) {
		t.Fatal("expected a missing #type-Foo anchor without the lychee exclude")
	}
	if has(Run(context.Background(), s, Options{Offline: true, IgnoreFragments: compileList(t, `^type-`)})) {
		t.Error("links.ignore_fragments did not skip #type-Foo")
	}
}

func TestGitHubAnchors(t *testing.T) {
	for _, c := range []struct {
		u, raw string
		gh     bool
	}{
		{"https://github.com/o/r", "https://raw.githubusercontent.com/o/r/HEAD/README.md", true},
		{"https://github.com/o/r/blob/main/docs/CHANGELOG.md", "https://raw.githubusercontent.com/o/r/main/docs/CHANGELOG.md", true},
		{"https://github.com/o/r/tree/v1.2/community", "https://raw.githubusercontent.com/o/r/v1.2/community/README.md", true},
		{"https://github.com/o/r/blob/main/main.go", "", true},
		{"https://github.com/o/r/issues/1", "", false},
		{"https://example.com/o/r", "", false},
	} {
		raw, gh := githubRaw(c.u)
		if raw != c.raw || gh != c.gh {
			t.Errorf("githubRaw(%s) = %q %v, want %q %v", c.u, raw, gh, c.raw, c.gh)
		}
	}
	a := githubAnchors([]byte("# Change log\n\n## v1.2.0 (2025-01-02)\n\n<a name=\"Old-Name\"></a>\n"))
	for _, want := range []string{"change-log", "v120-2025-01-02", "user-content-change-log", "old-name", "Old-Name"} {
		if !a[want] {
			t.Errorf("anchor %q missing from %v", want, a)
		}
	}
	for _, c := range []struct {
		u, f string
		ok   bool
	}{
		{"https://otelbin.io/", "config=abc", false},
		{"https://docs.google.com/document/d/x", "heading=h.abc", false},
		{"https://app.example.com/", "/settings", false},
		{"https://github.com/o/r", "readme", false},
		{"https://example.com/guide", "readme", true},
		{"https://example.com/guide", "install", true},
	} {
		if got := checkableFragment(c.u, c.f); got != c.ok {
			t.Errorf("checkableFragment(%s, %s) = %v, want %v", c.u, c.f, got, c.ok)
		}
	}
}

func compileList(t *testing.T, pats ...string) []*regexp.Regexp {
	t.Helper()
	var out []*regexp.Regexp
	for _, p := range pats {
		out = append(out, regexp.MustCompile(p))
	}
	return out
}

// A marker in an included file is reported once, in that file at its own
// line, not on each page that includes it.
func TestTodoInIncludeIsReportedWhereWritten(t *testing.T) {
	root := t.TempDir()
	for rel, body := range map[string]string{
		"hugo.yaml":                       "title: x\n",
		"content/_index.md":               "---\ntitle: Home\n---\n\n[Go](docs/go/) [Rust](docs/rust/)\n",
		"content/docs/_includes/intro.md": "Exporters send telemetry.\n\nTODO: describe batching.\n",
		"content/docs/go.md":              "---\ntitle: Go\n---\n\n{{% include intro.md %}}\n",
		"content/docs/rust.md":            "---\ntitle: Rust\n---\n\n{{% include intro.md %}}\n",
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
	var todos []finding.Finding
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		if f.Rule == "content-todo" {
			todos = append(todos, f)
		}
	}
	if len(todos) != 1 || todos[0].File != "content/docs/_includes/intro.md" || todos[0].Line != 3 {
		t.Errorf("content-todo: %+v, want one, at content/docs/_includes/intro.md:3", todos)
	}
}

// A marker is reported on the line it is written on, not the first line of
// its paragraph, so the excerpt shows it (Jaeger's Cassandra page: the
// paragraph starts with a shortcode).
func TestTodoLineInParagraph(t *testing.T) {
	dir := writeSite(t, map[string]string{
		"hugo.yaml":         "title: Lumen\n",
		"content/_index.md": "---\ntitle: Home\n---\n\n[Storage](storage/)\n",
		"content/storage.md": "---\ntitle: Storage\n---\n\n{{< danger >}}\nTODO update examples to use config properties.\n{{< /danger >}}\n\n" +
			"The first line of a paragraph,\nand a second line with FIXME in it.\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		if f.Rule == "content-todo" {
			got = append(got, fmt.Sprintf("%d %s", f.Line, f.Excerpt))
		}
	}
	want := "6 TODO update examples to use config properties.|10 and a second line with FIXME in it."
	if strings.Join(got, "|") != want {
		t.Errorf("content-todo: %q\nwant %q", strings.Join(got, "|"), want)
	}
}
