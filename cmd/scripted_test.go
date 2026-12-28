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

// scriptedSite serves testdata/fixtures/client-rendered.
func scriptedSite(t *testing.T) string {
	t.Helper()
	files := map[string]string{"/": "index.html", "/guide": "guide.html", "/docs/lumen/player": "player.html",
		"/docs/lumen/api": "shell.html", "/docs/lumen/cli": "shell.html", "/docs/lumen/sdk": "shell.html"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := files[r.URL.Path]
		if name == "" {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(filepath.Join("../testdata/fixtures/client-rendered", name))
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

func TestPagesWithoutJavaScript(t *testing.T) {
	site := scriptedSite(t)
	const note = "3 pages have no content without JavaScript; not scored"

	code, out := run(t, "check", site, "--offline", "-f", "json", "--fail-level", "off")
	var rep struct {
		Run struct {
			Pages    int      `json:"pages"`
			Scripted []string `json:"needs_javascript"`
		} `json:"run"`
		Findings []struct{ Rule, File, Message string } `json:"findings"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &rep) != nil {
		t.Fatalf("check: %d %s", code, out)
	}
	if rep.Run.Pages != 3 || len(rep.Run.Scripted) != 3 {
		t.Errorf("check: %d pages, needs JavaScript %v", rep.Run.Pages, rep.Run.Scripted)
	}
	for _, f := range rep.Findings {
		if strings.HasPrefix(f.Rule, "link-") || f.Rule == "page-orphan" || f.Rule == "title-duplicate" {
			t.Errorf("false finding: %+v", f)
		}
	}
	if _, out = run(t, "check", site, "--offline", "--fail-level", "off"); !strings.Contains(out, note+": ") {
		t.Errorf("check text has no note:\n%s", out)
	}

	code, out = run(t, "audit", site, "-f", "json")
	var au struct {
		Pages    int      `json:"pages"`
		Scripted []string `json:"needs_javascript"`
		Notes    []string `json:"notes"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &au) != nil {
		t.Fatalf("audit: %d %s", code, out)
	}
	if au.Pages != 3 || len(au.Scripted) != 3 || !strings.Contains(strings.Join(au.Notes, "\n"), note) {
		t.Errorf("audit: %d pages, %d need JavaScript, notes %q", au.Pages, len(au.Scripted), au.Notes)
	}

	// agents that don't run JavaScript get nothing from these pages, so
	// agent-ready scores that
	_, out = run(t, "agent-ready", "check", site, "--afdocs", "off", "-f", "json")
	var ar struct {
		Scripted []string `json:"needs_javascript"`
		Checks   []struct {
			ID, Status, Message string
			Score               float64
		} `json:"checks"`
	}
	if json.Unmarshal([]byte(out), &ar) != nil {
		t.Fatalf("agent-ready: %s", out)
	}
	found := false
	for _, c := range ar.Checks {
		if c.ID == "content-without-javascript" {
			found = c.Status == "fail" && c.Score == 0.5 && c.Message == "3 of 6 pages have no content without JavaScript"
			if !found {
				t.Errorf("agent-ready check: %+v", c)
			}
		}
	}
	if !found || len(ar.Scripted) != 3 {
		t.Errorf("agent-ready: check found %v, %d need JavaScript", found, len(ar.Scripted))
	}
}

// A site drawn wholly in the browser has nothing to score.
func TestEverythingScripted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>lumen</title></head><body><div id="root"></div><script src="/app.js"></script></body></html>`))
	}))
	defer srv.Close()
	if code, out := run(t, "check", srv.URL+"/", "--offline"); code != ExitError || !strings.Contains(out, "without JavaScript") {
		t.Errorf("check: %d %s", code, out)
	}
}
