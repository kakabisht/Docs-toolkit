package cmd

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/config"
)

// A mount with repo fetches that folder at the ref into docsbot's cache;
// the next run uses the cache, and so does --offline, which never fetches.
func TestMountFromRepo(t *testing.T) {
	tmp := t.TempDir()
	up := filepath.Join(tmp, "agent")
	os.MkdirAll(filepath.Join(up, "docs"), 0o755)
	os.WriteFile(filepath.Join(up, "docs", "install.md"), []byte("# Install\n"), 0o644)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"-c", "user.name=lumen", "-c", "user.email=lumen@example.com", "commit", "-q", "-m", "docs"}} {
		if out, err := exec.Command("git", append([]string{"-C", up}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	site := filepath.Join(tmp, "site")
	os.MkdirAll(filepath.Join(site, "docs"), 0o755)
	os.WriteFile(filepath.Join(site, "docs", "index.md"), []byte("# Lumen\n\n[Install the agent](/docs/agent/latest/install/)\n"), 0o644)
	cfg := func(cache string) {
		os.WriteFile(filepath.Join(site, "docsbot.yml"), []byte("content_dir: .\ncache_dir: "+cache+"\nmounts:\n"+
			"  - repo: file://"+up+"\n    ref: main\n    path: docs\n    route: /docs/agent/latest/\n"), 0o644)
	}
	cache := filepath.Join(tmp, "cache")
	cfg(cache)
	type report struct {
		Findings []struct{ Rule, Target string }
		Run      struct {
			Fetched []struct {
				For, Source, Commit string
				Cached              bool
			}
		}
	}
	read := func(out string) report {
		var r report
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return r
	}
	_, out := run(t, "check", site, "-f", "json", "--fail-level", "off")
	r := read(out)
	for _, f := range r.Findings {
		if strings.HasPrefix(f.Rule, "link-missing") {
			t.Errorf("%s %s: the mounted page isn't found", f.Rule, f.Target)
		}
	}
	if len(r.Run.Fetched) != 1 || r.Run.Fetched[0].Cached || len(r.Run.Fetched[0].Commit) != 40 || !strings.Contains(r.Run.Fetched[0].Source, "@main/docs") {
		t.Errorf("first run fetched: %+v", r.Run.Fetched)
	}
	_, out = run(t, "check", site, "-f", "json", "--fail-level", "off", "--offline")
	if r := read(out); len(r.Run.Fetched) != 1 || !r.Run.Fetched[0].Cached {
		t.Errorf("offline run: %+v", r.Run.Fetched)
	}
	cfg(filepath.Join(tmp, "empty-cache"))
	if code, out := run(t, "check", site, "--offline"); code != ExitError {
		t.Errorf("offline with nothing cached: exit %d: %s", code, out)
	}
	c, err := config.Load(filepath.Join(site, "docsbot.yml"))
	if err != nil {
		t.Fatal(err)
	}
	c.Offline = true
	if _, _, err := resolveRemote(context.Background(), c, nil); err == nil || !strings.Contains(err.Error(), "--offline") {
		t.Errorf("offline with nothing cached: %v", err)
	}
}
