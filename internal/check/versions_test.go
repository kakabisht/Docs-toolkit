package check

import (
	"context"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

// A site with a copy of its docs per version, in the style of the Jaeger
// docs: a problem repeated in every version is reported once, in the newest
// current version, with the other versions listed; a problem only in an old
// version is info; titles are compared within a version.
func TestVersionedFindings(t *testing.T) {
	files := map[string]string{
		"hugo.yaml":                 versionedHugo,
		"content/_index.md":         "# Lumen\n\n[Latest](/docs/2.23/) [Next](/docs/2.dev/) [Old](/docs/2.22/)\n",
		"content/docs/v2/_index.md": "---\ntitle: Versions\n---\n",
	}
	for _, v := range []string{"2.22", "2.23", "_dev"} {
		files["content/docs/v2/"+v+"/_index.md"] = "---\ntitle: Introduction\n---\n\n[Install](install/)\n"
		files["content/docs/v2/"+v+"/install.md"] = "---\ntitle: Install\n---\n\nRead [the guide](/nowhere/).\n"
	}
	files["content/docs/v2/2.22/old.md"] = "---\ntitle: Old\n---\n\nSee [this](/old-nowhere/).\n"
	files["content/docs/v2/2.22/_index.md"] += "[Old](old/)\n"
	files["content/docs/v2/2.23/setup.md"] = "---\ntitle: Install\n---\n"
	files["content/docs/v2/2.23/_index.md"] += "[Setup](setup/)\n"
	dir := writeSite(t, files)
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true, Versions: crawl.NewVersions([]string{"docs/v2/*"}, []string{"_dev", "2.23"})})
	if err != nil {
		t.Fatal(err)
	}
	fs := Run(context.Background(), s, Options{Offline: true})
	var nowhere, old, titles []finding.Finding
	for _, f := range fs {
		switch {
		case f.Target == "/nowhere/":
			nowhere = append(nowhere, f)
		case f.Target == "/old-nowhere/":
			old = append(old, f)
		case f.Rule == "title-duplicate":
			titles = append(titles, f)
		default:
			t.Errorf("unexpected finding: %s:%d %s %s", f.File, f.Line, f.Rule, f.Message)
		}
	}
	if len(nowhere) != 1 {
		t.Fatalf("the repeated broken link: %d findings, want one: %+v", len(nowhere), nowhere)
	}
	if f := nowhere[0]; !strings.Contains(f.File, "/_dev/") || f.Severity != finding.Error {
		t.Errorf("repeated link reported as %s on %s", f.Severity, f.File)
	} else if !strings.HasSuffix(f.Message, " (also in 2.23, and in 1 version that isn't current: 2.22)") {
		t.Errorf("message doesn't list the other versions: %s", f.Message)
	}
	if len(old) != 1 || old[0].Severity != finding.Info || old[0].Scope != finding.ScopeOut || !strings.Contains(old[0].Message, "version 2.22, which isn't in versions.current") {
		t.Errorf("the old version's own problem: %+v", old)
	}
	if len(titles) != 1 || !strings.Contains(titles[0].File, "/2.23/") || strings.Contains(titles[0].Message, "_dev") || strings.Contains(titles[0].Message, "2.22") {
		t.Errorf("titles are compared across versions: %+v", titles)
	}
}
