package crawl

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestChangedFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.md"), []byte("# A\n"), 0o644)
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "a"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(dir, "b.md"), []byte("# B\n"), 0o644)
	got, err := ChangedFiles(dir, "HEAD")
	if err != nil || len(got) != 1 || !got["b.md"] {
		t.Fatalf("changed against HEAD: %v %v", got, err)
	}
	if _, err := ChangedFiles(dir, "no-such-ref"); err == nil {
		t.Error("an unknown base was accepted")
	}
	// base comes from MCP clients: git must not read it as an option
	victim := filepath.Join(t.TempDir(), "victim")
	for _, base := range []string{"--output=" + victim, "--output=pwned"} {
		if _, err := ChangedFiles(dir, base); err == nil {
			t.Errorf("base %q was accepted", base)
		}
	}
	matches, _ := filepath.Glob(victim + "*")
	more, _ := filepath.Glob(filepath.Join(dir, "pwned*"))
	if len(matches)+len(more) > 0 {
		t.Errorf("git wrote %v %v", matches, more)
	}
}
