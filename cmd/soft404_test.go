package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// soft404Site serves testdata/fixtures/soft-404 the way a Next.js docs site
// did: a missing page answers 200 with the app's not-found page.
func soft404Site(t *testing.T) string {
	t.Helper()
	files := map[string]string{"/": "index.html", "/guide": "guide.html", "/errors": "errors.html", "/sitemap.xml": "sitemap.xml"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := files[r.URL.Path]
		if name == "" && strings.HasPrefix(r.URL.Path, "/docs/") && r.URL.Path != "/docs/lumen/retired" {
			name = "not-found.html"
		}
		if name == "" {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(filepath.Join("../testdata/fixtures/soft-404", name))
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/html")
		if name == "sitemap.xml" {
			w.Header().Set("Content-Type", "application/xml")
		}
		w.Write([]byte(strings.ReplaceAll(string(b), "HOST", "http://"+r.Host)))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

func TestSoft404s(t *testing.T) {
	site := soft404Site(t)
	const note = "4 URLs answered 200 with a not-found page; not scored"

	code, out := run(t, "check", site, "--offline", "-f", "json", "--fail-level", "off")
	var rep struct {
		Run struct {
			Pages int      `json:"pages"`
			Soft  []string `json:"soft_not_found"`
		} `json:"run"`
		Findings []struct{ Rule, File, Message, Target string } `json:"findings"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &rep) != nil {
		t.Fatalf("check: %d %s", code, out)
	}
	if len(rep.Run.Soft) != 4 || rep.Run.Pages != 4 { // three pages and the 404
		t.Errorf("check: %d pages, soft 404s %v", rep.Run.Pages, rep.Run.Soft)
	}
	// a link to a page that isn't there is broken, whatever the status
	var broken []string
	for _, f := range rep.Findings {
		if f.Rule == "link-missing-file" && strings.HasSuffix(f.File, "/guide") {
			broken = append(broken, strings.ReplaceAll(f.Message, strings.TrimSuffix(site, "/"), ""))
			continue
		}
		if f.Rule != "sitemap-noindex" {
			t.Errorf("false finding: %+v", f)
		}
	}
	sort.Strings(broken)
	want := []string{
		"/docs/lumen/configure answers 200 with a not-found page",
		"/docs/lumen/install answers 200 with a not-found page",
		"/docs/lumen/retired returns 404",
	}
	if strings.Join(broken, "\n") != strings.Join(want, "\n") {
		t.Errorf("broken links:\n%s\nwant:\n%s", strings.Join(broken, "\n"), strings.Join(want, "\n"))
	}
	if _, out = run(t, "check", site, "--offline", "--fail-level", "off"); !strings.Contains(out, note+": ") {
		t.Errorf("check text has no note:\n%s", out)
	}

	code, out = run(t, "audit", site, "-f", "json")
	var au struct {
		Pages int      `json:"pages"`
		Soft  []string `json:"soft_not_found"`
		Notes []string `json:"notes"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &au) != nil {
		t.Fatalf("audit: %d %s", code, out)
	}
	if au.Pages != 3 || len(au.Soft) != 4 || !strings.Contains(strings.Join(au.Notes, "\n"), note) {
		t.Errorf("audit: %d pages, %d soft 404s, notes %q", au.Pages, len(au.Soft), au.Notes)
	}

	_, out = run(t, "agent-ready", "check", site, "--afdocs", "off", "-f", "json")
	var ar struct {
		Soft     []string `json:"soft_not_found"`
		Warnings []string `json:"warnings"`
		Sample   struct {
			Discovered int `json:"discovered"`
		} `json:"sample"`
	}
	if json.Unmarshal([]byte(out), &ar) != nil {
		t.Fatalf("agent-ready: %s", out)
	}
	if ar.Sample.Discovered != 3 || len(ar.Soft) != 4 || !strings.Contains(strings.Join(ar.Warnings, "\n"), note) {
		t.Errorf("agent-ready: %d discovered, %d soft 404s, warnings %q", ar.Sample.Discovered, len(ar.Soft), ar.Warnings)
	}
}
