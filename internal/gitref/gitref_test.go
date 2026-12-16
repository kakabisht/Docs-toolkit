package gitref

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func repo(t *testing.T) string {
	t.Helper()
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
	return dir
}

func TestResolve(t *testing.T) {
	dir := repo(t)
	id, err := Resolve(dir, "HEAD")
	if err != nil || !commitID.MatchString(id) {
		t.Fatalf("HEAD: %q %v", id, err)
	}
	for _, ref := range []string{"", "no-such-ref", "HEAD:a.md"} {
		if id, err := Resolve(dir, ref); err == nil {
			t.Errorf("%q resolved to %s", ref, id)
		}
	}
}

// A ref such as --output=FILE made git diff write FILE.
func TestResolveRefusesOptions(t *testing.T) {
	dir := repo(t)
	abs := filepath.Join(t.TempDir(), "victim")
	for _, ref := range []string{"--output=" + abs, "--output=pwned", "-o" + abs, "--end-of-options"} {
		if id, err := Resolve(dir, ref); err == nil {
			t.Errorf("%q resolved to %s", ref, id)
		}
	}
	for _, f := range []string{abs, filepath.Join(dir, "pwned")} {
		if _, err := os.Lstat(f); err == nil {
			t.Errorf("git wrote %s", f)
		}
	}
}
