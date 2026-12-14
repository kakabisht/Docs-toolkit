package check

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/vocab"
)

var update = flag.Bool("update", false, "rewrite golden files")

func fixture(name string) string { return filepath.Join("..", "..", "testdata", "fixtures", name) }

func runFixture(t *testing.T, dir string) []finding.Finding {
	t.Helper()
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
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
		if strings.HasPrefix(id, "link-external-") || id == "draft-unverified-claims" {
			continue // covered by TestExternal and the draft tests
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
	for _, p := range []string{"ok", "ok#present", "ok#absent", "gone", "deleted", "error", "moved", "temp", "bot", "busy", "slow"} {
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
		"ok#absent": "link-external-anchor",
		"gone":      "link-external-broken",
		"deleted":   "link-external-broken",
		"error":     "link-external-server-error",
		"moved":     "link-external-redirect",
		"bot":       "link-external-unverified",
		"busy":      "link-external-unverified",
		"slow":      "link-external-timeout",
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
