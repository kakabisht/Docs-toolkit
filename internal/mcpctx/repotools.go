package mcpctx

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/audit"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/kg"
	"github.com/kakabisht/Docs-toolkit/internal/pages"
	"github.com/kakabisht/Docs-toolkit/internal/readiness"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// RepoTools run DocsBot's commands on the served repository as it is on
// disk, so an agent can find problems and then fix them with outline,
// read_block and propose_edit. Each func reads the repository again, so the
// results follow applied proposals. A nil func leaves its tool out. Nothing
// uses the network unless Network is set and the call asks for it.
type RepoTools struct {
	Network    bool                                                                             // the person allowed external links and afdocs (mcp serve --network)
	Check      func(ctx context.Context, run CheckRun) ([]finding.Finding, *finding.Run, error) // check, and what it checked
	AgentReady func(ctx context.Context, afdocs bool, sample int) (*readiness.Report, error)    // agent-ready check
	Audit      func(ctx context.Context, parts []string) (*audit.Report, error)                 // audit structure and findability
	Explain    func(ctx context.Context, entity string) (*kg.Explanation, *kg.Graph, error)     // graph explain
	GraphStats func(ctx context.Context, top int) (string, error)                               // graph stats, as text
	Gaps       func(ctx context.Context, since string, limit int) (string, error)               // agent gaps, as text
}

// CheckRun says how check runs.
type CheckRun struct {
	Base     string // report only on files changed against this git ref
	External bool   // fetch external URLs; only when Network is set
}

// FindingsInput filters check and links.
type FindingsInput struct {
	File     string `json:"file,omitempty" jsonschema:"a page path, or a folder such as docs/guide/, to report on; the whole repository when empty"`
	Rule     string `json:"rule,omitempty" jsonschema:"a rule id (link-missing-anchor) or group (links, images, structure, metadata, examples, drafts)"`
	Severity string `json:"severity,omitempty" jsonschema:"lowest severity to list: error, warning or info (default info: all)"`
	Base     string `json:"base,omitempty" jsonschema:"a git ref such as origin/main: report only on files changed against it, as in a pull request"`
	External bool   `json:"external,omitempty" jsonschema:"also fetch external URLs to find broken ones; refused unless the server was started with --network"`
	Limit    int    `json:"limit,omitempty" jsonschema:"findings to list (default 50); the counts cover all of them"`
}

// AgentReadyInput is agent_ready's input.
type AgentReadyInput struct {
	Afdocs bool `json:"afdocs,omitempty" jsonschema:"also run afdocs' page-level checks (needs Node 22+, takes a minute or more); refused unless the server was started with --network"`
	Sample int  `json:"sample,omitempty" jsonschema:"pages sent to afdocs (default 50)"`
}

// StatsInput is graph_stats' input.
type StatsInput struct {
	Top int `json:"top,omitempty" jsonschema:"items per list (default 10)"`
}

// GapsInput is doc_gaps' input.
type GapsInput struct {
	Since string `json:"since,omitempty" jsonschema:"a git ref such as v1.4.0 or origin/main: also report items changed or removed since it, with the pages that still describe the old behaviour"`
	Limit int    `json:"limit,omitempty" jsonschema:"groups to list (default 10)"`
}

// AuditInput selects part of the audit.
type AuditInput struct {
	Part      string `json:"part,omitempty" jsonschema:"structure or findability; both when empty"`
	Dimension string `json:"dimension,omitempty" jsonschema:"a dimension id from the scores table, such as titles-headings, to list its items instead of the fix-first list"`
	Limit     int    `json:"limit,omitempty" jsonschema:"items to list (default 20)"`
}

// ExplainInput names an entity.
type ExplainInput struct {
	Entity string `json:"entity" jsonschema:"a command, flag, config key, term, tag or page, as the docs name it"`
	Limit  int    `json:"limit,omitempty" jsonschema:"sources per list (default 10)"`
}

