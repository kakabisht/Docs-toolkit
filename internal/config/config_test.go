package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepoDocsDefaultAndOff(t *testing.T) {
	if d := Default().Check.RepoDocs; len(d) != 3 {
		t.Fatalf("default repo_docs: %v", d)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "docsbot.yml")
	os.WriteFile(p, []byte("check:\n  repo_docs: []\nversions:\n  folders: [docs/v2/*]\n  current: [_dev, \"2.23\"]\n  latest:\n    - {name: lumen, version: 2.23.0}\nlinks:\n  redirects: [\"/docs/latest/* /docs/2.23/:splat 302\"]\n"), 0o644)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Check.RepoDocs) != 0 {
		t.Errorf("repo_docs: [] keeps %v", cfg.Check.RepoDocs)
	}
	if len(cfg.Versions.Folders) != 1 || cfg.Versions.Current[1] != "2.23" || cfg.Versions.Latest[0].Version != "2.23.0" || len(cfg.Links.Redirects) != 1 {
		t.Errorf("versions and redirects: %+v %+v", cfg.Versions, cfg.Links.Redirects)
	}
}
