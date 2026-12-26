package finding

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func sampleRun() *Run {
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	return &Run{Tool: "docsbot", Version: "v0.5.0", Command: "docsbot check . --only links", Source: ".",
		Commit: "118de82be0000000000000000000000000000000", Pages: 12, PolicyPages: 3, Policy: []string{"lychee.toml"},
		External: 5, Live: 2, Cached: 1, NotFetched: map[string]int{"the project's link-check policy": 2},
		LinkCache: "link-cache.jsonc",
		URLs:      []URLCheck{{URL: "https://lumen.example/a", How: "live", Status: 404, FetchedAt: &at}}}
}

func TestRunLines(t *testing.T) {
	got := strings.Join(sampleRun().Lines(), "\n")
	want := "docsbot v0.5.0 at 118de82be000: docsbot check . --only links\n" +
		"12 pages read; link findings on 3 are info by the project's policy (lychee.toml)\n" +
		"5 external URLs: 2 fetched live, 1 from docsbot's cache (--no-cache fetches them again), 2 not fetched (2 the project's link-check policy); live results compared with link-cache.jsonc"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestEveryFormatCarriesTheRun(t *testing.T) {
	fs := []Finding{{Rule: "link-external-broken", Severity: Error, File: "docs/a.md", Line: 3, Message: "https://lumen.example/a returns 404", Excerpt: "See [the guide](https://lumen.example/a)."}}
	for _, f := range Formats {
		var b bytes.Buffer
		if err := Write(&b, f, Report{Findings: fs, Run: sampleRun()}); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if !strings.Contains(b.String(), "118de82be") {
			t.Errorf("%s: no commit in the report:\n%s", f, b.String())
		}
	}
	var b bytes.Buffer
	Write(&b, "json", Report{Findings: fs, Run: sampleRun()})
	var doc struct {
		Run      Run       `json:"run"`
		Findings []Finding `json:"findings"`
	}
	if err := json.Unmarshal(b.Bytes(), &doc); err != nil || len(doc.Run.URLs) != 1 || doc.Run.URLs[0].How != "live" || doc.Findings[0].Excerpt == "" {
		t.Errorf("json run: %v %+v", err, doc)
	}
	if !strings.Contains(b.String(), "[the guide](https://lumen.example/a)") {
		t.Error("the excerpt's HTML-like text is escaped")
	}
}

func TestIssueForm(t *testing.T) {
	form, err := LoadIssueForm("../../testdata/fixtures/broken")
	if err != nil || form == nil {
		t.Fatal(form, err)
	}
	if form.File != ".github/ISSUE_TEMPLATE/DOCS_UPDATE.yml" || len(form.Fields) != 3 || strings.Join(form.Labels, ",") != "docs" {
		t.Fatalf("got %+v", form)
	}
	form.Titles = map[string]string{"docs/guide/install.md": "Install Lumen"}
	fs := []Finding{
		{Rule: "link-external-broken", Severity: Error, File: "docs/guide/install.md", Line: 31, Message: "https://lumen.example/old returns 404", Hint: "Update the link to the page's new address, or remove it.", Excerpt: "[cfg]: https://lumen.example/old"},
		{Rule: "image-missing-alt", Severity: Warning, File: "docs/index.md", Line: 4, Message: "Image has no alt text"},
		{Rule: "image-missing-alt", Severity: Warning, File: "docs/guide/install.md", Line: 9, Message: "Image has no alt text"},
	}
	var b bytes.Buffer
	if err := Issue(&b, fs, sampleRun(), form); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{
		"# Issue 1 of 2: link-external-broken\n\nTitle: External URL returns 404 or 410: 1 finding\nLabels: docs\nForm: Documentation issue (.github/ISSUE_TEMPLATE/DOCS_UPDATE.yml)\n",
		"### What needs to be changed?\n\nExternal URL returns 404 or 410 (docsbot rule `link-external-broken`, 1 finding):\n\n- `docs/guide/install.md` line 31: https://lumen.example/old returns 404\n  `[cfg]: https://lumen.example/old`\n\nUpdate the link to the page's new address, or remove it.\n",
		"### Name + path of the page\n\ndocs/guide/install.md — \"Install Lumen\"\n",
		"### Additional context\n\nFound by docsbot v0.5.0 at commit 118de82be000 (rule `link-external-broken`, error). To reproduce:\n\n```sh\ndocsbot check . --only links\n```\n",
		"# Issue 2 of 2: image-missing-alt\n\nTitle: Image has no alt text: 2 findings on 2 pages\n",
		"### Name + path of the page\n\ndocs/index.md, docs/guide/install.md\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing:\n%s\n--- in ---\n%s", want, got)
		}
	}
	if strings.Contains(got, "Thanks for helping") {
		t.Error("the form's markdown block was filled in")
	}
}

