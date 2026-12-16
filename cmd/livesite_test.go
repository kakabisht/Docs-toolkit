package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// liveSite serves a small docs site with the patterns found on a real run:
// a header link on every page that redirects, nested llms.txt indexes, a JSON
// endpoint linked like a page, changelog entries that share an H1 but not a
// <title>, a changelog index that quotes its entries, a page whose HTML is
// mostly script, and code blocks that name their language in data-language.
func liveSite(t *testing.T) string {
	t.Helper()
	entry := func(n int) string {
		return fmt.Sprintf("Release %d adds support for streaming transcripts in batch jobs, raises the upload limit for audio files, and fixes a timeout seen in long translation requests number %d.", n, n)
	}
	page := func(title, h1, main string) string {
		// no <main>: the header's links count as content, as on the site this copies
		return `<html><head><title>` + title + `</title></head><body><header><a href="/api">API</a></header><div><h1>` + h1 + `</h1>` + main + `</div></body></html>`
	}
	routes := map[string]string{
		"/":                page("Home | Site", "Home", `<p>Start with the <a href="/guide">guide</a> or the <a href="/changelog">changelog</a>.</p>`),
		"/guide":           page("Guide | Site", "Guide", `<p>Call the <a href="/_mcp/server">MCP server</a>.</p><pre data-language="python"><code>print("hi")</code></pre><pre><code class="language-bash">ls</code></pre><pre>output</pre><script>`+strings.Repeat("var x = 1;", 20000)+`</script>`),
		"/api/create":      page("Create | Site", "Create", `<p>Create a job.</p>`),
		"/api/v2/list":     page("List | Site", "List", `<p>List jobs.</p>`),
		"/changelog":       page("Change Log | Site", "Change Log", `<p><a href="/changelog/a">A</a> `+entry(1)+`</p><p><a href="/changelog/b">B</a> `+entry(2)+`</p><p><a href="/changelog/c">C</a> `+entry(3)+`</p>`),
		"/changelog/a":     page("January 1, 2026 | Site", "Change Log", `<p>`+entry(1)+`</p>`),
		"/changelog/b":     page("January 8, 2026 | Site", "Change Log", `<p>`+entry(2)+`</p>`),
		"/changelog/c":     page("January 15, 2026 | Site", "Change Log", `<p>`+entry(3)+`</p>`),
		"/_mcp/server":     `{"name": "docs", "tools": []}`,
		"/llms.txt":        "# Site\n\n- [Guide](/guide)\n- [Guide again](http://HOST/guide)\n- [Other site](https://other.example.com/x)\n- [API](/api/llms.txt)\n",
		"/api/llms.txt":    "# API\n\n- [Create](/api/create)\n- [v2](/api/v2/llms.txt)\n",
		"/api/v2/llms.txt": "# v2\n\n- [List](list)\n",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" {
			http.Redirect(w, r, "/api/create", http.StatusMovedPermanently)
			return
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, ".txt"):
			w.Header().Set("Content-Type", "text/plain")
			body = strings.ReplaceAll(body, "HOST", r.Host)
		case strings.HasPrefix(r.URL.Path, "/_mcp"):
			w.Header().Set("Content-Type", "application/json")
		default:
			w.Header().Set("Content-Type", "text/html")
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

func TestLiveSiteFixes(t *testing.T) {
	site := liveSite(t)

	// check: the header link once, titles once per group, code languages
	code, out := run(t, "check", site, "--offline", "-f", "json", "--fail-level", "off")
	var rep struct {
		Findings []struct {
			Rule, File, Message string
		} `json:"findings"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &rep) != nil {
		t.Fatalf("check: %d %s", code, out)
	}
	count := map[string]int{}
	for _, f := range rep.Findings {
		count[f.Rule]++
		if strings.Contains(f.File, "_mcp") {
			t.Errorf("JSON endpoint checked as a page: %+v", f)
		}
		switch f.Rule {
		case "link-redirect":
			if !strings.Contains(f.Message, "(on 8 of 8 pages)") {
				t.Errorf("redirect not grouped: %s", f.Message)
			}
		case "title-duplicate":
			if !strings.Contains(f.Message, `"Change Log" is used by 4 pages`) || !strings.Contains(f.Message, "<title> tags differ") {
				t.Errorf("title-duplicate: %s", f.Message)
			}
		case "code-missing-language":
			if !strings.HasSuffix(f.File, "/guide") || f.Message != "1 of 3 code blocks have no language" {
				t.Errorf("code-missing-language: %+v", f)
			}
		}
	}
	if count["link-redirect"] != 1 || count["title-duplicate"] != 1 || count["code-missing-language"] != 1 {
		t.Errorf("counts: %v", count)
	}

	// agent-ready: nested llms.txt, page size from text, code blocks counted as check counts them
	code, out = run(t, "agent-ready", "check", site, "--afdocs", "off", "-f", "json")
	var ar struct {
		Checks []struct{ ID, Status, Message string } `json:"checks"`
	}
	if json.Unmarshal([]byte(out), &ar) != nil {
		t.Fatalf("agent-ready: %d %s", code, out)
	}
	msgs := map[string]string{}
	for _, c := range ar.Checks {
		msgs[c.ID] = c.Status + ": " + c.Message
	}
	for id, want := range map[string]string{
		"llms-txt":          "(3 pages, with 2 nested llms.txt indexes, 1 links to other sites,",
		"llms-txt-coverage": "3 of 8 pages listed",
		"page-size":         "pass: 0 pages large enough",
		"code-languages":    "1 of 3 code blocks have no language tag",
	} {
		if !strings.Contains(msgs[id], want) {
			t.Errorf("%s: %q, want %q", id, msgs[id], want)
		}
	}

	// audit: no scores for what a live site can't supply; listings aren't duplication
	code, out = run(t, "audit", site, "-f", "json")
	var au struct {
		Dimensions []struct {
			ID, Summary string
			Scored      bool
			Metrics     []struct{ Name, Value string }
		} `json:"dimensions"`
	}
	if json.Unmarshal([]byte(out), &au) != nil {
		t.Fatalf("audit: %d %s", code, out)
	}
	for _, d := range au.Dimensions {
		switch d.ID {
		case "content-types", "ownership-freshness":
			if d.Scored {
				t.Errorf("%s scored on a live site: %s", d.ID, d.Summary)
			}
		case "metadata":
			if !d.Scored || !strings.Contains(d.Summary, "not scored: tags, owner") {
				t.Errorf("metadata: %s", d.Summary)
			}
		case "duplication":
			left := ""
			for _, m := range d.Metrics {
				if m.Name == "listing overlaps left out" {
					left = m.Value
				}
			}
			if !strings.HasPrefix(left, "3 ") || strings.Contains(d.Summary, "4 pages") {
				t.Errorf("duplication: %s; listing overlaps %q", d.Summary, left)
			}
		}
	}
}

// A repository without llms.txt, for a site that generates one at build time:
// with --site, agent-ready reads the one the live site serves. A site that
// answers every path with its HTML app has none.
func TestAgentReadyLiveLLMSTxt(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body string
		want                    string
	}{
		{"served", "text/plain", "# Docs\n\n- [Install](/install/)\n", "pass"},
		{"html fallback", "text/html", "<html><body>app</body></html>", "fail"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/llms.txt" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", tc.contentType)
			w.Write([]byte(tc.body))
		}))
		code, out := run(t, "agent-ready", "check", "../testdata/fixtures/graph", "--site", srv.URL, "--afdocs", "off", "-f", "json")
		srv.Close()
		if code != ExitOK {
			t.Fatalf("%s: exit %d: %s", tc.name, code, out)
		}
		var rep struct {
			Warnings []string `json:"warnings"`
			Checks   []struct{ ID, Status, Message string }
		}
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for _, c := range rep.Checks {
			if c.ID == "llms-txt" && c.Status != tc.want {
				t.Errorf("%s: llms-txt %s, want %s: %s", tc.name, c.Status, tc.want, c.Message)
			}
		}
		warned := strings.Contains(strings.Join(rep.Warnings, "\n"), "the one the live site serves")
		if warned != (tc.want == "pass") {
			t.Errorf("%s: live llms.txt warning %v, want %v: %q", tc.name, warned, tc.want == "pass", rep.Warnings)
		}
	}
}

func TestLinksRelativeSetting(t *testing.T) {
	cfg := t.TempDir() + "/docsbot.yml"
	for value, want := range map[string]int{"url": ExitOK, "sideways": ExitError} {
		if err := os.WriteFile(cfg, []byte("links:\n  relative: "+value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, out := run(t, "check", "../testdata/fixtures/clean", "--offline", "--config", cfg); code != want {
			t.Errorf("links.relative %s: exit %d, want %d: %s", value, code, want, out)
		}
	}
}
