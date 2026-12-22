package check

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/config"
	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/renames"
	"github.com/kakabisht/Docs-toolkit/internal/vocab"
)

var update = flag.Bool("update", false, "rewrite golden files")

func fixture(name string) string { return filepath.Join("..", "..", "testdata", "fixtures", name) }

func runFixture(t *testing.T, dir string) []finding.Finding {
	t.Helper()
	lo := crawl.LocalOptions{NoGit: true}
	if _, err := os.Stat(filepath.Join(dir, "docsbot.yml")); err == nil {
		cfg, err := config.Load(filepath.Join(dir, "docsbot.yml"))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range cfg.Versions.Published {
			lo.Published = append(lo.Published, crawl.PublishedVersions{Route: p.Route, Names: p.Versions})
		}
	}
	s, err := crawl.LoadLocal(dir, lo)
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Offline: true}
	if _, err := os.Stat(filepath.Join(dir, "frontmatter.schema.yaml")); err == nil {
		if opt.Schema, err = CompileSchema(filepath.Join(dir, "frontmatter.schema.yaml")); err != nil {
			t.Fatal(err)
		}
	}
	if opt.Vocab, err = vocab.Load(filepath.Join(dir, "vocab.yaml")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "renames.yaml")); err == nil {
		if opt.Renames, err = renames.Load(filepath.Join(dir, "renames.yaml")); err != nil {
			t.Fatal(err)
		}
	}
	// the fixture's latest releases (version-outdated) and repository files
	// (path-missing)
	if _, err := os.Stat(filepath.Join(dir, "docsbot.yml")); err == nil {
		cfg, err := config.Load(filepath.Join(dir, "docsbot.yml"))
		if err != nil {
			t.Fatal(err)
		}
		opt.RepoDocs = cfg.Check.RepoDocs
		for _, p := range cfg.Versions.Latest {
			r, err := NewRelease(p.Name, p.Version, p.Oldest)
			if err != nil {
				t.Fatal(err)
			}
			opt.Releases = append(opt.Releases, r)
		}
	}
	return Run(context.Background(), s, opt)
}

// TestBrokenFixture compares findings on a docs set with one deliberate
// problem per rule against a golden file, and checks runs are identical.
func TestBrokenFixture(t *testing.T) {
	dir := fixture("broken")
	a := runFixture(t, dir)
	b := runFixture(t, dir)
	ja, _ := json.MarshalIndent(a, "", "  ")
	jb, _ := json.MarshalIndent(b, "", "  ")
	if string(ja) != string(jb) {
		t.Fatal("two runs gave different findings")
	}
	golden := filepath.Join(dir, "expected.json")
	if *update {
		os.WriteFile(golden, append(ja, '\n'), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != strings.TrimSpace(string(ja)) {
		t.Errorf("findings differ from %s (run with -update to accept):\n%s", golden, ja)
	}
	// every offline rule is exercised
	seen := map[string]bool{}
	for _, f := range a {
		seen[f.Rule] = true
	}
	for _, id := range finding.RuleIDs() {
		if strings.HasPrefix(id, "link-external-") || id == "draft-unverified-claims" || id == "code-example-invalid" || id == "link-cache-stale" || id == "markdown-copy-link-broken" || id == "sitemap-noindex" {
			continue // live rules, covered by TestExternal, the draft tests, TestCodeValidators, TestLinkCacheStale, TestLiveMarkdownCopies and TestSitemapNoIndex
		}
		if !seen[id] {
			t.Errorf("rule %s not exercised by the broken fixture", id)
		}
	}
}

func TestCleanFixture(t *testing.T) {
	if fs := runFixture(t, fixture("clean")); len(fs) != 0 {
		t.Errorf("clean fixture has findings: %+v", fs)
	}
}

func TestExternal(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><body><h2 id="present">x</h2></body></html>`))
	})
	mux.HandleFunc("/scripted", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><script src="/js/anchorli.js"></script></head><body><h2 id="spec">Spec</h2><ol><li>Item</li></ol></body></html>`))
	})
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	mux.HandleFunc("/deleted", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(410) })
	mux.HandleFunc("/error", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", 301) })
	mux.HandleFunc("/temp", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", 302) })
	mux.HandleFunc("/bot", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) })
	mux.HandleFunc("/busy", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) { time.Sleep(600 * time.Millisecond) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "docs"), 0o755)
	var body strings.Builder
	body.WriteString("---\ntitle: Links\n---\n\n")
	for _, p := range []string{"ok", "ok#present", "ok#absent", "scripted#spec-item-11", "gone", "deleted", "error", "moved", "temp", "bot", "busy", "slow"} {
		body.WriteString("- [" + p + "](" + srv.URL + "/" + p + ")\n")
	}
	body.WriteString("- [placeholder](https://example.com/docs)\n")
	os.WriteFile(filepath.Join(dir, "docs", "index.md"), []byte(body.String()), 0o644)

	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	client := fetch.New(fetch.Options{Timeout: 300 * time.Millisecond, Retries: 1, Backoff: 10 * time.Millisecond})
	fs := Run(context.Background(), s, Options{Client: client, ExternalAnchor: true, CheckLocalhost: true})
	got := map[string]string{}
	for _, f := range fs {
		got[strings.TrimPrefix(f.Target, srv.URL+"/")] = f.Rule
	}
	want := map[string]string{
		"ok#absent":             "link-external-anchor",
		"scripted#spec-item-11": "link-external-unverified",
		"gone":                  "link-external-broken",
		"deleted":               "link-external-broken",
		"error":                 "link-external-server-error",
		"moved":                 "link-external-redirect",
		"bot":                   "link-external-unverified",
		"busy":                  "link-external-unverified",
		"slow":                  "link-external-timeout",
	}
	for k, rule := range want {
		if got[k] != rule {
			t.Errorf("%s: got %q, want %q", k, got[k], rule)
		}
	}
	for _, k := range []string{"ok", "ok#present", "temp", "http://localhost:3000/x", "https://example.com/docs"} {
		if r, ok := got[k]; ok {
			t.Errorf("%s reported as %s", k, r)
		}
	}
	// offline skips them all
	if fs := Run(context.Background(), s, Options{Client: client, Offline: true}); len(fs) != 0 {
		t.Errorf("offline findings: %+v", fs)
	}
}

