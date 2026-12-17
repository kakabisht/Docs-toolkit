package crawl

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// The hugo-docsy fixture is a site in the style of opentelemetry.io: Docsy,
// a second language with fallback mounts, pages a build step copies into
// tmp/ (one mount's folder doesn't exist yet), static mounts, Netlify and
// front matter redirects, _includes folders and a lychee configuration.
func loadDocsy(t *testing.T, opt LocalOptions) *Site {
	t.Helper()
	opt.NoGit = true
	s, err := LoadLocal("../../testdata/fixtures/hugo-docsy", opt)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pageAt(t *testing.T, s *Site, repoPath string) *model.Page {
	t.Helper()
	for _, p := range s.Pages {
		if p.RepoPath == repoPath {
			return p
		}
	}
	t.Fatalf("no page read from %s", repoPath)
	return nil
}

func TestHugoDocsyConfig(t *testing.T) {
	s := loadDocsy(t, LocalOptions{})
	if s.Generator != "hugo" || s.Content != "content/en" || !s.docsy {
		t.Fatalf("generator %q, content %q, docsy %v; want hugo, content/en, true (config/_default/hugo.yaml)", s.Generator, s.Content, s.docsy)
	}
	if s.Nav.EveryPage {
		t.Error("sidebar_menu_compact is set: the sidebar shows one branch, not the whole section")
	}
	for _, p := range s.Pages {
		if strings.HasPrefix(p.RepoPath, "content/zh/") || strings.Contains(p.RepoPath, "_includes") {
			t.Errorf("%s is another language's page or a partial, not a page of the default language", p.RepoPath)
		}
	}
}

func TestHugoMountsOutsideContentRoot(t *testing.T) {
	s := loadDocsy(t, LocalOptions{})
	if k := pageAt(t, s, "tmp/spec/trace/api.md").Key; k != "/docs/specs/otel/trace/api" {
		t.Errorf("tmp/spec/trace/api.md key = %s, want /docs/specs/otel/trace/api", k)
	}
	if k := pageAt(t, s, "tmp/spec/_index.md").Key; k != "/docs/specs/otel" {
		t.Errorf("tmp/spec/_index.md key = %s, want /docs/specs/otel", k)
	}
	if !strings.Contains(strings.Join(s.Notes, "\n"), "tmp/semconv/docs") {
		t.Errorf("notes don't name the mount whose folder is missing: %q", s.Notes)
	}
}

func TestHugoDocsyResolve(t *testing.T) {
	s := loadDocsy(t, LocalOptions{})
	agent := pageAt(t, s, "content/en/docs/collector/agent.md")
	api := pageAt(t, s, "tmp/spec/trace/api.md")
	spec := pageAt(t, s, "tmp/spec/_index.md")
	for _, c := range []struct {
		from  *model.Page
		href  string
		kind  LinkKind
		page  string // key of the page it resolves to, if any
		alias bool
	}{
		{agent, "../img/agent.svg", KindAsset, "", false},                    // relative to the page's URL, as Hugo serves it
		{agent, "/img/logos/32x32/Receivers.svg", KindAsset, "", false},      // static mount
		{agent, "/docs/old-collector/agent/", KindInternal, agent.Key, true}, // front matter redirects
		{agent, "/legacy/collector/", KindInternal, "/docs/collector", true}, // static/_redirects
		{agent, "/old-home", KindInternal, "/docs", true},                    // netlify.toml
		{agent, "/docs/specs/otel/", KindInternal, "/docs/specs/otel", false},
		{agent, "/docs/specs/semconv/http/", KindOther, "", false}, // mount folder a build step creates
		{agent, "/zh/", KindAsset, "", false},                      // another language
		{agent, "/zh/docs/collector/", KindAsset, "", false},       // its fallback mount of the English docs
		{api, "../README.md", KindInternal, "/docs/specs/otel", false},
		{api, "../../img/layers.svg", KindAsset, "", false},
		{spec, "img/layers.svg", KindAsset, "", false},
	} {
		tg := s.Resolve(c.from, c.href)
		if tg.Kind != c.kind {
			t.Errorf("%s on %s: kind %s, want %s", c.href, c.from.Key, tg.Kind, c.kind)
			continue
		}
		if c.kind == KindOther {
			continue
		}
		if !tg.Exists {
			t.Errorf("%s on %s: not found", c.href, c.from.Key)
			continue
		}
		if c.page != "" && (tg.Page == nil || tg.Page.Key != c.page) {
			t.Errorf("%s on %s: page %v, want %s", c.href, c.from.Key, tg.Page, c.page)
		}
		if tg.ViaAlias != c.alias {
			t.Errorf("%s on %s: via alias %v, want %v", c.href, c.from.Key, tg.ViaAlias, c.alias)
		}
	}
	if tg := s.Resolve(agent, "/zh/docs/nope/"); tg.Exists {
		t.Error("/zh/docs/nope/ exists in no language, but resolved")
	}
}

// Hugo sites with a Markdown output format publish page/index.md next to
// page/, and llms.txt files link to those copies. Each is the page at page/.
func TestMarkdownCopies(t *testing.T) {
	s := loadDocsy(t, LocalOptions{BaseURL: "https://docs.example.org"})
	root := &model.Page{Key: "/", Path: "llms.txt"} // how llms.txt links are resolved
	for href, want := range map[string]string{
		"https://docs.example.org/index.md":                      "/",
		"https://docs.example.org/docs/index.md":                 "/docs",
		"https://docs.example.org/docs/collector/agent/index.md": "/docs/collector/agent",
		"/docs/collector/index.md":                               "/docs/collector",
		"/docs/collector/agent.md":                               "/docs/collector/agent",
	} {
		if tg := s.Resolve(root, href); tg.Page == nil || tg.Page.Key != want {
			t.Errorf("%s: page %v, want %s", href, tg.Page, want)
		}
	}
	for _, href := range []string{"https://docs.example.org/docs/nope/index.md", "/docs/nope/index.md"} {
		if tg := s.Resolve(root, href); tg.Exists {
			t.Errorf("%s resolved to %s", href, tg.Key)
		}
	}
}

func TestHugoIncludesFromAncestorFolders(t *testing.T) {
	s := loadDocsy(t, LocalOptions{})
	for _, f := range []string{"content/en/docs/collector/agent.md", "content/en/docs/languages/go/_index.md"} {
		p := pageAt(t, s, f)
		if len(p.Includes) != 1 || p.Includes[0].Path != "content/en/docs/_includes/exporters/jaeger.md" {
			t.Errorf("%s: includes %+v, want exporters/jaeger.md found in docs/_includes", f, p.Includes)
		}
		if !p.Anchors["jaeger"] {
			t.Errorf("%s: the included heading's anchor #jaeger is missing", f)
		}
	}
}

func TestDocsySectionListsAndSidebar(t *testing.T) {
	s := loadDocsy(t, LocalOptions{})
	docs := pageAt(t, s, "content/en/docs/_index.md")
	listed := map[string]bool{}
	for _, l := range docs.Links {
		if l.Generated {
			listed[l.Href] = true
		}
	}
	for _, k := range []string{"/docs/collector", "/docs/languages/go"} {
		if !listed[k] {
			t.Errorf("the docs section's page list has no link to %s: %v", k, listed)
		}
	}
	for _, k := range []string{"/docs/hidden", "/docs/unfinished"} {
		if listed[k] {
			t.Errorf("the docs section's page list links to %s (hide_summary, or a draft)", k)
		}
	}
	if s.Nav.Contains("/docs/hidden") {
		t.Error("a toc_hide page is in the sidebar")
	}
	if home := pageAt(t, s, "content/en/_index.md"); len(home.Links) != 3 {
		t.Errorf("the home page is a landing page, not a section list: %d links", len(home.Links))
	}
}

func TestProjectLinkPolicy(t *testing.T) {
	s := loadDocsy(t, LocalOptions{})
	if s.Policy == nil {
		t.Fatal("lychee.toml and link_check_exclude_path were not read")
	}
	if src := s.Policy.SkipsPage(pageAt(t, s, "content/en/blog/2019/old.md")); src != "content/en/blog/_index.md (link_check_exclude_path)" {
		t.Errorf("2019 post: skipped by %q", src)
	}
	if src := s.Policy.SkipsPage(pageAt(t, s, "content/en/blog/2025/new.md")); src != "" {
		t.Errorf("2025 post is checked, but skipped by %q", src)
	}
	if !s.Policy.SkipsLink("https://github.com/example/admin?link-check=no") {
		t.Error("lychee exclude ?link-check=no not applied")
	}
	if p := loadDocsy(t, LocalOptions{NoProjectPolicy: true}); p.Policy != nil {
		t.Error("NoProjectPolicy still read the project's policy")
	}
	if p := loadDocsy(t, LocalOptions{NoProjectPolicy: true, SkipPages: []string{"blog/2025/**"}}); p.Policy.SkipsPage(pageAt(t, p, "content/en/blog/2025/new.md")) != "links.skip_pages" {
		t.Error("links.skip_pages not applied")
	}
}

func TestSkipOlderThan(t *testing.T) {
	rule := []AgeRule{{Glob: "blog/**", MaxAge: 365 * 24 * time.Hour, Label: "links.skip_older_than (blog/**, 365 days)"}}
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	// new.md is dated 2025-03-01
	if p := loadDocsy(t, LocalOptions{NoProjectPolicy: true, SkipOlderThan: rule, Now: day("2026-12-17")}); p.Policy.SkipsPage(pageAt(t, p, "content/en/blog/2025/new.md")) != rule[0].Label {
		t.Error("a post over a year old is checked")
	}
	if p := loadDocsy(t, LocalOptions{NoProjectPolicy: true, SkipOlderThan: rule, Now: day("2025-06-01")}); p.Policy.SkipsPage(pageAt(t, p, "content/en/blog/2025/new.md")) != "" {
		t.Error("a post three months old is skipped")
	}
	if p := loadDocsy(t, LocalOptions{NoProjectPolicy: true, SkipOlderThan: rule, Now: day("2026-12-17")}); p.Policy.SkipsPage(pageAt(t, p, "content/en/docs/_index.md")) != "" {
		t.Error("a page outside the glob is skipped")
	}
}

func TestPageDate(t *testing.T) {
	for _, v := range []any{"2025-03-01", "2025-03-01T10:00:00Z", "2025-03-01 10:00:00", time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)} {
		d, ok := PageDate(&model.Page{FrontMatter: map[string]any{"date": v}})
		if !ok || d.Format("2006-01-02") != "2025-03-01" {
			t.Errorf("%v: %v %v", v, d, ok)
		}
	}
	if _, ok := PageDate(&model.Page{FrontMatter: map[string]any{"date": "soon"}}); ok {
		t.Error("a date that isn't one was read")
	}
}

