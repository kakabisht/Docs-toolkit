package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/config"
)

// A validator command given as a path is relative to the config file, not to
// the folder docsbot runs in, and is resolved once, so the command checked is
// the one run from the repository root.
func TestValidatorCommandPath(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(repo, "bin", "validate")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir()) // somewhere else, with no bin/validate

	v, err := codeValidator(config.CodeValidatorConfig{Langs: []string{"yaml"}, Command: "./bin/validate {file}"}, repo)
	if err != nil {
		t.Fatal(err)
	}
	if v.Command[0] != script || v.Name != "validate" {
		t.Errorf("command %q named %q, want %q named validate", v.Command[0], v.Name, script)
	}
	if _, err := codeValidator(config.CodeValidatorConfig{Langs: []string{"yaml"}, Command: "./bin/missing {file}"}, repo); err == nil || !strings.Contains(err.Error(), "./bin/missing not found") {
		t.Errorf("a missing command: %v", err)
	}
	v, err = codeValidator(config.CodeValidatorConfig{Langs: []string{"yaml"}, Command: "sh -c true"}, repo)
	if err != nil || !filepath.IsAbs(v.Command[0]) || v.Name != "sh" {
		t.Errorf("a command on PATH: %q named %q, %v", v.Command, v.Name, err)
	}
}