func (rt *RepoTools) register(s *mcp.Server) {
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &rt.Network}
	if rt.Check != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "check", Annotations: ro,
			Description: "Run DocsBot's checks on the repository (links, anchors, images, navigation, headings, front matter, leftover TODOs). Returns counts and findings with file, line, rule and a hint; filter by file or folder, rule or group, and severity, or by the files changed against a git ref. External URLs are fetched only with external, on a server started with --network."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in FindingsInput) (*mcp.CallToolResult, any, error) {
				return rt.findings(ctx, in, "")
			})
		mcp.AddTool(s, &mcp.Tool{Name: "links", Annotations: ro,
			Description: "Broken and redirected links, missing anchors and images, orphan pages and navigation entries that point nowhere: check limited to the links and images groups. Pass external to find broken external URLs too (needs a server started with --network)."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in FindingsInput) (*mcp.CallToolResult, any, error) {
				return rt.findings(ctx, in, "links")
			})
	}
	if rt.AgentReady != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "agent_ready", Annotations: ro,
			Description: "How well AI agents can use the docs: llms.txt and its coverage, orphan pages, broken links, titles, descriptions, heading structure, page size, code block languages and link text, with a score, the fixes in priority order and example pages. With afdocs (server started with --network, Node 22+), also the Agent-Friendly Documentation Spec checks on a sample of pages."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in AgentReadyInput) (*mcp.CallToolResult, any, error) {
				if in.Afdocs && !rt.Network {
					return refused(networkOff("afdocs is not run")), nil, nil
				}
				r, err := rt.AgentReady(ctx, in.Afdocs, in.Sample)
				if err != nil {
					return nil, nil, err
				}
				return text(agentReadyText(r, in.Afdocs)), nil, nil
			})
	}
	if rt.Audit != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "audit", Annotations: ro,
			Description: "Score the docs' structure (content types, templates, titles and headings, page shape, metadata, duplication, navigation, URLs) and findability (click paths, search, discovery metadata, cross-linking). Returns the scores, how each is computed, and the items to fix first with file and line."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in AuditInput) (*mcp.CallToolResult, any, error) {
				return rt.audit(ctx, in)
			})
	}
	if rt.GraphStats != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "graph_stats", Annotations: ro,
			Description: "The shape of the docs as a graph of pages and links: orphan pages nothing links to, dead ends that link nowhere, hubs, clusters, click depth from the entry page, broken edges, and entity naming problems (the same thing spelled several ways)."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in StatsInput) (*mcp.CallToolResult, any, error) {
				top := in.Top
				if top <= 0 {
					top = 10
				}
				out, err := rt.GraphStats(ctx, top)
				if err != nil {
					return nil, nil, err
				}
				return text(out), nil, nil
			})
	}
	if rt.Gaps != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "doc_gaps", Annotations: ro,
			Description: "What the repository's code defines that the docs don't mention: command-line flags, environment variables, HTTP endpoints and config keys, each with the file and line that defines it, grouped by topic and priority. With since, also items changed or removed since a git ref and the pages that still describe them. Matches are by name, so a mention is not proof the docs are right."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in GapsInput) (*mcp.CallToolResult, any, error) {
				limit := in.Limit
				if limit <= 0 {
					limit = 10
				}
				out, err := rt.Gaps(ctx, strings.TrimSpace(in.Since), limit)
				if err != nil {
					if in.Since != "" {
						return refused(&pages.Refusal{Code: "ref_none", Message: err.Error(), Fix: "Use a ref git knows, such as a tag, HEAD~5 or origin/main (fetch it first)."}), nil, nil
					}
					return nil, nil, err
				}
				return text(out), nil, nil
			})
	}
	if rt.Explain != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "graph_explain", Annotations: ro,
			Description: "What the docs say about one entity (a command, flag, config key, term or page): where it is defined, documented and mentioned, each with file and line, its spellings, and what it is mentioned with. Use it to find every page an edit about the entity should touch."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in ExplainInput) (*mcp.CallToolResult, any, error) {
				if strings.TrimSpace(in.Entity) == "" {
					return refused(&pages.Refusal{Code: "missing_entity", Message: "entity is required", Fix: "Name a command, flag, config key or term as the docs write it."}), nil, nil
				}
				x, g, err := rt.Explain(ctx, in.Entity)
				if err != nil {
					return refused(&pages.Refusal{Code: "entity_none", Message: err.Error(), Fix: "Try another spelling, or search_docs for the passages that mention it."}), nil, nil
				}
				limit := in.Limit
				if limit <= 0 {
					limit = 10
				}
				var b bytes.Buffer
				x.WriteText(&b, g, limit)
				return text(b.String()), nil, nil
			})
	}
}

