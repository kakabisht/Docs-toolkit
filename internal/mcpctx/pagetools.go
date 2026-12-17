package mcpctx

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/pages"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CheckFunc runs DocsBot's checks on the repository with content in place
// of file (a page's path from the repository root) and returns the findings
// on every page, so an edit that breaks links into the page is seen too.
type CheckFunc func(ctx context.Context, file string, content []byte) ([]finding.Finding, error)

// PageTools are the block-level tools a repository server offers: outline,
// read_block and guide always, check_page with Check, and propose_edit with
// Store. No tool writes a page: propose_edit saves a proposal that a person
// applies with `docsbot proposals apply`.
type PageTools struct {
	Root  string          // repository root
	Pages map[string]bool // Markdown pages the tools may open, by path from the root
	Check CheckFunc       // nil: no check_page, and proposals are not checked
	Store *pages.Store    // nil: no propose_edit
	Repo  *RepoTools      // nil: no check, links, agent_ready, audit or graph_explain
}

// FileInput names a page.
type FileInput struct {
	File string `json:"file" jsonschema:"page path from the repository root, as search_docs gives it"`
}

// BlocksInput names blocks of a page.
type BlocksInput struct {
	File   string   `json:"file" jsonschema:"page path from the repository root"`
	Blocks []string `json:"blocks,omitempty" jsonschema:"block ids from outline, such as b4; every block when empty"`
}

// ProposeInput is propose_edit's input.
type ProposeInput struct {
	File    string     `json:"file" jsonschema:"page path from the repository root"`
	Rev     string     `json:"rev" jsonschema:"the page's rev, from the outline the edit is based on"`
	Summary string     `json:"summary" jsonschema:"one line on what the edit changes and why, for the person who reviews it"`
	Ops     []pages.Op `json:"ops" jsonschema:"the edits, all judged against the page at rev"`
}

// GuideInput is guide's input.
type GuideInput struct {
	Topic string `json:"topic,omitempty" jsonschema:"index, edits or refusals (default index)"`
}

const pageInstructions = "Product documentation in a docs repository. search_docs finds passages. " +
	"check, links, audit, agent_ready, graph_stats and doc_gaps find problems across the repository, each with file and line; graph_explain shows every page that covers an entity. " +
	"outline lists a page's blocks with ids and hashes, read_block quotes them, check_page runs DocsBot's checks on one page, " +
	"and propose_edit (when offered) saves a checked edit as a proposal a person reviews and applies. " +
	"No tool changes a page. Call guide once before your first edit."

func (pt *PageTools) register(s *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(s, &mcp.Tool{Name: "outline", Description: "List a Markdown page's blocks: id, kind, lines, hash and first line, with the page's rev. Edits name blocks by id and hash.", Annotations: readOnly},
		func(ctx context.Context, _ *mcp.CallToolRequest, in FileInput) (*mcp.CallToolResult, any, error) {
			d, file, r := pt.open(in.File)
			if r != nil {
				return refused(r), nil, nil
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "file: %s\nrev: %s\nblocks: %d\n\n", file, d.Rev, len(d.Blocks))
			for _, b := range d.Blocks {
				fmt.Fprintf(&sb, "%s %s %s h=%s  %s\n", b.ID, b.Label(), b.Lines(), b.Hash, summary(b))
			}
			return text(sb.String()), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "read_block", Description: "Return blocks of a page as Markdown, each under a line with its id, kind, lines and hash.", Annotations: readOnly},
		func(ctx context.Context, _ *mcp.CallToolRequest, in BlocksInput) (*mcp.CallToolResult, any, error) {
			d, file, r := pt.open(in.File)
			if r != nil {
				return refused(r), nil, nil
			}
			var bs []pages.Block
			if len(in.Blocks) == 0 {
				bs = d.Blocks
			}
			for _, id := range in.Blocks {
				b := d.Block(id)
				if b == nil {
					return refused(&pages.Refusal{Code: pages.CodeBlockNone, Message: fmt.Sprintf("no block %q in %s", id, file), Fix: "Call outline: it lists every block id."}), nil, nil
				}
				bs = append(bs, *b)
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "file: %s\nrev: %s\n", file, d.Rev)
			for _, b := range bs {
				fmt.Fprintf(&sb, "\n%s %s %s h=%s\n%s\n", b.ID, b.Label(), b.Lines(), b.Hash, b.Text)
			}
			return text(sb.String()), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "guide", Description: "How the page tools work: topics index, edits and refusals.", Annotations: readOnly},
		func(ctx context.Context, _ *mcp.CallToolRequest, in GuideInput) (*mcp.CallToolResult, any, error) {
			t := strings.ToLower(strings.TrimSpace(in.Topic))
			if t == "" {
				t = "index"
			}
			g, ok := guides[t]
			if !ok {
				return refused(&pages.Refusal{Code: "topic_none", Message: fmt.Sprintf("no topic %q", in.Topic), Fix: "Use index, edits or refusals."}), nil, nil
			}
			return text(g), nil, nil
		})
	if pt.Check != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "check_page", Description: "Run DocsBot's checks (links, anchors, images, headings, front matter) on a page as it is now, without fetching external URLs.", Annotations: readOnly},
			func(ctx context.Context, _ *mcp.CallToolRequest, in FileInput) (*mcp.CallToolResult, any, error) {
				d, file, r := pt.open(in.File)
				if r != nil {
					return refused(r), nil, nil
				}
				all, err := pt.Check(ctx, file, d.Src)
				if err != nil {
					return nil, nil, err
				}
				var fs []finding.Finding
				for _, f := range all {
					if f.File == file {
						fs = append(fs, f)
					}
				}
				return text(fmt.Sprintf("file: %s\nrev: %s\n\n%s", file, d.Rev, listFindings(fs))), nil, nil
			})
	}
	if pt.Store != nil {
		f := false
		mcp.AddTool(s, &mcp.Tool{Name: "propose_edit", Description: "Propose guarded edits to a page. The edit is checked and saved as a proposal (a unified diff) for a person to apply; the page itself is not changed. Refused when the page changed since rev, when a block's hash differs, or when the edit adds error-level findings.",
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &f, OpenWorldHint: &f}},
			func(ctx context.Context, _ *mcp.CallToolRequest, in ProposeInput) (*mcp.CallToolResult, any, error) {
				return pt.propose(ctx, in)
			})
	}
	if pt.Repo != nil {
		pt.Repo.register(s)
	}
}