func TestPublishedLeavesOutDrafts(t *testing.T) {
	s := loadDocsy(t, LocalOptions{})
	pub := s.Published()
	if len(pub.Pages) != len(s.Pages)-1 {
		t.Fatalf("published %d of %d pages, want all but the draft", len(pub.Pages), len(s.Pages))
	}
	for _, p := range pub.Pages {
		if p.Draft {
			t.Errorf("%s is a draft", p.RepoPath)
		}
	}
	// links still resolve to the draft, so it can be told from a broken link
	if tg := pub.Resolve(pageAt(t, s, "content/en/docs/_index.md"), "/docs/unfinished/"); tg.Page == nil || !tg.Page.Draft {
		t.Error("a link to the draft no longer resolves")
	}
}

func TestLinkRewrite(t *testing.T) {
	s := loadDocsy(t, LocalOptions{Rewrites: []Rewrite{{Match: regexp.MustCompile(`^/spec/`), Replace: "/docs/specs/otel/", Pages: []string{"docs/collector/**"}}}})
	agent := pageAt(t, s, "content/en/docs/collector/agent.md")
	if tg := s.Resolve(agent, "/spec/trace/api/"); tg.Page == nil || tg.Page.Key != "/docs/specs/otel/trace/api" {
		t.Errorf("rewritten link resolved to %+v", tg)
	}
	if tg := s.Resolve(pageAt(t, s, "content/en/docs/_index.md"), "/spec/trace/api/"); tg.Exists {
		t.Error("the rewrite applied to a page outside its pages globs")
	}
}

