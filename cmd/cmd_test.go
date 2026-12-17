package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	gf = globalFlags{}
	t.Cleanup(func() { gf = globalFlags{} }) // later tests that don't use run must not see these flags
	root := newRoot()
	var out bytes.Buffer
	tmp := filepath.Join(t.TempDir(), "out")
	root.SetArgs(append(args, "-q", "-o", tmp))
	root.SetOut(&out)
	err := root.Execute()
	b, _ := os.ReadFile(tmp)
	if err == nil {
		return ExitOK, string(b)
	}
	if ee, ok := err.(*exitError); ok {
		return ee.code, string(b)
	}
	return ExitError, err.Error()
}

const site = "../testdata/site"

func TestCheckExitCodes(t *testing.T) {
	broken := "../testdata/fixtures/broken"
	if code, out := run(t, "check", broken, "--offline"); code != ExitFindings {
		t.Errorf("check exit %d: %s", code, out)
	}
	if code, out := run(t, "check", broken, "--offline", "--fail-level", "off"); code != ExitOK {
		t.Errorf("--fail-level off exit %d: %s", code, out)
	}
	if code, out := run(t, "check", "../testdata/fixtures/clean", "--offline"); code != ExitOK {
		t.Errorf("clean exit %d: %s", code, out)
	}
	if code, out := run(t, "links", site, "--offline"); code != ExitFindings {
		t.Errorf("links exit %d: %s", code, out)
	}
	if code, _ := run(t, "check", broken, "--only", "nonsense"); code != ExitError {
		t.Errorf("bad --only exit %d", code)
	}
	code, out := run(t, "check", broken, "--offline", "-f", "json", "--fail-level", "off")
	var rep struct {
		Summary  map[string]int    `json:"summary"`
		Findings []json.RawMessage `json:"findings"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &rep) != nil || rep.Summary["error"] == 0 || len(rep.Findings) != rep.Summary["total"] {
		t.Errorf("json: %d %s", code, out)
	}
	for _, f := range []string{"github", "sarif", "junit"} {
		if code, out := run(t, "check", broken, "--offline", "-f", f); code != ExitFindings || len(out) == 0 {
			t.Errorf("%s: exit %d, %d bytes", f, code, len(out))
		}
	}
	// only warnings: fail at warning level, pass at error level
	if code, _ := run(t, "check", broken, "--offline", "--only", "structure", "--rule", "heading-empty=warning", "--rule", "include-missing=warning"); code != ExitOK {
		t.Errorf("warnings-only exit %d", code)
	}
}

func TestAuditFailUnder(t *testing.T) {
	if code, out := run(t, "agent-ready", "check", site, "--afdocs", "off", "--fail-under", "99"); code != ExitFindings {
		t.Errorf("exit %d: %s", code, out)
	}
	if code, out := run(t, "agent-ready", "check", site, "--afdocs", "off"); code != ExitOK {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestGraphBuildStatsExport(t *testing.T) {
	db := filepath.Join(t.TempDir(), "g.db")
	if code, out := run(t, "graph", "build", site, "--db", db); code != ExitOK {
		t.Fatalf("build: %d %s", code, out)
	}
	if code, out := run(t, "graph", "stats", "--db", db, "-f", "json"); code != ExitOK || !json.Valid([]byte(out)) {
		t.Errorf("stats: %d %s", code, out)
	}
	for _, f := range []string{"json", "graphml", "jsonld", "cypher", "mermaid", "dot"} {
		if code, out := run(t, "graph", "export", "--db", db, "-f", f); code != ExitOK || len(out) == 0 {
			t.Errorf("export %s: %d %s", f, code, out)
		}
	}
	if code, out := run(t, "graph", "view", "--db", db); code != ExitOK || !strings.Contains(out, "<canvas") {
		t.Errorf("view: %d", code)
	}
	if code, _ := run(t, "graph", "view", "--db", db, "-f", "mindmap"); code != ExitError {
		t.Errorf("mindmap without --root: exit %d, want %d", code, ExitError)
	}
	if code, _ := run(t, "graph", "export", "--db", db, "-f", "png"); code != ExitError {
		t.Errorf("unknown export format: exit %d", code)
	}
	if code, _ := run(t, "graph", "stats", "--db", filepath.Join(t.TempDir(), "missing.db")); code != ExitError {
		t.Errorf("missing db exit %d", code)
	}
}

func TestGraphExplainAndMindmap(t *testing.T) {
	db := filepath.Join(t.TempDir(), "g.db")
	if code, out := run(t, "graph", "build", "../testdata/fixtures/graph", "--db", db); code != ExitOK {
		t.Fatalf("build: %d %s", code, out)
	}
	code, out := run(t, "graph", "explain", "config file", "--db", db)
	if code != ExitOK || !strings.Contains(out, "docs/glossary.md:11") {
		t.Errorf("explain: %d %s", code, out)
	}
	code, out = run(t, "graph", "view", "--db", db, "--root", "lumen deploy", "-f", "mindmap")
	if code != ExitOK || !strings.HasPrefix(out, "mindmap") || !strings.Contains(out, "documented by") {
		t.Errorf("mindmap: %d %s", code, out)
	}
	if code, _ := run(t, "graph", "explain", "nothing like this", "--db", db); code != ExitError {
		t.Errorf("unknown entity: exit %d", code)
	}
}

func TestAudit(t *testing.T) {
	fx := "../testdata/fixtures/graph"
	code, out := run(t, "audit", fx, "-f", "json", "--tasks", fx+"/tasks.yaml")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"fix_first"`) {
		t.Errorf("audit json: %d %.200s", code, out)
	}
	if code, out := run(t, "audit", "structure", fx); code != ExitOK || !strings.HasPrefix(out, "# Docs audit") || strings.Contains(out, "## Findability") {
		t.Errorf("audit structure: %d %.200s", code, out)
	}
	if code, _ := run(t, "audit", fx, "--fail-under", "99"); code != ExitFindings {
		t.Errorf("fail-under: exit %d", code)
	}
	if code, _ := run(t, "audit", "architecture"); code != ExitError {
		t.Errorf("architecture: exit %d", code)
	}
}

