package cmd

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/mcpctx"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestProposeAndApply proposes edits over MCP with the real checks on a copy
// of the clean fixture, then reviews them with docsbot proposals.
func TestProposeAndApply(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../testdata/fixtures/clean")); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	s, err := crawl.LoadLocal(root, localOptions(cfg))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := pageTools(cfg, s, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !pt.Pages["docs/guide/install.md"] || pt.Pages["docs/img/logo.png"] {
		t.Fatalf("pages: %v", pt.Pages)
	}

	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := mcpctx.NewServerWith(nil, "docsbot", "test", pt).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call := func(tool string, args map[string]any) (string, bool) {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return res.Content[0].(*mcp.TextContent).Text, res.IsError
	}
	file := "docs/guide/install.md"
	outline, _ := call("outline", map[string]any{"file": file})
	rev := regexp.MustCompile(`rev: (\w+)`).FindStringSubmatch(outline)[1]
	propose := func(summary string, ops ...map[string]any) (string, bool) {
		return call("propose_edit", map[string]any{"file": file, "rev": rev, "summary": summary, "ops": ops})
	}

	// configure.md links to install.md#download: renaming the heading breaks it.
	out, isErr := propose("Rename Download", map[string]any{"op": "replace", "find": "## Download", "text": "## Get the tool"})
	if !isErr || !strings.Contains(out, "refused: new_errors") || !strings.Contains(out, "docs/guide/configure.md") {
		t.Errorf("heading rename that breaks configure.md: %v\n%s", isErr, out)
	}
	out, isErr = propose("Link a page that doesn't exist", map[string]any{"op": "insert", "side": "end", "text": "See [upgrading](upgrade.md)."})
	if !isErr || !strings.Contains(out, "refused: new_errors") {
		t.Errorf("broken link: %v\n%s", isErr, out)
	}
	out, isErr = propose("Name the supported versions", map[string]any{"op": "replace", "find": "A Linux or macOS machine.", "text": "Linux (glibc 2.31 or later) or macOS 13 or later."})
	if isErr || !strings.Contains(out, "proposal 0001 saved") {
		t.Fatalf("propose: %s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, file)); !strings.Contains(string(b), "A Linux or macOS machine.") {
		t.Fatal("propose_edit changed the page")
	}
	if _, isErr = propose("Add a note", map[string]any{"op": "insert", "side": "end", "text": "Questions? Open an issue."}); isErr {
		t.Fatal("second proposal refused")
	}

	if code, out := run(t, "proposals", "list", "--repo", filepath.Join(root, "docs")); code != ExitOK || !strings.Contains(out, "0001  ") || !strings.Contains(out, "Name the supported versions") || !strings.Contains(out, "0002  ") {
		t.Errorf("list: %d\n%s", code, out)
	}
	if code, out := run(t, "proposals", "show", "0001", "--repo", root); code != ExitOK || !strings.Contains(out, "-A Linux or macOS machine.\n+Linux (glibc 2.31 or later) or macOS 13 or later.\n") {
		t.Errorf("show: %d\n%s", code, out)
	}
	if code, _ := run(t, "proposals", "apply", "0001", "--repo", root); code != ExitOK {
		t.Fatalf("apply exit %d", code)
	}
	if b, _ := os.ReadFile(filepath.Join(root, file)); !strings.Contains(string(b), "macOS 13 or later") {
		t.Errorf("apply didn't write the page:\n%s", b)
	}
	// 0002 was made on the page before 0001 changed it.
	if code, out := run(t, "proposals", "list", "--repo", root); !strings.Contains(out, "0002  ") || !strings.Contains(out, "[stale") || strings.Contains(out, "0001  ") {
		t.Errorf("list after apply: %d\n%s", code, out)
	}
	if code, _ := run(t, "proposals", "apply", "0002", "--repo", root); code != ExitError {
		t.Errorf("stale apply exit %d", code)
	}
	if code, _ := run(t, "proposals", "reject", "0002", "--repo", root); code != ExitOK {
		t.Errorf("reject exit %d", code)
	}
	if code, out := run(t, "proposals", "list", "--repo", root, "-f", "json"); code != ExitOK || strings.TrimSpace(out) != "[]" {
		t.Errorf("list json: %d %s", code, out)
	}
	for _, f := range []string{"applied/0001.json", "applied/0001.patch", "rejected/0002.json"} {
		if _, err := os.Stat(filepath.Join(root, ".docsbot/proposals", f)); err != nil {
			t.Error(err)
		}
	}
}