func TestRedirectPatterns(t *testing.T) {
	for _, c := range []struct {
		from, route string
		ok          bool
		splat       string
	}{
		{"/docs/faas/*", "/docs/faas/lambda/go", true, "lambda/go"},
		{"/docs/faas/*", "/docs/faas", true, ""},
		{"/docs/faas/*", "/docs/faasx", false, ""},
		{"/blog/:year/:slug", "/blog/2024/hello", true, ""},
		{"/blog/:year/:slug", "/blog/2024", false, ""},
	} {
		vars, ok := matchSegments(routeSegments(c.from), routeSegments(c.route))
		if ok != c.ok || (ok && vars["splat"] != c.splat) {
			t.Errorf("%s against %s: %v %v, want %v splat %q", c.from, c.route, vars, ok, c.ok, c.splat)
		}
	}
}

// Hugo publishes content/ at the site root unless contentDir says otherwise:
// content/docs is a section, not the root. Other generators keep the usual
// folder detection.
func TestHugoDefaultContentDir(t *testing.T) {
	for _, tc := range []struct {
		config, content, key string
	}{
		{"hugo.yaml", "content", "/docs/start"},
		{"mkdocs.yml", "content/docs", "/start"},
	} {
		root := t.TempDir()
		for rel, body := range map[string]string{
			tc.config:               "site_name: x\n",
			"content/_index.md":     "---\ntitle: Home\n---\n",
			"content/docs/start.md": "---\ntitle: Start\n---\n",
		} {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		s, err := LoadLocal(root, LocalOptions{NoGit: true})
		if err != nil {
			t.Fatal(err)
		}
		if s.Content != tc.content {
			t.Errorf("%s: content root %q, want %q", tc.config, s.Content, tc.content)
		}
		if s.Page(tc.key) == nil {
			t.Errorf("%s: no page at %s", tc.config, tc.key)
		}
	}
}

// A project shortcode that wraps an include ({{% docs/languages/exporters/intro %}}
// calls the include partial with "exporters/intro.md") is read as that
// include when include_shortcodes names it.
func TestIncludeShortcodes(t *testing.T) {
	const f = "content/en/docs/languages/go/exporters.md"
	if p := pageAt(t, loadDocsy(t, LocalOptions{}), f); len(p.Includes) != 0 || p.Anchors["collector-setup"] {
		t.Fatalf("without include_shortcodes: includes %+v", p.Includes)
	}
	s := loadDocsy(t, LocalOptions{IncludeShortcodes: map[string]string{"docs/languages/exporters/intro": "exporters/intro.md"}})
	p := pageAt(t, s, f)
	if len(p.Includes) != 1 || p.Includes[0].Path != "content/en/docs/_includes/exporters/intro.md" {
		t.Errorf("includes %+v, want exporters/intro.md found in docs/_includes", p.Includes)
	}
	if !p.Anchors["otlp"] || !p.Anchors["collector-setup"] {
		t.Errorf("anchors from the included file are missing: %v", p.Anchors)
	}
}

func TestConditionalLines(t *testing.T) {
	src := "intro\n{{ if $name }}\nA\n{{ range .x }}\nB\n{{ end }}\n{{ end }}\nC\n{{- with $lang -}}\nD\n{{ else }}\nE\n{{ end }}\n{{ range $x }}\nF\n{{ end }}\n{{/* if not a block */}}\nG\n"
	in := conditionalLines([]byte(src))
	for line, want := range map[int]bool{1: false, 2: true, 3: true, 5: true, 7: true, 8: false, 10: true, 12: true, 13: true, 15: false, 18: false} {
		if in(line) != want {
			t.Errorf("line %d: conditional %v, want %v", line, in(line), want)
		}
	}
}

// Hugo publishes agent.md at /docs/collector/agent/: a browser resolves ../
// from there to /docs/collector/, while the file's folder's parent is /docs/.
// links.relative: url follows the browser, for sites whose link render hook
// leaves relative links alone.
func TestRelativeLinksFromPublishedPage(t *testing.T) {
	for _, tc := range []struct {
		url  bool
		want string
	}{{false, "/docs"}, {true, "/docs/collector"}} {
		s := loadDocsy(t, LocalOptions{RelativeURL: tc.url})
		p := pageAt(t, s, "content/en/docs/collector/agent.md")
		if got := s.Resolve(p, "../#setup"); got.Key != tc.want || got.Fragment != "setup" {
			t.Errorf("relative url=%v: ../#setup resolves to %s#%s, want %s#setup", tc.url, got.Key, got.Fragment, tc.want)
		}
		// a file path still resolves next to the file: ../_index.md is the
		// docs section page, not the collector one
		if got := s.Resolve(p, "lint.md"); got.Key != "/docs/collector/lint" {
			t.Errorf("relative url=%v: lint.md resolves to %s, want /docs/collector/lint", tc.url, got.Key)
		}
		if got := s.Resolve(p, "../_index.md"); got.Key != "/docs" {
			t.Errorf("relative url=%v: ../_index.md resolves to %s, want /docs", tc.url, got.Key)
		}
	}
}
