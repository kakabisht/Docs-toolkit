package check

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
)

// Not every redirect deserves the same advice. A specific page that now goes
// to a home page or a blog index was probably removed; a site that adds the
// reader's region, or a home page that goes to its current docs, is fine.
func TestRedirectKinds(t *testing.T) {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><body><h1>Lumen</h1></body></html>`))
	}
	mux.HandleFunc("/blog/", ok)
	mux.HandleFunc("/new-guide", ok)
	mux.HandleFunc("/in/en/blog/tracing/", ok)
	mux.HandleFunc("/docs/2026-07-28/intro", ok)
	mux.HandleFunc("/blog/how-to-deploy-lumen/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/blog/", 301) })
	mux.HandleFunc("/guides/removed", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/?home=1", 302) })
	mux.HandleFunc("/blog/tracing/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/in/en/blog/tracing/", 301) })
	mux.HandleFunc("/old-guide", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/new-guide", 301) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.URL.Query().Get("home") == "" {
			http.Redirect(w, r, "/docs/2026-07-28/intro", 301)
			return
		}
		ok(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "docs"), 0o755)
	var body strings.Builder
	body.WriteString("---\ntitle: Lumen\n---\n\n")
	for _, p := range []string{"blog/how-to-deploy-lumen/", "guides/removed", "blog/tracing/", "old-guide", ""} {
		body.WriteString("- [" + p + "](" + srv.URL + "/" + p + ")\n")
	}
	os.WriteFile(filepath.Join(dir, "docs", "index.md"), []byte(body.String()), 0o644)
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	client := fetch.New(fetch.Options{Timeout: time.Second, Retries: 1, Backoff: 10 * time.Millisecond})
	got := map[string]string{}
	for _, f := range Run(context.Background(), s, Options{Client: client, CheckLocalhost: true}) {
		got[strings.TrimPrefix(f.Target, srv.URL+"/")] = f.Rule
	}
	want := map[string]string{
		"blog/how-to-deploy-lumen/": "link-external-lost",
		"guides/removed":            "link-external-lost",
		"old-guide":                 "link-external-redirect",
	}
	for k, rule := range want {
		if got[k] != rule {
			t.Errorf("%s: %q, want %s", k, got[k], rule)
		}
	}
	for _, k := range []string{"blog/tracing/", ""} {
		if got[k] != "" {
			t.Errorf("%q: reported as %s, but the redirect is harmless", k, got[k])
		}
	}
}
