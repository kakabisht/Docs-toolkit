package check

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
)

// Files at the repository root such as CONTRIBUTING.md describe the
// repository, as GitHub shows it: links resolve from their folder, a link to
// a folder is fine, and paths in inline code name files that must exist.
// Lumen's theme folder moved, as Jaeger's themes/jaeger-docs did.
func TestRepoDocs(t *testing.T) {
	files := map[string]string{
		"hugo.yaml":                        "title: Lumen\n",
		"content/_index.md":                "# Lumen\n",
		"layouts/index.redirects":          "/old /new\n",
		"assets/css/site.css":              "body{}\n",
		"tests/run.sh":                     "#!/bin/sh\n",
		"themes/docsy-overrides/head.html": "<head></head>\n",
		"testdata/site/index.md":           "# Test site\n",
		"CONTRIBUTING.md": "# Contributing\n\n" +
			"Styles are in [assets](themes/lumen-docs/assets). Tests are in [tests](tests/), [this file](./CONTRIBUTING.md).\n" + // 3
			"Add a redirect to `themes/lumen-docs/layouts/index.redirects` for each new page.\n" + // 4
			"The rules are in `layouts/index.redirects`; run `scripts/build.sh --fast` or `npm run build`, see `assets/css/`.\n" + // 5
			"See [the steps](#contributing) and [nothing](#nope).\n", // 6
		"AGENTS.md": "# Agents\n\n- `themes/lumen-docs/` - Hugo theme customizations\n- `themes/docsy-overrides/` - overrides\n" +
			// docsbot doesn't read folders named site, but they exist
			"- `testdata/site` is checked in CI, see [the site](testdata/site/index.md).\n" +
			// relative to some other folder, so not checked
			"- Pages link to `../lumen.example.yml` and `content/../missing.md`.\n" +
			// a link whose text is its path is reported once, as a link
			"- Partials are in [`themes/lumen-docs/partials`](themes/lumen-docs/partials).\n",
	}
	dir := writeSite(t, files)
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	hints := map[string]string{}
	for _, f := range Run(context.Background(), s, Options{Offline: true, RepoDocs: []string{"README.md", "CONTRIBUTING.md", "AGENTS.md"}}) {
		k := fmt.Sprintf("%s:%d %s %s", f.File, f.Line, f.Rule, f.Target)
		got = append(got, k)
		hints[k] = f.Hint
	}
	sort.Strings(got)
	want := []string{
		"AGENTS.md:3 path-missing themes/lumen-docs",
		"AGENTS.md:7 link-missing-file themes/lumen-docs/partials",
		"CONTRIBUTING.md:3 link-missing-file themes/lumen-docs/assets",
		"CONTRIBUTING.md:4 path-missing themes/lumen-docs/layouts/index.redirects",
		"CONTRIBUTING.md:6 link-missing-anchor #nope",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if h := hints["CONTRIBUTING.md:4 path-missing themes/lumen-docs/layouts/index.redirects"]; !strings.Contains(h, "layouts/index.redirects") {
		t.Errorf("the hint doesn't name the file's new place: %q", h)
	}
	// repo_docs: [] turns it off
	if fs := Run(context.Background(), s, Options{Offline: true}); len(fs) != 0 {
		t.Errorf("findings with no repo docs: %+v", fs)
	}
}

// Fetching README.md's external links would send requests from runs that
// sent none before, so they aren't fetched.
func TestRepoDocsDontFetch(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	dir := writeSite(t, map[string]string{
		"content/_index.md": "# Lumen\n",
		"README.md":         "# Lumen docs\n\nSee [the issue tracker](" + srv.URL + "/issues).\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	client := fetch.New(fetch.Options{Timeout: 300 * time.Millisecond, Retries: 1, Backoff: 10 * time.Millisecond})
	fs := Run(context.Background(), s, Options{Client: client, CheckLocalhost: true, RepoDocs: []string{"README.md"}})
	if n := hits.Load(); n != 0 || len(fs) != 0 {
		t.Errorf("%d requests, findings %+v", n, fs)
	}
}
