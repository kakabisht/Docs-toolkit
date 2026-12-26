package readiness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

func site(sections map[string]int) *crawl.Site {
	s := &crawl.Site{Mode: crawl.Live}
	s.Pages = append(s.Pages, &model.Page{Key: "docs.example.test/", URL: "https://docs.example.test/", Source: "llms.txt", Status: 200})
	for sec, n := range sections {
		for i := 0; i < n; i++ {
			k := fmt.Sprintf("docs.example.test/%s/p%03d", sec, i)
			s.Pages = append(s.Pages, &model.Page{Key: k, URL: "https://" + k, Source: "sitemap", Status: 200})
		}
	}
	return s
}

func TestSampleIsStratifiedAndStable(t *testing.T) {
	s := site(map[string]int{"guide": 60, "reference": 30, "blog": 10})
	a := SamplePages(s, 20, 2000)
	b := SamplePages(s, 20, 2000)
	if fmt.Sprint(a.URLs) != fmt.Sprint(b.URLs) {
		t.Fatal("sample differs between runs")
	}
	if a.Size != 20 || a.Discovered != 101 || a.Mode != Indicative {
		t.Errorf("size %d discovered %d mode %s", a.Size, a.Discovered, a.Mode)
	}
	if a.URLs[0] != "https://docs.example.test/" {
		t.Errorf("entry page not sampled first: %v", a.URLs[:2])
	}
	if a.Sections["guide"] < a.Sections["reference"] || a.Sections["reference"] < a.Sections["blog"] || a.Sections["blog"] < 1 {
		t.Errorf("not proportional: %v", a.Sections)
	}
	if len(a.Warnings) == 0 {
		t.Error("a sample under 30 pages should warn")
	}
	all := SamplePages(s, 0, 2000)
	if all.Mode != Audit || all.Size != 101 {
		t.Errorf("full run: mode %s size %d", all.Mode, all.Size)
	}
	if trunc := SamplePages(s, 0, 101); trunc.Mode != Indicative || !trunc.Truncated {
		t.Errorf("hitting the page limit should be indicative: %+v", trunc.Mode)
	}
}

func loadAfdocs(t *testing.T, path string) *AfdocsResult {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r AfdocsResult
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return &r
}

func TestCappedScoreIsNotHeadlined(t *testing.T) {
	af := loadAfdocs(t, filepath.Join("..", "..", "testdata", "fixtures", "agent-ready", "capped.json"))
	r := Combine("x", nil, af, "", 1)
	if r.Capped == nil || r.Capped.Cap != 59 || r.Capped.CheckID != "llms-txt-exists" {
		t.Fatalf("capped = %+v", r.Capped)
	}
	// 75 earned of 100 possible; the not-applicable check is left out
	if *r.AfdocsScore != 75 || r.Capped.Raw != 75 || r.Score != 75 {
		t.Errorf("afdocs %d raw %d score %d, want 75", *r.AfdocsScore, r.Capped.Raw, r.Score)
	}
}

func TestPreviewDropsHostChecks(t *testing.T) {
	var af AfdocsResult
	b, _ := os.ReadFile("../../testdata/fixtures/agent-ready/capped.json")
	if err := json.Unmarshal(b, &af); err != nil {
		t.Fatal(err)
	}
	left := af.Preview()
	if len(left) == 0 {
		t.Fatal("no host checks left out")
	}
	for _, r := range af.Results {
		if !RepoChecks[r.ID] && r.Status != "skip" {
			t.Errorf("%s still %s", r.ID, r.Status)
		}
	}
	if af.Scoring.Cap == nil || af.Scoring.Cap.CheckID != "llms-txt-exists" {
		t.Error("a cap from a repository check must stay")
	}
}

// Many one-page sections must not crowd out the big ones.
func TestSampleSizeBeforeSmallSections(t *testing.T) {
	secs := map[string]int{"voice-agents": 176, "api-reference": 300, "changelog": 76}
	for i := 0; i < 17; i++ {
		secs[fmt.Sprintf("creative-%02d", i)] = 1
	}
	sm := SamplePages(site(secs), 50, 2000)
	small := 0
	for i := 0; i < 17; i++ {
		small += sm.Sections[fmt.Sprintf("creative-%02d", i)]
	}
	if sm.Size != 50 || sm.Sections["api-reference"] < 25 || sm.Sections["voice-agents"] < 15 || sm.Sections["changelog"] < 6 || small > 5 {
		t.Errorf("size %d, sections %v (one-page sections %d)", sm.Size, sm.Sections, small)
	}
}