func (pt *PageTools) propose(ctx context.Context, in ProposeInput) (*mcp.CallToolResult, any, error) {
	d, file, r := pt.open(in.File)
	if r != nil {
		return refused(r), nil, nil
	}
	if strings.TrimSpace(in.Summary) == "" {
		return refused(&pages.Refusal{Code: "missing_summary", Message: "summary is required", Fix: "Say in one line what the edit changes and why; the reviewer reads it first."}), nil, nil
	}
	out, err := pages.Apply(d, in.Rev, in.Ops)
	if err != nil {
		if r, ok := err.(*pages.Refusal); ok {
			return refused(r), nil, nil
		}
		return nil, nil, err
	}
	var added []finding.Finding
	if pt.Check != nil {
		before, err := pt.Check(ctx, file, d.Src)
		if err != nil {
			return nil, nil, err
		}
		after, err := pt.Check(ctx, file, out)
		if err != nil {
			return nil, nil, err
		}
		added = newFindings(before, after)
		var errs []finding.Finding
		for _, f := range added {
			if f.Severity == finding.Error {
				errs = append(errs, f)
			}
		}
		if len(errs) > 0 {
			return refused(&pages.Refusal{Code: "new_errors", Message: "the edit adds error-level findings:\n" + listFindings(errs), Fix: "Change the edit so it doesn't add them. A finding on another page usually means the edit removed a heading or anchor that page links to; keep it or leave the heading's text as it is."}), nil, nil
		}
	}
	diff := pages.Unified(file, d.Src, out)
	p := &pages.Proposal{File: file, BaseRev: d.Rev, Rev: pages.Rev(out), Summary: strings.TrimSpace(in.Summary), Ops: in.Ops, Findings: added, Created: time.Now().UTC(), Content: string(out)}
	if err := pt.Store.Save(p, diff); err != nil {
		return nil, nil, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "proposal %s saved for %s (not applied)\npatch: %s/%s.patch\nrev once applied: %s\nA person reviews and applies it: docsbot proposals apply %s\n\n", p.ID, file, pages.ProposalsDir, p.ID, p.Rev, p.ID)
	if pt.Check != nil {
		fmt.Fprintf(&sb, "new findings below error level:\n%s\n", listFindings(added))
	}
	sb.WriteString(diff)
	return text(sb.String()), nil, nil
}

// open reads a page the tools may use. It returns the cleaned path.
func (pt *PageTools) open(file string) (*pages.Doc, string, *pages.Refusal) {
	clean := path.Clean(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(file)), "./"))
	if !pt.Pages[clean] {
		return nil, clean, &pages.Refusal{Code: "not_a_page", Message: fmt.Sprintf("%q is not a Markdown page of this repository", file), Fix: "Use a path as search_docs gives it, such as docs/guide/install.md."}
	}
	b, err := os.ReadFile(filepath.Join(pt.Root, filepath.FromSlash(clean)))
	if err != nil {
		return nil, clean, &pages.Refusal{Code: "not_a_page", Message: err.Error()}
	}
	return pages.Parse(b), clean, nil
}

func summary(b pages.Block) string {
	if b.Kind == "frontmatter" {
		lines := strings.Split(b.Text, "\n")
		if len(lines) > 2 {
			return "front matter: " + strings.TrimSpace(lines[1])
		}
	}
	return b.Summary()
}

// newFindings returns the findings in after that before doesn't have,
// matched by file, rule and message, since an edit moves lines.
func newFindings(before, after []finding.Finding) []finding.Finding {
	key := func(f finding.Finding) string { return f.File + "\x00" + f.Rule + "\x00" + f.Message }
	seen := map[string]int{}
	for _, f := range before {
		seen[key(f)]++
	}
	var out []finding.Finding
	for _, f := range after {
		k := key(f)
		if seen[k] > 0 {
			seen[k]--
			continue
		}
		out = append(out, f)
	}
	return out
}