func TestScopeLists(t *testing.T) {
	fs := []Finding{
		{Rule: "link-missing-file", Severity: Error, File: "docs/a.md", Line: 3, Message: "Links to a page or file that does not exist: b.md"},
		{Rule: "link-missing-file", Severity: Info, File: "blog/old.md", Line: 5, Message: "Links to a page or file that does not exist: c.md (the project's link checker skips this page: lychee.toml)", Scope: ScopeOut},
		{Rule: "deprecated-name", Severity: Info, File: "docs/acme.md", Line: 9, Message: "lumen is the old name of the lumen_grpc exporter (needs a maintainer's decision: a real organization)", Scope: ScopeDecide},
	}
	var b bytes.Buffer
	Text(&b, fs, nil)
	text := b.String()
	in, out, decide := strings.Index(text, "== In scope (1) =="), strings.Index(text, "== Out of scope by the project's policy (1) =="), strings.Index(text, "== Needs a maintainer's decision (1) ==")
	if in < 0 || out < in || decide < out || strings.Index(text, "blog/old.md") < out {
		t.Errorf("text lists:\n%s", text)
	}
	b.Reset()
	Write(&b, "json", Report{Findings: fs})
	var doc struct {
		Summary map[string]int `json:"summary"`
	}
	json.Unmarshal(b.Bytes(), &doc)
	if doc.Summary["in_scope"] != 1 || doc.Summary["out_of_scope"] != 1 || doc.Summary["needs_decision"] != 1 {
		t.Errorf("json summary: %v", doc.Summary)
	}
	b.Reset()
	Issue(&b, fs, nil, nil)
	if got := b.String(); strings.Contains(got, "blog/old.md") || strings.Contains(got, "docs/acme.md") || !strings.Contains(got, "# Issue 1 of 1: link-missing-file") ||
		!strings.Contains(got, "Left out of these issues: 1 of 3 findings out of scope by the project's policy and 1 that need a maintainer's decision") {
		t.Errorf("issue:\n%s", got)
	}
	// with nothing out of scope, the text report has no lists
	b.Reset()
	Text(&b, fs[:1], nil)
	if strings.Contains(b.String(), "==") {
		t.Errorf("lists without scope:\n%s", b.String())
	}
}

// Pages behind a sign-in wall are named in the run summary, not scored.
func TestRunLinesGated(t *testing.T) {
	r := &Run{Tool: "docsbot", Version: "v0.6.4", Source: "https://docs.example.com/", Pages: 3, Gated: []Gated{
		{URL: "https://docs.example.com/docs/lumen/api", Why: "asks the reader to sign in"},
		{URL: "https://docs.example.com/docs/lumen/cli", Why: "asks the reader to sign in"},
		{URL: "https://docs.example.com/docs/lumen/install", Why: "asks the reader to sign in"},
		{URL: "https://docs.example.com/docs/lumen/sdk", Why: "asks the reader to sign in"},
	}}
	lines := r.Lines()
	want := "4 pages need sign-in; not scored: https://docs.example.com/docs/lumen/api, https://docs.example.com/docs/lumen/cli, https://docs.example.com/docs/lumen/install and 1 more"
	if len(lines) != 3 || lines[2] != want {
		t.Errorf("got\n%s\nwant line\n%s", strings.Join(lines, "\n"), want)
	}
}