func TestAgentReadyCappedAndSampled(t *testing.T) {
	fx, _ := filepath.Abs("../testdata/fixtures/agent-ready")
	dir := t.TempDir()
	argsOut := filepath.Join(dir, "args.txt")
	cfg := filepath.Join(dir, "docsbot.yml")
	os.WriteFile(cfg, []byte("base_url: https://docs.example.test\naudit:\n  afdocs_cmd: sh "+fx+"/fake-afdocs.sh\n"), 0o644)
	t.Setenv("AFDOCS_FIXTURE", fx+"/capped.json")
	t.Setenv("AFDOCS_ARGS_OUT", argsOut)
	code, out := run(t, "agent-ready", "check", "../testdata/fixtures/graph", "--config", cfg, "--afdocs", "on", "--sample", "5")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, out)
	}
	if !strings.Contains(out, "Blocking issue  No llms.txt found") || !strings.Contains(out, "before the cap") {
		t.Errorf("capped score should lead with the blocker:\n%s", out)
	}
	if strings.Contains(out, "59 / 100") {
		t.Errorf("capped number headlined:\n%s", out)
	}
	if !strings.Contains(out, "indicative: 5 of 8") || !strings.Contains(out, "Small sample") {
		t.Errorf("sample label or warning missing:\n%s", out)
	}
	args, _ := os.ReadFile(argsOut)
	if !strings.Contains(string(args), "--urls\nhttps://docs.example.test/") {
		t.Errorf("afdocs did not get docsbot's sample:\n%s", args)
	}
}

