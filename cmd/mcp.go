package cmd

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/audit"
	"github.com/kakabisht/Docs-toolkit/internal/check"
	"github.com/kakabisht/Docs-toolkit/internal/config"
	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/draft"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/gaps"
	"github.com/kakabisht/Docs-toolkit/internal/kg"
	"github.com/kakabisht/Docs-toolkit/internal/mcpctx"
	"github.com/kakabisht/Docs-toolkit/internal/pages"
	"github.com/kakabisht/Docs-toolkit/internal/readiness"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func newMCPCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "mcp",
		Short: "Serve documentation and knowledge-base passages over the Model Context Protocol",
	}
	c.AddCommand(newMCPServeCmd())
	return c
}

func newMCPServeCmd() *cobra.Command {
	var kb []string
	var noRepo, propose, network bool
	var addr string
	c := &cobra.Command{
		Use:   "serve [SOURCE]",
		Short: "Run an MCP server over a docs repository: search, checks, audit, page outlines and edit proposals",
		Long: `Serve docs over MCP, for the documentation agent (agent.mcp) or any MCP
client such as Claude Code. The passages are the repository's pages (SOURCE,
default the current folder) and the folders given with --kb; --no-repo
serves only --kb, which makes a product knowledge base the agent can cite.

Tools (read-only):
  search_docs   {query, limit}: the best passages, each starting with "Source: file, lines"
  get_passage   {file, line}: one passage

With a repository, tools to find problems (read-only):
  check         {file, rule, severity, base, external, limit}: DocsBot's
                findings with counts; base limits them to files changed
                against a git ref
  links         {same}: link and image findings only
  audit         {part, dimension, limit}: structure and findability scores and
                the items to fix first
  agent_ready   {afdocs, sample}: agent-readiness score and fixes
  graph_stats   {top}: orphans, dead ends, hubs, depth, broken edges and
                naming problems
  graph_explain {entity, limit}: every page that defines, documents or
                mentions an entity
  doc_gaps      {since, limit}: flags, environment variables, endpoints and
                config keys the code defines and the docs miss

and page tools (read-only):
  outline       {file}: the page's blocks (id, kind, lines, hash) and its rev
  read_block    {file, blocks}: blocks as Markdown
  check_page    {file}: DocsBot's findings on the page, without the network
  guide         {topic}: how the tools work

With --propose:
  propose_edit  {file, rev, summary, ops}: guarded edits, checked against the
                repository and saved as a proposal in .docsbot/proposals; a
                person applies it with "docsbot proposals apply". No tool
                changes a page.

Standard input and output by default; --http serves Streamable HTTP on a
local address. Nothing is fetched from the network unless the server is
started with --network and a call asks: check and links with external fetch
external URLs, and agent_ready with afdocs runs npx afdocs.`,
		Args: cobra.MaximumNArgs(1),
		Example: `  docsbot mcp serve --no-repo --kb ../product-kb
  docsbot mcp serve ./docs-repo --http 127.0.0.1:8765
  claude mcp add docs -- docsbot mcp serve ~/work/docs-repo
  claude mcp add docs -- docsbot mcp serve ~/work/docs-repo --propose
  claude mcp add docs -- docsbot mcp serve ~/work/docs-repo --propose --network`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if propose && noRepo {
				return &exitError{code: ExitError, msg: "error: --propose edits a repository's pages; drop --no-repo"}
			}
			if network && noRepo {
				return &exitError{code: ExitError, msg: "error: --network is for the repository tools; drop --no-repo"}
			}
			var srcs []draft.Source
			var pt *mcpctx.PageTools
			if !noRepo {
				source := firstNonEmpty(firstArg(args), ".")
				cfg, err := loadConfig(source)
				if err != nil {
					return err
				}
				// mounts with repo and versions from a sitemap: fetched only
				// with --network, read once here for every call
				cfg.Offline = !network
				if cfg, _, err = resolveRemote(cmd.Context(), cfg, newClient(cfg)); err != nil {
					return &exitError{code: ExitError, msg: "error: " + err.Error()}
				}
				s, err := localRepo(cmd, cfg, source)
				if err != nil {
					return err
				}
				for _, p := range s.Pages {
					if p.RepoPath != "" {
						srcs = append(srcs, draft.SplitPage(p.RepoPath, string(p.Raw))...)
					}
				}
				if pt, err = pageTools(cfg, s, propose, network); err != nil {
					return err
				}
			}
			more, err := draft.LoadKB(kb)
			if err != nil {
				return &exitError{code: ExitError, msg: "error: " + err.Error()}
			}
			srcs = append(srcs, more...)
			if len(srcs) == 0 {
				return &exitError{code: ExitError, msg: "error: nothing to serve: give a repository or --kb"}
			}
			server := mcpctx.NewServerWith(srcs, "docsbot", Version, pt)
			fmt.Fprintf(os.Stderr, "docsbot mcp: serving %d passages\n", len(srcs))
			if pt != nil && pt.Store != nil {
				fmt.Fprintf(os.Stderr, "docsbot mcp: proposals go to %s (review them with docsbot proposals)\n", pt.Store.Dir())
			}
			if addr == "" {
				return server.Run(cmd.Context(), &mcp.StdioTransport{})
			}
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return &exitError{code: ExitError, msg: "error: --http wants host:port, e.g. 127.0.0.1:8765"}
			}
			if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
				return &exitError{code: ExitError, msg: "error: --http serves on this machine only (127.0.0.1, ::1 or localhost)"}
			}
			h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
			srv := &http.Server{Addr: addr, Handler: h}
			go func() {
				<-cmd.Context().Done()
				srv.Shutdown(context.Background())
			}()
			fmt.Fprintf(os.Stderr, "docsbot mcp: http://%s/\n", addr)
			if err := srv.ListenAndServe(); err != http.ErrServerClosed {
				return err
			}
			return nil
		},
	}
	c.Flags().StringSliceVar(&kb, "kb", nil, "folders or files of Markdown, AsciiDoc, reST or text to serve (repeatable)")
	c.Flags().BoolVar(&noRepo, "no-repo", false, "serve only --kb, not the repository's pages")
	c.Flags().StringVar(&addr, "http", "", "serve Streamable HTTP on this local address instead of stdio")
	c.Flags().BoolVar(&network, "network", false, "let check and links fetch external URLs, and agent_ready run afdocs, when a call asks")
	c.Flags().BoolVar(&propose, "propose", false, "offer propose_edit: checked edits saved as proposals in .docsbot/proposals for a person to apply")
	return c
}

