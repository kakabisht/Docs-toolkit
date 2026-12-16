package mcpctx

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/pages"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const install = `---
title: Install
---

## Requirements

A Linux or macOS machine.

## Download

Get the [archive](https://example.com/tool.tar.gz).
`

// pageSession serves PageTools over an in-memory transport. The fake check
// reports a broken link for "](missing.md)", a warning for "TODO", and, on
// another page that links to #download, a broken anchor when the heading is
// gone; it always reports a warning on that other page.
func pageSession(t *testing.T, propose bool) (*mcp.ClientSession, string) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "docs"), 0o755)
	os.WriteFile(filepath.Join(root, "docs/install.md"), []byte(install), 0o644)
	os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=1\n"), 0o644)
	pt := &PageTools{Root: root, Pages: map[string]bool{"docs/install.md": true}}
	pt.Check = func(_ context.Context, file string, content []byte) ([]finding.Finding, error) {
		fs := []finding.Finding{{Rule: "content-todo", Severity: finding.Warning, File: "docs/other.md", Line: 3, Message: "TODO left in text"}}
		if !strings.Contains(string(content), "## Download") {
			fs = append(fs, finding.Finding{Rule: "link-missing-anchor", Severity: finding.Error, File: "docs/other.md", Line: 5, Message: "install.md#download: no such anchor"})
		}
		if strings.Contains(string(content), "](missing.md)") {
			fs = append(fs, finding.Finding{Rule: "link-missing-file", Severity: finding.Error, File: file, Line: 1, Message: "missing.md does not exist"})
		}
		if strings.Contains(string(content), "TODO") {
			fs = append(fs, finding.Finding{Rule: "content-todo", Severity: finding.Warning, File: file, Line: 1, Message: "TODO left in text"})
		}
		return fs, nil
	}
	if propose {
		pt.Store = &pages.Store{Root: root}
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewServerWith(nil, "test", "v0", pt).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, root
}

func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String(), res.IsError
}

func TestPageToolsReadOnly(t *testing.T) {
	cs, _ := pageSession(t, false)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
		if tl.Name != "search_docs" && tl.Name != "get_passage" && !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s is not read-only", tl.Name)
		}
	}
	if got := strings.Join(names, ","); strings.Contains(got, "propose_edit") || !strings.Contains(got, "outline") || !strings.Contains(got, "check_page") {
		t.Fatalf("tools without --propose: %s", got)
	}
	out, isErr := call(t, cs, "outline", map[string]any{"file": "./docs/install.md"})
	for _, want := range []string{"file: docs/install.md\nrev: ", "blocks: 5", "b1 frontmatter L1-3 h=", "front matter: title: Install", "b2 heading2 L5 h=", "## Requirements"} {
		if isErr || !strings.Contains(out, want) {
			t.Errorf("outline lacks %q:\n%s", want, out)
		}
	}
	out, _ = call(t, cs, "read_block", map[string]any{"file": "docs/install.md", "blocks": []string{"b3"}})
	if !strings.Contains(out, "b3 paragraph L7 h=") || !strings.Contains(out, "\nA Linux or macOS machine.\n") {
		t.Errorf("read_block:\n%s", out)
	}
	if out, isErr := call(t, cs, "outline", map[string]any{"file": ".env"}); !isErr || !strings.Contains(out, "refused: not_a_page") {
		t.Errorf("opened a file that is not a page: %v %s", isErr, out)
	}
	if out, isErr := call(t, cs, "read_block", map[string]any{"file": "docs/../.env"}); !isErr || strings.Contains(out, "SECRET") {
		t.Errorf("path traversal: %s", out)
	}
	if out, _ := call(t, cs, "check_page", map[string]any{"file": "docs/install.md"}); !strings.Contains(out, "none") || strings.Contains(out, "other.md") {
		t.Errorf("check_page:\n%s", out)
	}
	if out, _ := call(t, cs, "guide", map[string]any{"topic": "edits"}); !strings.Contains(out, `"op":"replace","block":"b4"`) {
		t.Errorf("guide edits:\n%s", out)
	}
}

var revRe = regexp.MustCompile(`rev: ([0-9a-f]{12})`)
var hashRe = regexp.MustCompile(`b3 paragraph L7 h=([0-9a-f]{8})`)

func TestProposeEdit(t *testing.T) {
	cs, root := pageSession(t, true)
	outline, _ := call(t, cs, "outline", map[string]any{"file": "docs/install.md"})
	rev, hash := revRe.FindStringSubmatch(outline)[1], hashRe.FindStringSubmatch(outline)[1]
	propose := func(ops ...map[string]any) (string, bool) {
		return call(t, cs, "propose_edit", map[string]any{"file": "docs/install.md", "rev": rev, "summary": "Name the supported systems", "ops": ops})
	}

	out, isErr := propose(map[string]any{"op": "replace", "block": "b3", "if_hash": hash, "text": "Linux (glibc 2.31+) or macOS 13+. TODO: Windows."})
	if isErr {
		t.Fatalf("propose: %s", out)
	}
	for _, want := range []string{"proposal 0001 saved for docs/install.md (not applied)", "patch: .docsbot/proposals/0001.patch", "docsbot proposals apply 0001", "- docs/install.md:1 warning content-todo", "-A Linux or macOS machine.\n+Linux (glibc 2.31+) or macOS 13+. TODO: Windows.\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("result lacks %q:\n%s", want, out)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(root, "docs/install.md")); string(b) != install {
		t.Fatal("propose_edit changed the page")
	}
	p, err := (&pages.Store{Root: root}).Load("0001")
	if err != nil || p.BaseRev != rev || p.Summary != "Name the supported systems" || len(p.Findings) != 1 {
		t.Fatalf("stored proposal: %+v %v", p, err)
	}

	refusals := []struct {
		name string
		ops  []map[string]any
		rev  string
		code string
	}{
		{"new error", []map[string]any{{"op": "insert", "block": "b5", "text": "See [missing](missing.md)."}}, rev, "new_errors"},
		{"breaks another page", []map[string]any{{"op": "replace", "find": "## Download", "text": "## Get it"}}, rev, "docs/other.md:5 error link-missing-anchor"},
		{"guard", []map[string]any{{"op": "delete", "block": "b3", "if_hash": "00000000"}}, rev, "guard_mismatch"},
		{"stale", []map[string]any{{"op": "delete", "block": "b3", "if_hash": hash}}, "aaaaaaaaaaaa", "stale_rev"},
	}
	for _, r := range refusals {
		out, isErr := call(t, cs, "propose_edit", map[string]any{"file": "docs/install.md", "rev": r.rev, "summary": "x", "ops": r.ops})
		if !isErr || !strings.Contains(out, "refused: ") || !strings.Contains(out, r.code) || !strings.Contains(out, "fix: ") {
			t.Errorf("%s: %v\n%s", r.name, isErr, out)
		}
	}
	if out, isErr := call(t, cs, "propose_edit", map[string]any{"file": "docs/install.md", "rev": rev, "summary": "  ", "ops": []map[string]any{{"op": "insert", "side": "end", "text": "More."}}}); !isErr || !strings.Contains(out, "missing_summary") {
		t.Errorf("blank summary: %s", out)
	}
	if ps, _ := (&pages.Store{Root: root}).List(); len(ps) != 1 {
		t.Errorf("refused edits were saved: %d proposals", len(ps))
	}
}