func TestConvert(t *testing.T) {
	src := "../testdata/fixtures/convert/src"
	if code, _ := run(t, "convert", src, "--out", src); code != ExitError {
		t.Errorf("converting into the source folder: exit %d, want %d", code, ExitError)
	}
	if code, _ := run(t, "convert", src); code != ExitError {
		t.Errorf("missing --out: exit %d, want %d", code, ExitError)
	}
	dir := t.TempDir()
	code, out := run(t, "convert", src, "--out", dir, "--check", "-f", "json")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, out)
	}
	var res struct {
		Report struct {
			Items []struct{ Action string } `json:"items"`
		} `json:"report"`
		Links []struct{ Rule string } `json:"link_findings"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Report.Items) == 0 || len(res.Links) != 1 || res.Links[0].Rule != "link-missing-anchor" {
		t.Errorf("unexpected result: %+v", res)
	}
	for _, f := range []string{"convert-report.md", "convert-report.json", "guide/install.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}

func TestDraftWriteVerifyCheck(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	tx := "../testdata/fixtures/draft/"
	code, out := run(t, "draft", "write", "Deploying lumen", "../testdata/fixtures/graph",
		"--transcript", tx+"call.vtt", "--transcript", tx+"notes.txt", "--out", dir)
	if code != ExitOK {
		t.Fatalf("write: exit %d %s", code, out)
	}
	if code, _ := run(t, "draft", "write", "Deploying lumen", "../testdata/fixtures/graph", "--out", dir); code != ExitError {
		t.Error("an existing draft was replaced without --force")
	}
	if code, _ := run(t, "draft", "write", "x", "../testdata/fixtures/graph", "--out", filepath.Join(t.TempDir(), "e"), "--provider", "openai", "--model", "m", "--endpoint", "https://api.example.test/v1"); code != ExitError {
		t.Error("a remote endpoint was allowed without --allow-remote")
	}
	md := filepath.Join(dir, "draft.md")
	b, _ := os.ReadFile(md)
	os.WriteFile(md, []byte(strings.Replace(string(b), "status: draft", "status: ready", 1)), 0o644)
	if code, out := run(t, "check", dir, "--only", "drafts"); code != ExitFindings || !strings.Contains(out, "draft-unverified-claims") {
		t.Errorf("check on a ready draft with open claims: exit %d\n%s", code, out)
	}
	var led struct{ Claims []struct{ ID string } }
	lb, _ := os.ReadFile(filepath.Join(dir, "claims.json"))
	json.Unmarshal(lb, &led)
	var ids []string
	for _, c := range led.Claims {
		ids = append(ids, c.ID)
	}
	if code, out := run(t, "draft", "verify", dir, "--claim", strings.Join(ids, ","), "--by", "Tester"); code != ExitOK {
		t.Fatalf("verify: exit %d %s", code, out)
	}
	if code, out := run(t, "check", dir, "--only", "drafts"); code != ExitOK {
		t.Errorf("check after verifying every claim: exit %d\n%s", code, out)
	}
	if code, _ := run(t, "draft", "verify", dir, "--claim", "C999"); code != ExitError {
		t.Error("an unknown claim was accepted")
	}
}

func TestAgentReadyLocalPreview(t *testing.T) {
	fx, _ := filepath.Abs("../testdata/fixtures/agent-ready")
	dir := t.TempDir()
	argsOut := filepath.Join(dir, "args.txt")
	cfg := filepath.Join(dir, "docsbot.yml")
	os.WriteFile(cfg, []byte("audit:\n  afdocs_cmd: sh "+fx+"/fake-afdocs.sh\n"), 0o644)
	t.Setenv("AFDOCS_FIXTURE", fx+"/capped.json")
	t.Setenv("AFDOCS_ARGS_OUT", argsOut)
	code, out := run(t, "agent-ready", "check", "../testdata/fixtures/graph", "--config", cfg, "-f", "json")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, out)
	}
	args, _ := os.ReadFile(argsOut)
	if !strings.Contains(string(args), "http://127.0.0.1:") {
		t.Errorf("afdocs was not pointed at the local preview:\n%s", args)
	}
	var rep struct {
		Preview    bool   `json:"preview"`
		AfdocsNote string `json:"afdocs_note"`
		Afdocs     struct {
			Results []struct{ ID, Status, Message string } `json:"results"`
		} `json:"afdocs"`
	}
	json.Unmarshal([]byte(out), &rep)
	if !rep.Preview || !strings.Contains(rep.AfdocsNote, "local preview") {
		t.Errorf("preview not reported: %+v", rep)
	}
	for _, r := range rep.Afdocs.Results {
		if r.ID == "markdown-url-support" && r.Status != "skip" {
			t.Errorf("host check counted in a local preview: %+v", r)
		}
		if r.ID == "llms-txt-exists" && r.Status != "fail" {
			t.Errorf("repo check changed: %+v", r)
		}
	}
}

func TestDraftFromRepository(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	code, out := run(t, "draft", "write", "Upgrading lumen safely", "../testdata/fixtures/draft-repo", "--out", dir, "-f", "json")
	if code != ExitOK {
		t.Fatalf("exit %d %s", code, out)
	}
	review, _ := os.ReadFile(filepath.Join(dir, "review.md"))
	if !strings.Contains(string(review), "Conflicts with the repository") {
		t.Errorf("the wrong retries default was not caught:\n%s", review)
	}
	if code, _ := run(t, "draft", "write", "x", "../testdata/fixtures/draft-repo", "--out", "../testdata/fixtures/draft-repo/docs/x"); code != ExitError {
		t.Error("a draft inside the repository's docs was allowed")
	}
}

func TestAgentGapsAndRun(t *testing.T) {
	repo := "../testdata/fixtures/agent/repo"
	code, out := run(t, "agent", "gaps", repo, "-f", "json")
	var rep struct {
		Items  int `json:"surface_items"`
		Groups []struct {
			ID     string `json:"id"`
			Target string `json:"target"`
		} `json:"groups"`
	}
	if code != ExitFindings || json.Unmarshal([]byte(out), &rep) != nil || rep.Items != 12 || len(rep.Groups) != 4 {
		t.Fatalf("agent gaps: exit %d %s", code, out)
	}
	dir := filepath.Join(t.TempDir(), "agent")
	if code, out := run(t, "agent", "run", repo, "--no-mcp", "--group", "G2", "--out", dir); code != ExitOK {
		t.Fatalf("agent run: exit %d %s", code, out)
	}
	drafted, _ := filepath.Glob(filepath.Join(dir, "g2-*"))
	if len(drafted) != 1 {
		t.Fatalf("drafts: %v", drafted)
	}
	if code, out := run(t, "agent", "eval", drafted[0]); code != ExitOK || !strings.Contains(out, "gate passed") {
		t.Errorf("agent eval: exit %d %s", code, out)
	}
	if code, _ := run(t, "agent", "approve", drafted[0], "--by", "Reviewer"); code != ExitError {
		t.Errorf("approve with unverified claims: exit %d", code)
	}
	if code, _ := run(t, "agent", "run", "https://docs.example.com"); code != ExitError {
		t.Errorf("agent run on a URL: exit %d", code)
	}
	if code, _ := run(t, "agent", "run", repo, "--judge", "--no-mcp", "--out", dir); code != ExitError {
		t.Errorf("--judge without a provider: exit %d", code)
	}
}

// TestRenamesBuild builds a rename map from component metadata and checks a
// docs folder with it, end to end.
func TestRenamesBuild(t *testing.T) {
	src := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("exporter/lumenhttpexporter/metadata.yaml", "type: lumen_http\ndeprecated_type: lumenhttp\nstatus:\n  class: exporter\n")
	write("receiver/lumenreceiver/metadata.yaml", "type: lumen\nstatus:\n  class: receiver\n")
	code, out := run(t, "renames", "build", src)
	if code != ExitOK || !strings.Contains(out, "lumenhttp: lumen_http") {
		t.Fatalf("renames build: exit %d\n%s", code, out)
	}
	if code, out := run(t, "renames", "build", t.TempDir()); code != ExitError || !strings.Contains(out, "no component metadata.yaml") {
		t.Errorf("an empty folder: exit %d %s", code, out)
	}
	if code, _ := run(t, "renames", "build", filepath.Join(src, "missing")); code != ExitError {
		t.Errorf("a missing folder: exit %d", code)
	}

	// check a docs folder with the map
	m := filepath.Join(t.TempDir(), "renames.yaml")
	if err := os.WriteFile(m, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	docs := t.TempDir()
	os.WriteFile(filepath.Join(docs, "index.md"), []byte("# Lumen\n\n```yaml\nexporters:\n  lumenhttp:\n```\n"), 0o644)
	code, rep := run(t, "check", docs, "--offline", "--only", "examples", "--renames", m, "-f", "json", "--fail-level", "off")
	if code != ExitOK || !strings.Contains(rep, `"rule": "deprecated-name"`) || !strings.Contains(rep, `"line": 5`) {
		t.Errorf("check with the map: exit %d\n%s", code, rep)
	}
}