// pageTools sets up the page tools for the Markdown pages of a local
// repository. A page is checked with the repository's check settings, offline,
// across the whole repository, so links from other pages into it count.
func pageTools(cfg config.Config, s *crawl.Site, propose, network bool) (*mcpctx.PageTools, error) {
	pt := &mcpctx.PageTools{Root: s.Root, Pages: map[string]bool{}}
	for _, p := range s.Pages {
		switch strings.ToLower(filepath.Ext(p.RepoPath)) {
		case ".md", ".mdx", ".markdown":
			pt.Pages[p.RepoPath] = true
		}
	}
	opt, err := checkOptions(cfg, checkFlags{offline: true})
	if err != nil {
		return nil, err
	}
	lo := localOptions(cfg)
	lo.NoGit = true
	pt.Check = func(ctx context.Context, file string, content []byte) ([]finding.Finding, error) {
		abs := filepath.Join(s.Root, filepath.FromSlash(file))
		o := lo
		o.Overlay = map[string][]byte{abs: content}
		site, err := crawl.LoadLocal(s.Root, o)
		if err != nil {
			return nil, err
		}
		return check.Run(ctx, site, opt), nil
	}
	if propose {
		pt.Store = &pages.Store{Root: s.Root}
	}
	if pt.Repo, err = repoTools(cfg, s.Source, network); err != nil {
		return nil, err
	}
	return pt, nil
}