func TestFilterAndPolicy(t *testing.T) {
	s, err := crawl.LoadLocal(fixture("broken"), crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	fs := Run(context.Background(), s, Options{Offline: true, Filter: map[string]bool{"docs/index.md": true},
		Policy: finding.Policy{Overrides: map[string]finding.Severity{"link-empty": finding.Off}, Only: map[finding.Category]bool{finding.Links: true}}})
	if len(fs) == 0 {
		t.Fatal("no findings")
	}
	for _, f := range fs {
		if f.File != "docs/index.md" || f.Rule == "link-empty" || finding.Rules[f.Rule].Category != finding.Links {
			t.Errorf("unexpected %+v", f)
		}
	}
}

func TestSingleFile(t *testing.T) {
	s, err := crawl.LoadLocal(filepath.Join(fixture("broken"), "docs", "ref", "cli.md"), crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	fs := Run(context.Background(), s, Options{Offline: true})
	if len(fs) == 0 {
		t.Fatal("no findings for cli.md")
	}
	for _, f := range fs {
		if f.File != "docs/ref/cli.md" {
			t.Errorf("finding outside the file: %+v", f)
		}
	}
}

// TestLiveMarkdownTwins covers a live site whose llms.txt lists Markdown
// copies of pages: anchors, titles and navigation come from the rendered
// page, login-only app pages on the same host are skipped, and malformed or
// placeholder links are handled.
func TestLiveMarkdownTwins(t *testing.T) {
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(body))
		}
	}
	text := func(ct, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", ct)
			w.Write([]byte(body))
		}
	}
	nav := `<nav><a href="/docs/guide">Guide</a> <a href="/docs/hidden">Hidden</a></nav>`
	mux := http.NewServeMux()
	mux.HandleFunc("/docs/llms.txt", text("text/plain", "# Docs\n\n- [Guide](/docs/guide.md)\n- [Other](/docs/other.md)\n- [Hidden](/docs/hidden.md)\n"))
	mux.HandleFunc("/docs", page(`<html><body>`+nav+`<main><h1>Docs</h1><a href="/docs/guide">Guide</a></main></body></html>`))
	mux.HandleFunc("/docs/guide.md", text("text/markdown", "# Guide\n\n"+
		"[nested](/docs/other.md#lifecycle-non-deterministic-nature)\n\n"+
		"[gone](/docs/other.md#nope)\n\n"+
		"[settings](/organizations/~/settings)\n\n"+
		"[typo](\\https://github.com/buildkite/x)\n\n"+
		"[example](https://github.com/my-org/my-plugin.git#v1.0.0)\n"))
	mux.HandleFunc("/docs/guide", page(`<html><body>`+nav+`<main><h1>Guide</h1></main></body></html>`))
	mux.HandleFunc("/docs/other.md", text("text/markdown", "<h1 class=\"has-pills\">\n  Other\n  <span class=\"pill\">SCALAR</span>\n</h1>\n\n## Lifecycle\n\n### Non-deterministic nature\n\nText.\n"))
	mux.HandleFunc("/docs/other", page(`<html><head><meta name="description" content="About other."></head><body>`+nav+
		`<main><h1>Other</h1><h2 id="lifecycle">Lifecycle</h2><h3 id="lifecycle-non-deterministic-nature">Non-deterministic nature</h3></main></body></html>`))
	mux.HandleFunc("/docs/hidden.md", text("text/markdown", "# Hidden\n\nOnly the navigation links here.\n"))
	mux.HandleFunc("/docs/hidden", page(`<html><body>`+nav+`<main><h1>Hidden</h1></main></body></html>`))
	mux.HandleFunc("/organizations/~/settings", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := fetch.New(fetch.Options{Timeout: 2 * time.Second})
	s, err := crawl.LoadLive(context.Background(), client, srv.URL+"/docs", crawl.LiveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var other *model.Page
	var keys []string
	for _, p := range s.Pages {
		keys = append(keys, p.Key)
		if strings.HasSuffix(p.Key, "/docs/other") {
			other = p
		}
	}
	if other == nil {
		t.Fatalf("other page not crawled; pages: %v", keys)
	}
	if other.Title != "Other SCALAR" || other.Description != "About other." {
		t.Errorf("other: title %q, description %q", other.Title, other.Description)
	}
	fs := Run(context.Background(), s, Options{Client: client, CheckLocalhost: true})
	got := map[string]bool{}
	for _, f := range fs {
		got[f.Rule+" "+f.Target] = true
		if f.Rule == "page-orphan" {
			t.Errorf("orphan reported: %s", f.File)
		}
	}
	if got["link-missing-anchor /docs/other.md#lifecycle-non-deterministic-nature"] {
		t.Error("anchor present in the rendered page reported missing")
	}
	if !got["link-missing-anchor /docs/other.md#nope"] {
		t.Errorf("real missing anchor not reported: %v", got)
	}
	if !got[`link-malformed \https://github.com/buildkite/x`] {
		t.Errorf("malformed link not reported: %v", got)
	}
	for k := range got {
		if strings.Contains(k, "organizations") || strings.Contains(k, "my-org") {
			t.Errorf("reported %s", k)
		}
	}
}

// TestLinkCacheStale reports a link the project's link cache records as
// passing that fails live.
func TestLinkCacheStale(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	mux.HandleFunc("/known", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := writeSite(t, map[string]string{
		"docs/index.md": "# Links\n\n- [ok](" + srv.URL + "/ok)\n- [gone](" + srv.URL + "/gone)\n- [known](" + srv.URL + "/known)\n",
		"link-cache.jsonc": `{
  // results of the last lychee run
  "` + srv.URL + `/ok": {"result": 200, "when": "2026-12-13T05:39:45Z", "via": "lychee",},
  "` + srv.URL + `/gone": {"result": 206, "when": "2026-12-13T05:42:05Z", "via": "double-check",},
  "` + srv.URL + `/known": {"result": 404, "when": "2026-12-13T05:42:05Z",},
}`,
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.LinkCache.Len() != 3 {
		t.Fatalf("cache entries: %d", s.LinkCache.Len())
	}
	client := fetch.New(fetch.Options{Timeout: time.Second, Retries: 1, Backoff: 10 * time.Millisecond})
	var got []string
	for _, f := range Run(context.Background(), s, Options{Client: client, CheckLocalhost: true}) {
		if f.Rule == "link-cache-stale" {
			got = append(got, strings.ReplaceAll(f.Message, srv.URL, "SRV"))
		}
	}
	want := []string{"SRV/gone returns 404 live, but link-cache.jsonc records it as passing (206 on 2026-12-13)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestLiveMarkdownCopies reports links in the Markdown copies that llms.txt
// lists that don't resolve on the live site, as agents follow them.
func TestLiveMarkdownCopies(t *testing.T) {
	text := func(ct, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", ct)
			w.Write([]byte(body))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/llms.txt", text("text/plain", "# Lumen\n\n- [Install](/docs/install/index.md)\n- [Configure](/docs/configure/index.md)\n"))
	mux.HandleFunc("/docs/install/index.md", text("text/markdown", "# Install\n\nSee [configure](../configure/index.md) and [the overview](overview.md).\n\nAlso [the settings][set].\n\n[set]: ../configure.md\n"))
	mux.HandleFunc("/docs/configure/index.md", text("text/markdown", "# Configure\n"))
	mux.HandleFunc("/docs/install/{$}", text("text/html", `<html><body><main><h1>Install</h1><a href="/docs/configure/">Configure</a></main></body></html>`))
	mux.HandleFunc("/docs/configure/{$}", text("text/html", `<html><body><main><h1>Configure</h1><a href="/docs/install/">Install</a></main></body></html>`))
	mux.HandleFunc("/{$}", text("text/html", `<html><body><main><h1>Lumen</h1><a href="/docs/install/">Install</a></main></body></html>`))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := fetch.New(fetch.Options{Timeout: 2 * time.Second})
	s, err := crawl.LoadLive(context.Background(), client, srv.URL+"/", crawl.LiveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Client: client, CheckLocalhost: true}) {
		if f.Rule == "markdown-copy-link-broken" {
			got = append(got, fmt.Sprintf("%s:%d %s", strings.TrimPrefix(f.File, srv.URL), f.Line, strings.ReplaceAll(f.Message, srv.URL, "")))
		}
	}
	want := []string{
		"/docs/install/index.md:3 overview.md resolves to /docs/install/overview.md, which returns 404",
		"/docs/install/index.md:7 ../configure.md (reference-style) resolves to /docs/configure.md, which returns 404",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// TestCachedResultsAreLabelled: a finding that rests on docsbot's cache says
// so, with the date it was fetched.
func TestCachedResultsAreLabelled(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := writeSite(t, map[string]string{"docs/index.md": "# Links\n\n[gone](" + srv.URL + "/gone)\n"})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	client := fetch.New(fetch.Options{Timeout: time.Second, CacheDir: t.TempDir(), CacheTTL: time.Hour})
	msgs := func() string {
		var out []string
		var st Stats
		for _, f := range Run(context.Background(), s, Options{Client: client, CheckLocalhost: true, Stats: &st}) {
			if f.Rule == "link-external-broken" {
				out = append(out, f.Message)
			}
		}
		return fmt.Sprintf("%s | live %d cached %d", strings.Join(out, ";"), st.Live, st.Cached)
	}
	if got := msgs(); !strings.HasSuffix(got, "returns 404 | live 1 cached 0") {
		t.Errorf("first run: %s", got)
	}
	if got := msgs(); !strings.Contains(got, "returns 404 (docsbot's cache, fetched ") || !strings.HasSuffix(got, "| live 0 cached 1") {
		t.Errorf("second run: %s", got)
	}
}

// TestScopeRules puts findings on pages whose work is tracked elsewhere out
// of scope, and findings on pages a maintainer decides on in a list of their
// own, both as info.
func TestScopeRules(t *testing.T) {
	dir := writeSite(t, map[string]string{
		"docs/index.md":        "# Lumen\n\n[gone](missing.md)\n",
		"docs/obi/index.md":    "# OBI\n\n[gone](missing.md)\n\n## \n",
		"docs/acme/index.md":   "# Acme at scale\n\n[gone](missing.md)\n",
		"docs/acme/details.md": "# Acme details\n\n[gone](missing.md)\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	rules := []ScopeRule{
		{Scope: finding.ScopeOut, Pages: []string{"obi/**"}, Rules: map[string]bool{"links": true}, Reason: "tracked in #10962"},
		{Scope: finding.ScopeDecide, Pages: []string{"acme/index.md"}, Reason: "needs a maintainer's decision: describes a real organisation"},
	}
	got := map[string]string{}
	for _, f := range Run(context.Background(), s, Options{Offline: true, Scope: rules}) {
		got[f.File+" "+f.Rule] = fmt.Sprintf("%s %s %s", f.Scope, f.Severity, f.Message)
	}
	for key, want := range map[string]string{
		"docs/index.md link-missing-file":        " error Links to a page or file that does not exist: missing.md",
		"docs/obi/index.md link-missing-file":    "out info Links to a page or file that does not exist: missing.md (tracked in #10962)",
		"docs/obi/index.md heading-empty":        " error Heading has no text", // the rule is for links only
		"docs/acme/index.md link-missing-file":   "decide info Links to a page or file that does not exist: missing.md (needs a maintainer's decision: describes a real organisation)",
		"docs/acme/details.md link-missing-file": " error Links to a page or file that does not exist: missing.md",
	} {
		if got[key] != want {
			t.Errorf("%s:\n got %q\nwant %q", key, got[key], want)
		}
	}
}