func TestReconcileDropsContradictedDiagnostic(t *testing.T) {
	var af AfdocsResult
	if err := json.Unmarshal([]byte(`{"results":[{"id":"llms-txt-directive-html","status":"warn","message":"llms.txt directive found in HTML of 49 of 50 pages (1 missing)"}],
		"scoring":{"overall":98,"diagnostics":[
			{"id":"markdown-partially-discoverable","severity":"warning","message":"Your site serves markdown and supports content negotiation, but has no agent-facing directive on HTML pages pointing to llms.txt."},
			{"id":"dynamic-content-rendered-statically","severity":"warning","message":"6 generated pages"}]}}`), &af); err != nil {
		t.Fatal(err)
	}
	r := Combine("x", nil, &af, "", 1)
	if len(af.Scoring.Diagnostics) != 1 || af.Scoring.Diagnostics[0].ID != "dynamic-content-rendered-statically" {
		t.Errorf("diagnostics: %+v", af.Scoring.Diagnostics)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "found one on 49 of 50 pages") {
		t.Errorf("warnings: %v", r.Warnings)
	}
	af.Results[0].Message = "llms.txt directive found in HTML of 3 of 50 pages (47 missing)"
	af.Scoring.Diagnostics = append(af.Scoring.Diagnostics, af.Scoring.Diagnostics[0])
	af.Scoring.Diagnostics[0].ID, af.Scoring.Diagnostics[0].Message = "markdown-partially-discoverable", "has no agent-facing directive on HTML pages"
	if notes := af.Reconcile(); notes != nil || len(af.Scoring.Diagnostics) != 2 {
		t.Errorf("dropped a diagnostic the check agrees with: %v", notes)
	}
}

// Agents are pointed at the pages search engines index: the sample leaves
// out pages marked noindex and pages of versions readers don't use now.
func TestSampleLeavesOutNoIndexAndOldVersions(t *testing.T) {
	s := site(map[string]int{"docs": 40})
	for i, p := range s.Pages {
		if i%2 == 1 {
			p.NoIndex = true
		}
	}
	sm := SamplePages(s, 0, 2000)
	if sm.Discovered != 21 || sm.Size != 21 {
		t.Errorf("noindex pages sampled: discovered %d, size %d, want 21", sm.Discovered, sm.Size)
	}
	if len(sm.Warnings) == 0 || !strings.Contains(strings.Join(sm.Warnings, " "), "20 pages") {
		t.Errorf("no warning says pages were left out: %v", sm.Warnings)
	}

	local := &crawl.Site{Mode: crawl.Local, Versions: crawl.NewVersions([]string{"docs/v2/*"}, []string{"2.23"})}
	for _, v := range []string{"2.22", "2.23"} {
		for i := 0; i < 5; i++ {
			k := fmt.Sprintf("/docs/%s/p%d", v, i)
			local.Pages = append(local.Pages, &model.Page{Key: k, Path: fmt.Sprintf("docs/v2/%s/p%d.md", v, i), Source: "local"})
		}
	}
	sm = SamplePages(local, 0, 2000)
	for _, u := range sm.URLs {
		if strings.Contains(u, "2.22") {
			t.Errorf("a page of an old version is sampled: %s", u)
		}
	}
	if sm.Size != 5 {
		t.Errorf("sample size %d, want the 5 pages of 2.23", sm.Size)
	}
}

// afdocs reads a sign-in wall served with 200 as a public page, so on a site
// with walls its authentication checks are left out, not trusted.
func TestLeaveOutAuthChecks(t *testing.T) {
	var af AfdocsResult
	if err := json.Unmarshal([]byte(`{"results": [
		{"id": "auth-gate-detection", "status": "pass", "message": "No auth gates detected"},
		{"id": "auth-alternative-access", "status": "pass", "message": "All docs pages are publicly accessible"},
		{"id": "llms-txt-exists", "status": "pass", "message": "ok"}],
		"summary": {"total": 3, "pass": 3}}`), &af); err != nil {
		t.Fatal(err)
	}
	left := af.LeaveOutAuth(4)
	if strings.Join(left, " ") != "auth-alternative-access auth-gate-detection" {
		t.Errorf("left out: %v", left)
	}
	for _, r := range af.Results {
		if strings.HasPrefix(r.ID, "auth-") && (r.Status != "skip" || r.Message != "afdocs read the sign-in page as content: docsbot found 4 pages that need sign-in") {
			t.Errorf("%s: %s %q", r.ID, r.Status, r.Message)
		}
		if r.ID == "llms-txt-exists" && r.Status != "pass" {
			t.Errorf("llms-txt-exists changed: %s", r.Status)
		}
	}
	if af.Summary.Pass != 1 || af.Summary.Skip != 2 {
		t.Errorf("summary: %+v", af.Summary)
	}
}