func (rt *RepoTools) findings(ctx context.Context, in FindingsInput, only string) (*mcp.CallToolResult, any, error) {
	least := finding.Info
	if in.Severity != "" {
		s, err := finding.ParseSeverity(in.Severity)
		if err != nil || s == finding.Off {
			return refused(&pages.Refusal{Code: "bad_severity", Message: fmt.Sprintf("severity %q", in.Severity), Fix: "Use error, warning or info."}), nil, nil
		}
		least = s
	}
	rule := strings.TrimSpace(in.Rule)
	if rule != "" && !knownRule(rule) {
		return refused(&pages.Refusal{Code: "rule_none", Message: fmt.Sprintf("no rule or group %q", rule), Fix: "Use a group (links, images, structure, metadata, examples, drafts) or a rule id from a finding."}), nil, nil
	}
	if in.External && !rt.Network {
		return refused(networkOff("external URLs are not fetched")), nil, nil
	}
	base := strings.TrimSpace(in.Base)
	all, summary, err := rt.Check(ctx, CheckRun{Base: base, External: in.External})
	if err != nil {
		if base != "" {
			return refused(&pages.Refusal{Code: "ref_none", Message: err.Error(), Fix: "Use a ref git knows, such as origin/main or HEAD~1 (fetch it first), or leave base empty for the whole repository."}), nil, nil
		}
		return nil, nil, err
	}
	scope := strings.TrimSuffix(path.Clean(strings.TrimPrefix(strings.TrimSpace(in.File), "./")), "/")
	var fs []finding.Finding
	for _, f := range all {
		cat := finding.Rules[f.Rule].Category
		switch {
		case only == "links" && cat != finding.Links && cat != finding.Images:
		case rule != "" && f.Rule != rule && string(cat) != rule:
		case f.Severity.Rank() < least.Rank():
		case in.File != "" && scope != "." && f.File != scope && !strings.HasPrefix(f.File, scope+"/"):
		default:
			fs = append(fs, f)
		}
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	var sb strings.Builder
	c := finding.Counts(fs)
	fmt.Fprintf(&sb, "%d findings: %d errors, %d warnings, %d info\n", len(fs), c[finding.Error], c[finding.Warning], c[finding.Info])
	if lines := summary.Lines(); len(lines) > 0 {
		// what was checked, so the numbers can be reproduced
		fmt.Fprintf(&sb, "run: %s\n", strings.Join(lines, "; "))
	}
	if len(fs) == 0 {
		return text(sb.String()), nil, nil
	}
	byRule := map[string]int{}
	for _, f := range fs {
		byRule[f.Rule]++
	}
	rules := make([]string, 0, len(byRule))
	for r := range byRule {
		rules = append(rules, r)
	}
	sort.Slice(rules, func(i, j int) bool {
		if byRule[rules[i]] != byRule[rules[j]] {
			return byRule[rules[i]] > byRule[rules[j]]
		}
		return rules[i] < rules[j]
	})
	var parts []string
	for _, r := range rules {
		parts = append(parts, fmt.Sprintf("%s %d", r, byRule[r]))
	}
	fmt.Fprintf(&sb, "by rule: %s\n\n", strings.Join(parts, ", "))
	// errors first, then by file and line
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].Severity.Rank() > fs[j].Severity.Rank() })
	for i, f := range fs {
		if i == limit {
			fmt.Fprintf(&sb, "… and %d more: narrow with file, rule or severity, or raise limit\n", len(fs)-limit)
			break
		}
		fmt.Fprintf(&sb, "- %s:%d %s %s: %s", f.File, f.Line, f.Severity, f.Rule, f.Message)
		if f.Hint != "" {
			sb.WriteString(" (" + f.Hint + ")")
		}
		sb.WriteByte('\n')
	}
	return text(sb.String()), nil, nil
}

func knownRule(r string) bool {
	for id, rule := range finding.Rules {
		if id == r || string(rule.Category) == r {
			return true
		}
	}
	return false
}

// networkOff refuses a call that needs the network on a server that may not use it.
func networkOff(what string) *pages.Refusal {
	return &pages.Refusal{Code: "network_off", Message: what + ": this server runs offline",
		Fix: "Leave the option off, or ask the person to restart the server with docsbot mcp serve --network."}
}

