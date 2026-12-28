package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

// A run that stopped at the page limit says so: a partial result must not
// read as a complete one.
func TestPageLimitIsReported(t *testing.T) {
	const note = "Stopped at the page limit (2)"
	dir := "../testdata/fixtures/clean"
	_, out := run(t, "check", dir, "--offline", "--max-pages", "2", "--fail-level", "off")
	if !strings.Contains(out, note) {
		t.Errorf("check says nothing about the limit:\n%s", out)
	}
	_, out = run(t, "check", dir, "--offline", "--max-pages", "2", "--fail-level", "off", "-f", "json")
	var rep struct {
		Run struct {
			Truncated int `json:"truncated_at"`
		} `json:"run"`
	}
	if json.Unmarshal([]byte(out), &rep) != nil || rep.Run.Truncated != 2 {
		t.Errorf("check json: truncated_at %d", rep.Run.Truncated)
	}
	_, out = run(t, "audit", dir, "--max-pages", "2", "-f", "json")
	var au struct {
		Truncated int      `json:"truncated_at"`
		Notes     []string `json:"notes"`
	}
	if json.Unmarshal([]byte(out), &au) != nil || au.Truncated != 2 || !strings.Contains(strings.Join(au.Notes, "\n"), note) {
		t.Errorf("audit: truncated_at %d, notes %q", au.Truncated, au.Notes)
	}
	if _, out = run(t, "check", dir, "--offline", "--fail-level", "off"); strings.Contains(out, "page limit") {
		t.Errorf("a full run mentions the limit:\n%s", out)
	}
}
