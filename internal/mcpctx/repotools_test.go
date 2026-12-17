package mcpctx

import (
	"context"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/readiness"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A server started with --network passes external and afdocs through.
func TestRepoToolsNetwork(t *testing.T) {
	var gotRun CheckRun
	var gotAfdocs bool
	rt := &RepoTools{Network: true,
		Check: func(_ context.Context, run CheckRun) ([]finding.Finding, *finding.Run, error) {
			gotRun = run
			return []finding.Finding{{Rule: "link-external-broken", Severity: finding.Error, File: "docs/a.md", Line: 3, Message: "https://gone.example returns 404"}},
				&finding.Run{Tool: "docsbot", Version: "v0.5.0", Command: "docsbot check . --offline", Pages: 2}, nil
		},
		AgentReady: func(_ context.Context, afdocs bool, _ int) (*readiness.Report, error) {
			gotAfdocs = afdocs
			v := 90
			return &readiness.Report{Score: 88, Grade: "B", GraphScore: 80, AfdocsScore: &v}, nil
		},
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewServerWith(nil, "test", "v0", &PageTools{Repo: rt}).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, _ := cs.ListTools(ctx, nil)
	for _, tl := range tools.Tools {
		if tl.Name == "links" && (tl.Annotations.OpenWorldHint == nil || !*tl.Annotations.OpenWorldHint) {
			t.Error("links on a --network server should say it may reach other sites")
		}
	}
	out, isErr := call(t, cs, "links", map[string]any{"external": true, "base": "origin/main"})
	if isErr || !gotRun.External || gotRun.Base != "origin/main" || !strings.Contains(out, "- docs/a.md:3 error link-external-broken") {
		t.Errorf("links: %+v\n%s", gotRun, out)
	}
	if !strings.Contains(out, "run: docsbot v0.5.0: docsbot check . --offline; 2 pages read") {
		t.Errorf("links has no run summary:\n%s", out)
	}
	if out, isErr := call(t, cs, "check", map[string]any{"rule": "examples"}); isErr {
		t.Errorf("check refused the examples group:\n%s", out)
	}
	out, isErr = call(t, cs, "agent_ready", map[string]any{"afdocs": true})
	if isErr || !gotAfdocs || !strings.HasPrefix(out, "score 88 (B): afdocs 90, DocsBot's graph checks 80") {
		t.Errorf("agent_ready:\n%s", out)
	}
}