// repoTools runs check, agent-ready, audit, graph stats and explain, and the
// agent's gap finder on the repository, read again on each call. Only with
// network do check and agent-ready fetch external URLs or run afdocs, and
// only when a call asks.
func repoTools(cfg config.Config, source string, network bool) (*mcpctx.RepoTools, error) {
	copt, err := checkOptions(cfg, checkFlags{offline: true})
	if err != nil {
		return nil, err
	}
	aopt, err := auditOptions(cfg, auditFlags{})
	if err != nil {
		return nil, err
	}
	ign, err := compileAll(cfg.Links.IgnoreHrefs, "links.ignore_hrefs")
	if err != nil {
		return nil, err
	}
	client := newClient(cfg)
	copt.Client = client
	// git history is read only where it counts: freshness in the audit
	load := func(git bool) (*crawl.Site, error) {
		lo := localOptions(cfg)
		lo.NoGit = !git
		return crawl.LoadLocal(source, lo)
	}
	graphOf := func(s *crawl.Site) *kg.Graph {
		kopt := kgOptions(cfg, aopt.Vocab)
		kopt.IgnoreHrefs = ign
		return kg.Build(s, kopt)
	}
	return &mcpctx.RepoTools{
		Network: network,
		Check: func(ctx context.Context, run mcpctx.CheckRun) ([]finding.Finding, *finding.Run, error) {
			s, err := load(false)
			if err != nil {
				return nil, nil, err
			}
			o := copt
			o.Offline = !(network && run.External)
			if run.Base != "" {
				if o.Filter, err = crawl.ChangedFiles(s.Root, run.Base); err != nil {
					return nil, nil, fmt.Errorf("git diff against %s failed: %w", run.Base, err)
				}
			}
			var st check.Stats
			o.Stats = &st
			fs := check.Run(ctx, s, o)
			sum := runSummary(s, &st)
			sum.URLs = nil
			if path := cfg.Check.Baseline; path != "" {
				b, err := finding.LoadBaseline(path)
				if err != nil {
					return nil, nil, err
				}
				fs, _, sum.Baseline = compareBaseline(b, path, fs, o.Offline, run.Base == "")
			}
			// the command that gives the same results from a terminal
			sum.Command = "docsbot check " + source
			if o.Offline {
				sum.Command += " --offline"
			}
			if run.Base != "" {
				sum.Command += " --changed-only --base " + run.Base
			}
			return fs, sum, nil
		},
		AgentReady: func(ctx context.Context, afdocs bool, sample int) (*readiness.Report, error) {
			c := cfg
			c.Audit.Afdocs = "off"
			if network && afdocs {
				c.Audit.Afdocs = "auto"
			}
			if sample <= 0 {
				sample = 50
			}
			return agentReadyReport(ctx, c, source, "", sample, nil)
		},
		Audit: func(ctx context.Context, parts []string) (*audit.Report, error) {
			s, err := load(true)
			if err != nil {
				return nil, err
			}
			o := aopt
			o.Parts = parts
			o.Graph = graphOf(s)
			return audit.Run(s, o), nil
		},
		Explain: func(ctx context.Context, entity string) (*kg.Explanation, *kg.Graph, error) {
			s, err := load(false)
			if err != nil {
				return nil, nil, err
			}
			g := graphOf(s)
			x, err := g.Explain(entity)
			return x, g, err
		},
		GraphStats: func(ctx context.Context, top int) (string, error) {
			s, err := load(false)
			if err != nil {
				return "", err
			}
			g := graphOf(s)
			var b strings.Builder
			printKGStats(&b, g, g.ComputeStats(top), top)
			return b.String(), nil
		},
		Gaps: func(ctx context.Context, since string, limit int) (string, error) {
			s, err := load(false)
			if err != nil {
				return "", err
			}
			rep, err := gaps.Find(gaps.Options{Root: s.Root, Content: s.Content, Since: since, Pages: agentPages(s)})
			if err != nil {
				return "", err
			}
			var b strings.Builder
			writeGaps(&b, rep, since, limit)
			return b.String(), nil
		},
	}, nil
}
