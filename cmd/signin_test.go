package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// signInSite serves testdata/fixtures/sign-in-wall the way a login-gated docs
// site did: product pages answer 200 with the same small sign-in page, and
// one redirects to the sign-in form.
func signInSite(t *testing.T) string {
	t.Helper()
	dir := "../testdata/fixtures/sign-in-wall"
	file := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	public := map[string]string{"/": "index.html", "/guide": "guide.html", "/tokens": "tokens.html", "/login": "login.html"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := r.URL.Path; {
		case p == "/sitemap.xml":
			w.Header().Set("Content-Type", "application/xml")
			w.Write([]byte(strings.ReplaceAll(string(file("sitemap.xml")), "HOST", "http://"+r.Host)))
		case public[p] != "":
			w.Header().Set("Content-Type", "text/html")
			w.Write(file(public[p]))
		case p == "/docs/lumen/release-notes":
			http.Redirect(w, r, "/login?next="+p, http.StatusFound)
		case strings.HasPrefix(p, "/docs/"):
			w.Header().Set("Content-Type", "text/html")
			w.Write(file("wall.html")) // 200, whatever the page
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

type gatedJSON struct{ URL, Why string }

func TestSignInWalls(t *testing.T) {
	site := signInSite(t)
	const note = "5 pages need sign-in; not scored"

	// check: the walls are named, not read, and the anchor on one isn't judged
	code, out := run(t, "check", site, "--offline", "-f", "json", "--fail-level", "off")
	var rep struct {
		Run struct {
			Pages int         `json:"pages"`
			Gated []gatedJSON `json:"need_sign_in"`
		} `json:"run"`
		Findings []struct{ Rule, File, Message string } `json:"findings"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &rep) != nil {
		t.Fatalf("check: %d %s", code, out)
	}
	if rep.Run.Pages != 3 || len(rep.Run.Gated) != 5 {
		t.Errorf("check: %d pages, %d need sign-in: %+v", rep.Run.Pages, len(rep.Run.Gated), rep.Run.Gated)
	}
	for _, g := range rep.Run.Gated {
		if strings.HasSuffix(g.URL, "/login") {
			t.Errorf("the sign-in page counted as a page that needs sign-in: %+v", g)
		}
	}
	for _, f := range rep.Findings {
		if f.Rule == "link-missing-anchor" || f.Rule == "link-missing-file" || strings.Contains(f.File, "/docs/lumen/") || strings.Contains(f.File, "/login") {
			t.Errorf("finding about a page behind the wall: %+v", f)
		}
	}
	if _, out = run(t, "check", site, "--offline", "--fail-level", "off"); !strings.Contains(out, note+": ") {
		t.Errorf("check text has no sign-in note:\n%s", out)
	}

	// audit: scores the public pages only, and says why
	code, out = run(t, "audit", site, "-f", "json")
	var au struct {
		Pages int         `json:"pages"`
		Gated []gatedJSON `json:"need_sign_in"`
		Notes []string    `json:"notes"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &au) != nil {
		t.Fatalf("audit: %d %s", code, out)
	}
	if au.Pages != 3 || len(au.Gated) != 5 || !strings.HasPrefix(strings.Join(au.Notes, "\n"), note) {
		t.Errorf("audit: %d pages, %d need sign-in, notes %q", au.Pages, len(au.Gated), au.Notes)
	}

	// agent-ready: the sample and the graph checks see the public pages only
	code, out = run(t, "agent-ready", "check", site, "--afdocs", "off", "-f", "json")
	var ar struct {
		Gated    []gatedJSON `json:"need_sign_in"`
		Warnings []string    `json:"warnings"`
		Sample   struct {
			Discovered int `json:"discovered"`
		} `json:"sample"`
	}
	if json.Unmarshal([]byte(out), &ar) != nil {
		t.Fatalf("agent-ready: %d %s", code, out)
	}
	if ar.Sample.Discovered != 3 || len(ar.Gated) != 5 || !strings.Contains(strings.Join(ar.Warnings, "\n"), note) {
		t.Errorf("agent-ready: %d discovered, %d need sign-in, warnings %q", ar.Sample.Discovered, len(ar.Gated), ar.Warnings)
	}
}

// A site where every page needs sign-in has nothing to score: say so rather
// than "no pages found".
func TestEverythingSignedIn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile("../testdata/fixtures/sign-in-wall/wall.html")
		w.Header().Set("Content-Type", "text/html")
		w.Write(b)
	}))
	defer srv.Close()
	code, out := run(t, "check", srv.URL+"/docs/", "--offline")
	if code != ExitError || !strings.Contains(out, "need sign-in") {
		t.Errorf("check: %d %s", code, out)
	}
}
