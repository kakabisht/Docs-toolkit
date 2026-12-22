package check

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

// A redirect rule sends readers somewhere: when that page doesn't exist they
// land on a 404. A forced rule (!) over a page that exists hides the page.
func TestRedirectRules(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	write("docs/index.md", "# Lumen\n\n[Install](guide/install.md) [Specs](specs/index.md)\n")
	write("docs/guide/install.md", "# Install\n")
	write("docs/specs/index.md", "# Specs\n\nThe specifications for Lumen's formats.\n")
	write("docs/concepts/index.md", "---\ntitle: Concepts\nsort_rank: 2\n---\n")
	write("docs/concepts/model.md", "# Data model\n")
	write("docs/_redirects", strings.Join([]string{
		"# comments and blank lines count as lines",
		"",
		"/old-install/      /guide/install/        301",
		"/gone/             /guide/removed/        301",
		"/specs/            /specs/v2/             302!",
		"/guide/install/    /guide/configure/      301!",
		"/legacy/*          /guide/:splat          301",
		"/blog/:year/:slug  /posts/:slug           301",
		"/api/*             https://api.lumen.example.com/:splat 200",
		"/chat              https://chat.lumen.example.com 302",
		"/download          /lumen.tar.gz          302",
		"/concepts/         /concepts/model/       302!",
	}, "\n")+"\n")
	write("docs/lumen.tar.gz", "")
	write("netlify.toml", "[[redirects]]\n  from = \"/old-faq/\"\n  to = \"/faq/\"\n")
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true, StaticDirs: []string{"docs"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		if strings.HasPrefix(f.Rule, "redirect-") {
			got = append(got, f.Rule+" "+f.File+":"+strconv.Itoa(f.Line)+" "+f.Target)
		}
	}
	sort.Strings(got)
	want := []string{
		"redirect-shadows-page docs/_redirects:6 /guide/install/",
		"redirect-shadows-page docs/_redirects:5 /specs/",
		"redirect-target-missing docs/_redirects:4 /guide/removed/",
		"redirect-target-missing docs/_redirects:5 /specs/v2/",
		"redirect-target-missing docs/_redirects:6 /guide/configure/",
		"redirect-target-missing netlify.toml:2 /faq/",
	}
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