func agentReadyText(r *readiness.Report, asked bool) string {
	var sb strings.Builder
	switch {
	case r.AfdocsScore != nil:
		fmt.Fprintf(&sb, "score %d (%s): afdocs %d, DocsBot's graph checks %d\n", r.Score, r.Grade, *r.AfdocsScore, r.GraphScore)
		if r.Capped != nil {
			fmt.Fprintf(&sb, "afdocs caps its own score at %d because %s fails: %s\n", r.Capped.Cap, r.Capped.CheckID, r.Capped.Reason)
		}
	case asked:
		fmt.Fprintf(&sb, "score %d (%s), from DocsBot's graph checks: %s\n", r.GraphScore, readiness.Grade(r.GraphScore), r.AfdocsNote)
	default:
		fmt.Fprintf(&sb, "score %d (%s), from DocsBot's graph checks; afdocs was not run (pass afdocs for its page-level checks)\n", r.GraphScore, readiness.Grade(r.GraphScore))
	}
	if r.AfdocsScore != nil && r.AfdocsNote != "" {
		fmt.Fprintf(&sb, "%s\n", r.AfdocsNote)
	}
	sb.WriteString("\n")
	for _, c := range r.Checks {
		fmt.Fprintf(&sb, "%-4s %s: %s\n", c.Status, c.ID, c.Message)
	}
	if len(r.Fixes) > 0 {
		sb.WriteString("\nfixes, most points first:\n")
		for _, f := range r.Fixes {
			fmt.Fprintf(&sb, "- %s %s (%s): %s\n", f.Source, f.Check, f.Status, f.Text)
			for _, c := range r.Checks {
				if f.Source == "docsbot" && c.ID == f.Check && len(c.Examples) > 0 {
					fmt.Fprintf(&sb, "  e.g. %s\n", strings.Join(c.Examples, "; "))
				}
			}
		}
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&sb, "\nnote: %s\n", w)
	}
	return sb.String()
}

func (rt *RepoTools) audit(ctx context.Context, in AuditInput) (*mcp.CallToolResult, any, error) {
	var parts []string
	switch p := strings.ToLower(strings.TrimSpace(in.Part)); p {
	case "":
	case audit.Structure, audit.Findability:
		parts = []string{p}
	default:
		return refused(&pages.Refusal{Code: "bad_part", Message: fmt.Sprintf("part %q", in.Part), Fix: "Use structure or findability, or leave it empty for both."}), nil, nil
	}
	r, err := rt.Audit(ctx, parts)
	if err != nil {
		return nil, nil, err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 20
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "score %.0f on %d pages", r.Score, r.Pages)
	for _, p := range []string{audit.Structure, audit.Findability} {
		if v, ok := r.PartScores[p]; ok {
			fmt.Fprintf(&sb, "; %s %.0f", p, v)
		}
	}
	sb.WriteString("\n\n")
	var dim *audit.Dimension
	for _, d := range r.Dimensions {
		score := fmt.Sprintf("%3.0f", d.Score)
		if !d.Scored {
			score = "  -"
		}
		fmt.Fprintf(&sb, "%s %-20s %s\n", score, d.ID, d.Summary)
		if d.ID == in.Dimension {
			dim = d
		}
	}
	items, title := r.FixFirst, "fix first"
	if in.Dimension != "" {
		if dim == nil {
			return refused(&pages.Refusal{Code: "dimension_none", Message: fmt.Sprintf("no dimension %q in this audit", in.Dimension), Fix: "Use an id from the scores table: the second column."}), nil, nil
		}
		items, title = dim.Items, dim.ID+" ("+dim.Method+")"
	}
	fmt.Fprintf(&sb, "\n%s, %d items:\n", title, len(items))
	for i, it := range items {
		if i == limit {
			fmt.Fprintf(&sb, "… and %d more: raise limit\n", len(items)-limit)
			break
		}
		loc := it.File
		if loc == "" {
			loc = it.Dimension
		} else if it.Line > 0 {
			loc = fmt.Sprintf("%s:%d", it.File, it.Line)
		}
		fmt.Fprintf(&sb, "- %s %s", loc, it.Message)
		if it.Hint != "" {
			sb.WriteString(" (" + it.Hint + ")")
		}
		sb.WriteByte('\n')
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&sb, "\nnote: %s\n", n)
	}
	return text(sb.String()), nil, nil
}