func listFindings(fs []finding.Finding) string {
	if len(fs) == 0 {
		return "none\n"
	}
	var sb strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&sb, "- %s:%d %s %s: %s", f.File, f.Line, f.Severity, f.Rule, f.Message)
		if f.Hint != "" {
			sb.WriteString(" (" + f.Hint + ")")
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func refused(r *pages.Refusal) *mcp.CallToolResult {
	s := "refused: " + r.Code + "\n" + r.Message
	if r.Fix != "" {
		s += "\nfix: " + r.Fix
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

var guides = map[string]string{
	"index": `# Page tools

Pages are Markdown files in a docs repository.

Find what to fix (when the server offers these tools):
- check lists DocsBot's findings: broken links and anchors, missing images,
  heading and front matter problems, leftover TODOs. Filter with file, rule
  (a rule id or links, images, structure, metadata, examples, drafts) and severity;
  base (a git ref such as origin/main) keeps only files changed against it.
  links is check for links and images only. external also fetches external
  URLs, on a server started with --network.
- graph_stats shows orphan pages, dead ends, hubs, click depth and the same
  entity spelled several ways.
- doc_gaps lists what the code defines (flags, environment variables,
  endpoints, config keys) that no page mentions; with since, also what
  changed and the pages that still describe the old behaviour.
- audit scores structure and findability and lists the items to fix first;
  pass dimension to list one dimension's items.
- agent_ready lists what keeps AI agents from using the docs, with fixes;
  afdocs adds the Agent-Friendly Documentation Spec checks (--network).
- graph_explain names every page that defines, documents or mentions an
  entity: use it to change all of them, not just the first one found.
Each finding has a file and line; errors matter most.

Read before you edit:

1. search_docs finds the passage; its Source line names the file.
2. outline lists the page's blocks and its rev:
     b4 heading2 L12 h=1a2b3c4d  ## Requirements
   id (b4), kind, lines, hash (h=) and first line. Ids are positions, so an
   edit names a block by id and hash, and the page by rev.
3. read_block quotes blocks whole, so you can quote words exactly.
4. check_page shows DocsBot's findings on the page as it is.
5. propose_edit makes the edit. It is checked against the rest of the
   repository and saved as a proposal; a person reviews and applies it with
   docsbot proposals apply ID. No tool changes a page.

One proposal per page and change. Say what it changes and why in summary.
Some findings aren't fixed in a page: a link in the site's header (reported
"on N of M pages"), the navigation file, or a missing llms.txt. Report those
rather than editing pages around them.
Topics: edits (op shapes and examples), refusals (codes and what to do).`,
	"edits": `# Edits

propose_edit {file, rev, summary, ops}. Every op is judged against the page at
rev, not against earlier ops, so ids and hashes from one outline hold for the
whole call. Two ops that touch the same text are refused (overlap).

Ops:
- replace a block: {"op":"replace","block":"b4","if_hash":"1a2b3c4d","text":"## System requirements"}
- delete a block:  {"op":"delete","block":"b7","if_hash":"9f8e7d6c"}
  The blank lines that set it apart go with it.
- insert a block:  {"op":"insert","block":"b4","side":"after","text":"You need:"}
  side is after (default) or before; with no block, side start (after front
  matter) or end. Blank lines around the new text are added for you.
- replace words:   {"op":"replace","find":"2 GB of memory","text":"4 GB of memory"}
- delete words:    {"op":"delete","find":" after installing"}
  find is exact text that must occur once on the page; give nth (from 1) to
  pick one of several.

text is Markdown. For a block it may hold several blocks. Keep the page's
style: heading levels in order, fenced code with a language, relative links
that resolve.

The proposal is checked with DocsBot's rules against the rest of the
repository. An edit that adds an error (a broken link or anchor, a missing
image) is refused, on this page or on a page that links to it: renaming a
heading breaks the links to its anchor. Warnings it adds are listed with the
proposal.`,
	"refusals": `# Refusals

A refused call changes nothing. It returns "refused: CODE", what happened and
the fix.

- missing_rev, stale_rev: pass the rev from outline; the page changed since,
  so call outline again and redo the edit on what it says now.
- block_none: no block with that id; outline lists them.
- missing_guard, guard_mismatch: replace and delete of a block need its hash;
  a different hash means the id now names another block. Call outline again.
- find_none, find_ambiguous: quote the words exactly as read_block shows them,
  with more context or nth when they occur more than once.
- bad_op: the op is malformed (unknown op, both block and find, or
  neither); the message says which. See guide edits.
- empty_text: use delete to remove text.
- overlap: two ops change the same text; combine them.
- no_change: the ops leave the page as it is.
- new_errors: the edit adds error-level findings, listed; fix the edit.
- not_a_page: the path is not a Markdown page of the repository.
- network_off: the call needs the network and the server runs offline.
- ref_none: git doesn't know the ref given as base or since.
- missing_summary: say in one line what the edit changes and why.`,
}
