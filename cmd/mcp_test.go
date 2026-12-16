package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/mcpctx"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// repoSession serves a repository's tools over an in-memory MCP transport.
func repoSession(t *testing.T, dir string) func(tool string, args map[string]any) (string, bool) {
	t.Helper()
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := crawl.LoadLocal(dir, localOptions(cfg))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := pageTools(cfg, s, false, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := mcpctx.NewServerWith(nil, "docsbot", "test", pt).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return func(tool string, args map[string]any) (string, bool) {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return res.Content[0].(*mcp.TextContent).Text, res.IsError
	}
}

var findingLine = regexp.MustCompile(`(?m)^- (\S+):\d+ (error|warning|info) (\S+): `)

func TestMCPFindTools(t *testing.T) {
	call := repoSession(t, "../testdata/fixtures/broken")

	out, isErr := call("check", map[string]any{})
	if isErr || !regexp.MustCompile(`^\d+ findings: [1-9]\d* errors`).MatchString(out) || !strings.Contains(out, "by rule: ") {
		t.Fatalf("check:\n%s", out)
	}
	for _, m := range findingLine.FindAllStringSubmatch(out, 3) {
		if m[2] != "error" {
			t.Errorf("errors are not listed first: %s", m[0])
		}
	}

	out, _ = call("check", map[string]any{"file": "docs/ref/", "severity": "warning", "limit": 500})
	ms := findingLine.FindAllStringSubmatch(out, -1)
	if len(ms) == 0 {
		t.Fatalf("check docs/ref/:\n%s", out)
	}
	for _, m := range ms {
		if !strings.HasPrefix(m[1], "docs/ref/") || m[2] == "info" {
			t.Errorf("outside the filter: %s", m[0])
		}
	}

	out, _ = call("links", map[string]any{"limit": 500})
	ms = findingLine.FindAllStringSubmatch(out, -1)
	if len(ms) == 0 {
		t.Fatalf("links:\n%s", out)
	}
	for _, m := range ms {
		if c := finding.Rules[m[3]].Category; c != finding.Links && c != finding.Images {
			t.Errorf("links listed %s", m[0])
		}
	}
	if out, _ := call("check", map[string]any{"rule": "link-missing-anchor", "limit": 500}); strings.Count(out, " link-missing-anchor: ") != len(findingLine.FindAllString(out, -1)) {
		t.Errorf("rule filter:\n%s", out)
	}
	if out, isErr := call("check", map[string]any{"rule": "nonsense"}); !isErr || !strings.Contains(out, "refused: rule_none") {
		t.Errorf("unknown rule: %s", out)
	}
	if out, isErr := call("check", map[string]any{"severity": "loud"}); !isErr || !strings.Contains(out, "refused: bad_severity") {
		t.Errorf("bad severity: %s", out)
	}

	out, isErr = call("agent_ready", map[string]any{})
	if isErr || !regexp.MustCompile(`^score \d+ \([A-F]\), from DocsBot's graph checks; afdocs was not run`).MatchString(out) || !strings.Contains(out, "llms-txt") || !strings.Contains(out, "fixes, most points first:") || strings.Contains(out, "Node 22") {
		t.Errorf("agent_ready:\n%s", out)
	}

	// the network is opt-in for the person who starts the server
	for tool, args := range map[string]map[string]any{
		"check":       {"external": true},
		"links":       {"external": true},
		"agent_ready": {"afdocs": true},
	} {
		if out, isErr := call(tool, args); !isErr || !strings.Contains(out, "refused: network_off") || !strings.Contains(out, "--network") {
			t.Errorf("%s %v on an offline server: %s", tool, args, out)
		}
	}
}

func TestMCPGapsAndChangedFiles(t *testing.T) {
	call := repoSession(t, "../testdata/fixtures/agent/repo")
	out, isErr := call("doc_gaps", map[string]any{})
	if isErr || !strings.HasPrefix(out, "12 surface items in the code") || !strings.Contains(out, "G1  ") || strings.Contains(out, "docsbot agent run") {
		t.Errorf("doc_gaps:\n%s", out)
	}
	if out, isErr := call("doc_gaps", map[string]any{"since": "no-such-ref"}); !isErr || !strings.Contains(out, "refused: ref_none") {
		t.Errorf("doc_gaps unknown ref: %s", out)
	}

	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../testdata/fixtures/clean")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "docs"}} {
		c := exec.Command(git, args...)
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	page := filepath.Join(root, "docs/guide/configure.md")
	b, _ := os.ReadFile(page)
	os.WriteFile(page, append(b, []byte("\nSee [the upgrade guide](upgrade.md).\n")...), 0o644)
	call = repoSession(t, root)
	out, _ = call("check", map[string]any{"base": "HEAD", "limit": 500})
	ms := findingLine.FindAllStringSubmatch(out, -1)
	if len(ms) == 0 || !strings.Contains(out, "link-missing-file") {
		t.Fatalf("check base HEAD:\n%s", out)
	}
	for _, m := range ms {
		if m[1] != "docs/guide/configure.md" {
			t.Errorf("finding outside the changed file: %s", m[0])
		}
	}
	if out, isErr := call("links", map[string]any{"base": "no-such-ref"}); !isErr || !strings.Contains(out, "refused: ref_none") {
		t.Errorf("unknown base: %s", out)
	}
	// a ref git would read as an option, such as --output=FILE, is refused
	// and writes nothing
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("keep\n"), 0o644)
	for _, c := range []struct{ tool, arg, ref string }{
		{"doc_gaps", "since", "--output=" + victim},
		{"doc_gaps", "since", "--output=pwned"},
		{"check", "base", "--output=" + victim},
		{"links", "base", "--output=pwned"},
	} {
		if out, isErr := call(c.tool, map[string]any{c.arg: c.ref}); !isErr || !strings.Contains(out, "refused: ref_none") {
			t.Errorf("%s %s=%s: %s", c.tool, c.arg, c.ref, out)
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep\n" {
		t.Errorf("git wrote %s: %q", victim, b)
	}
	if ms, _ := filepath.Glob(filepath.Join(root, "pwned*")); len(ms) > 0 {
		t.Errorf("git wrote %v", ms)
	}
}

func TestMCPAuditAndExplain(t *testing.T) {
	call := repoSession(t, "../testdata/fixtures/graph")

	out, isErr := call("audit", map[string]any{})
	if isErr || !regexp.MustCompile(`^score \d+ on \d+ pages; structure \d+; findability \d+`).MatchString(out) || !strings.Contains(out, "titles-headings") || !strings.Contains(out, "fix first, ") {
		t.Fatalf("audit:\n%s", out)
	}
	out, _ = call("audit", map[string]any{"part": "findability", "dimension": "cross-linking"})
	if !strings.Contains(out, "cross-linking (") || !strings.Contains(out, "- docs/glossary.md Only 0 other pages link here") || strings.Contains(out, "titles-headings") {
		t.Errorf("audit cross-linking:\n%s", out)
	}
	if out, isErr := call("audit", map[string]any{"dimension": "nope"}); !isErr || !strings.Contains(out, "refused: dimension_none") {
		t.Errorf("unknown dimension: %s", out)
	}
	if out, isErr := call("audit", map[string]any{"part": "speed"}); !isErr || !strings.Contains(out, "refused: bad_part") {
		t.Errorf("unknown part: %s", out)
	}

	out, isErr = call("graph_stats", map[string]any{"top": 3})
	if isErr || !strings.Contains(out, "Orphan pages (not linked from another page or the navigation): 1\n  Install lumen (old) (docs/old-install.md)") || !strings.Contains(out, "Click depth from") {
		t.Errorf("graph_stats:\n%s", out)
	}

	out, isErr = call("graph_explain", map[string]any{"entity": "config file"})
	if isErr || !strings.Contains(out, "docs/glossary.md:11") {
		t.Errorf("graph_explain:\n%s", out)
	}
	if out, isErr := call("graph_explain", map[string]any{"entity": "nothing like this"}); !isErr || !strings.Contains(out, "refused: entity_none") {
		t.Errorf("unknown entity: %s", out)
	}
}
