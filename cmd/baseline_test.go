package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckBaseline(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const page = "---\ntitle: Home\ndescription: The lumen docs.\n---\n\nSee [the guide](guide.md).\n"
	write("index.md", page)
	base := filepath.Join(root, "baseline.json")

	if code, out := run(t, "check", root, "--offline", "--write-baseline", base); code != ExitOK {
		t.Fatalf("write: %d %s", code, out)
	}
	// the known finding no longer fails the run, and the report says it is there
	code, out := run(t, "check", root, "--offline", "--baseline", base)
	if code != ExitOK || strings.Contains(out, "[link-missing-file]") || !strings.Contains(out, "1 finding is in the baseline") {
		t.Errorf("known only: %d\n%s", code, out)
	}
	// a new one does, on a page whose lines have moved
	write("index.md", strings.Replace(page, "See", "Welcome.\n\nSee", 1)+"\nAnd [the API](api.md).\n")
	code, out = run(t, "check", root, "--offline", "--baseline", base, "-f", "json")
	var rep struct {
		Summary  map[string]int `json:"summary"`
		Findings []struct{ Target string }
		Baseline []struct{ Target, Severity string }
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if code != ExitFindings || len(rep.Findings) != 1 || rep.Findings[0].Target != "api.md" || rep.Summary["error"] != 1 {
		t.Errorf("new finding: %d %+v", code, rep)
	}
	if len(rep.Baseline) != 1 || rep.Baseline[0].Target != "guide.md" || rep.Baseline[0].Severity != "error" {
		t.Errorf("baseline findings in json: %+v", rep.Baseline)
	}
	// a fixed one is worth dropping, but a partial run can't tell
	write("index.md", "---\ntitle: Home\ndescription: The lumen docs.\n---\n\nHello.\n")
	if _, out = run(t, "check", root, "--offline", "--baseline", base); !strings.Contains(out, "1 baseline entry wasn't found") {
		t.Errorf("fixed finding not mentioned:\n%s", out)
	}
	if _, out = run(t, "check", root, "--offline", "--baseline", base, "--only", "images"); strings.Contains(out, "wasn't found") {
		t.Errorf("a partial run calls entries fixed:\n%s", out)
	}
	// from the config, relative to it
	write("index.md", page)
	write("docsbot.yml", "check:\n  baseline: baseline.json\n")
	if code, out = run(t, "check", root, "--offline", "--config", filepath.Join(root, "docsbot.yml")); code != ExitOK {
		t.Errorf("config: %d\n%s", code, out)
	}
	// a partial run would write a partial baseline
	for _, args := range [][]string{
		{"check", root, "--write-baseline", base, "--changed-only"},
		{"check", filepath.Join(root, "index.md"), "--offline", "--write-baseline", base},
		{"check", root, "--offline", "--write-baseline", base, "--baseline", base},
		{"check", root, "--offline", "--baseline", filepath.Join(root, "none.json")},
	} {
		if code, out := run(t, args...); code != ExitError {
			t.Errorf("%v: %d %s", args[2:], code, out)
		}
	}
}
