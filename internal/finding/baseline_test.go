package finding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBaselineSplit(t *testing.T) {
	link := func(line int, target string) Finding {
		return Finding{Rule: "link-missing-file", Severity: Error, File: "docs/a.md", Line: line, Target: target, Message: "m", Excerpt: "See it."}
	}
	head := func(line int, text string) Finding {
		return Finding{Rule: "heading-skipped-level", Severity: Warning, File: "docs/a.md", Line: line, Message: "m", Excerpt: text}
	}
	tracked := link(9, "tracked.md")
	tracked.Scope = ScopeOut
	b := NewBaseline([]Finding{link(3, "x.md"), link(5, "x.md"), link(7, "fixed.md"), head(8, "### Limits"), tracked})
	path := filepath.Join(t.TempDir(), "baseline.json")
	if err := b.Write(path); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "tracked.md") || strings.Contains(string(raw), `"line"`) {
		t.Errorf("the baseline has a finding tracked elsewhere, or a line number:\n%s", raw)
	}
	b, err := LoadBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	// the page moved down 10 lines, one link was fixed, and a third copy of
	// a known link, another link and another heading were added
	fresh, known, missing := b.Split([]Finding{link(13, "x.md"), link(15, "x.md"), link(16, "x.md"), link(17, "new.md"), head(18, "### Limits"), head(19, "### Quotas"), tracked})
	var got []string
	for _, f := range fresh {
		got = append(got, f.Target+f.Excerpt[:3])
	}
	if strings.Join(got, " ") != "x.mdSee new.mdSee ### tracked.mdSee" || len(known) != 3 || known[0].Severity != Error {
		t.Errorf("new %v, known %+v", got, known)
	}
	if len(missing) != 1 || missing[0].Target != "fixed.md" {
		t.Errorf("missing: %+v", missing)
	}
}

func TestBaselineFiles(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "index.md")
	os.WriteFile(page, []byte("# lumen\n"), 0o644)
	b := NewBaseline(nil)
	if err := b.Write(page); err == nil {
		t.Error("overwrote a page with a baseline")
	}
	if raw, _ := os.ReadFile(page); string(raw) != "# lumen\n" {
		t.Errorf("page changed: %q", raw)
	}
	other := filepath.Join(dir, "package.json")
	os.WriteFile(other, []byte(`{"name": "lumen", "version": "1"}`), 0o644)
	if err := b.Write(other); err == nil {
		t.Error("overwrote another JSON file")
	}
	ok := filepath.Join(dir, "b.json")
	for range 2 { // a baseline can be written again
		if err := b.Write(ok); err != nil {
			t.Error(err)
		}
	}
	if _, err := LoadBaseline(filepath.Join(dir, "none.json")); err == nil || !strings.Contains(err.Error(), "--write-baseline") {
		t.Errorf("a missing baseline: %v", err)
	}
}
