// Package cmd wires the docsbot commands.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/kakabisht/Docs-toolkit/internal/check"
	"github.com/kakabisht/Docs-toolkit/internal/config"
	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

// Version is set at build time with -ldflags "-X github.com/kakabisht/Docs-toolkit/cmd.Version=..."
// (release builds). A build from go install has no -ldflags, so it takes the
// module version Go records in the binary.
var Version = "dev"

func init() {
	// Go's HTTP/2 client logs some server mistakes that don't change a result
	log.SetOutput(fetch.QuietWriter(os.Stderr))
	info, _ := debug.ReadBuildInfo()
	Version = buildVersion(Version, info)
}

// buildVersion is the version set with -ldflags, or else the main module's
// version from the build info, without its "v" so it reads as releases do.
func buildVersion(ldflags string, info *debug.BuildInfo) string {
	if ldflags != "dev" || info == nil {
		return ldflags
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return strings.TrimPrefix(v, "v")
	}
	return ldflags
}

// Exit codes.
const (
	ExitOK       = 0
	ExitFindings = 1 // the check ran and found problems over the threshold
	ExitError    = 2 // bad input or a runtime failure
)

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func findings(format string, a ...any) error {
	return &exitError{code: ExitFindings, msg: fmt.Sprintf(format, a...)}
}

type globalFlags struct {
	config      string
	format      string
	output      string
	noCache     bool
	quiet       bool
	concurrency int
	maxPages    int
	baseURL     string
	contentDir  string
	include     []string
	exclude     []string
	noFollow    bool
	timeout     time.Duration
	delay       time.Duration
	delaySet    bool // --delay given, even as 0
}

var gf globalFlags

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "docsbot",
		Short: "Audit docs for AI agents: readiness score, knowledge graph and broken links",
		Long: `docsbot is a toolkit for documentation teams. It reads a local docs repo
(Markdown, MDX, HTML) or a live site (llms.txt, sitemap, crawl).

  check        links, images, navigation, structure, front matter, draft review
  graph        a knowledge graph of pages, entities and links, with file and line
  audit        structure and findability scores, with a fix-first list
  agent-ready  how well AI agents can use the docs, and the files that help
  convert      AsciiDoc to Markdown, with a report of everything not exact
  draft        cited best-practice drafts and their claim-by-claim review
  agent        find doc gaps in the code, draft with MCP context, validate, evaluate, approve
  mcp          serve docs over MCP: search, checks, audit, page outlines and edit proposals
  proposals    review edits proposed over MCP: list, show, apply or reject them

SOURCE is a directory (./docs) or a URL (https://docs.example.com).
Exit codes: 0 success, 1 findings over the threshold, 2 bad input or failure.`,
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			gf.delaySet = cmd.Flags().Changed("delay")
		},
	}
	pf := root.PersistentFlags()
	pf.StringVarP(&gf.config, "config", "c", "", "config file (default ./docsbot.yml if present)")
	pf.StringVarP(&gf.format, "format", "f", "text", "output format: text or json; check also takes github, sarif, junit; graph export and view take their own (see their help)")
	pf.StringVarP(&gf.output, "output", "o", "", "write output to a file instead of stdout")
	pf.BoolVar(&gf.noCache, "no-cache", false, "don't read or write the HTTP cache")
	pf.BoolVarP(&gf.quiet, "quiet", "q", false, "no progress output on stderr")
	pf.IntVar(&gf.concurrency, "concurrency", 0, "max concurrent HTTP requests (default 8)")
	pf.IntVar(&gf.maxPages, "max-pages", 0, "stop after this many pages (default 2000)")
	pf.StringVar(&gf.baseURL, "base-url", "", "live site URL for a local repo: absolute links to it count as internal, and audit runs afdocs on it")
	pf.StringVar(&gf.contentDir, "content-dir", "", "content root inside a local repo (default: auto-detect content/, docs/ ...)")
	pf.StringSliceVar(&gf.include, "include", nil, "only pages matching these globs (path relative to content root, or URL path)")
	pf.StringSliceVar(&gf.exclude, "exclude", nil, "skip pages matching these globs")
	pf.BoolVar(&gf.noFollow, "no-follow", false, "live sites: only read pages listed in llms.txt and the sitemap")
	pf.DurationVar(&gf.timeout, "timeout", 0, "per-request timeout (default 20s)")
	pf.DurationVar(&gf.delay, "delay", 0, "minimum delay between requests to one host (default 100ms, or the config value)")

	root.AddCommand(newCheckCmd(), newLinksCmd(), newRulesCmd(), newGraphCmd(), newAuditCmd(), newAgentReadyCmd(), newConvertCmd(), newDraftCmd(), newAgentCmd(), newMCPCmd(), newProposalsCmd(), newServeCmd(), newRenamesCmd())
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	root := newRoot()
	if err := root.ExecuteContext(ctx); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if ee.msg != "" {
				fmt.Fprintln(os.Stderr, ee.msg)
			}
			return ee.code
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		return ExitError
	}
	return ExitOK
}

// loadConfig merges the config file with flags.
func loadConfig(sources ...string) (config.Config, error) {
	var dirs []string
	for _, src := range sources {
		if src != "" && !isURL(src) {
			if fi, err := os.Stat(src); err == nil && !fi.IsDir() {
				src = filepath.Dir(src)
			}
			dirs = append(dirs, src)
		}
	}
	cfg, err := config.Load(gf.config, dirs...)
	if err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}
	if gf.concurrency > 0 {
		cfg.Concurrency = gf.concurrency
	}
	if gf.maxPages > 0 {
		cfg.MaxPages = gf.maxPages
	}
	if gf.baseURL != "" {
		cfg.BaseURL = gf.baseURL
	}
	if gf.contentDir != "" {
		cfg.ContentDir = gf.contentDir
	}
	cfg.Include = append(cfg.Include, gf.include...)
	cfg.Exclude = append(cfg.Exclude, gf.exclude...)
	if gf.noFollow {
		f := false
		cfg.Follow = &f
	}
	if gf.timeout > 0 {
		cfg.Timeout = gf.timeout
	}
	if gf.delaySet {
		cfg.Delay = gf.delay
	}
	cfg.NoCache = gf.noCache
	switch cfg.Links.Relative {
	case "", "file", "url":
	default:
		return cfg, fmt.Errorf("config: links.relative: %q is not file or url", cfg.Links.Relative)
	}
	for i, r := range cfg.Links.Rewrite {
		if _, err := regexp.Compile(r.Match); err != nil {
			return cfg, fmt.Errorf("config: links.rewrite[%d].match: %w", i, err)
		}
	}
	for i, a := range cfg.Links.SkipOlderThan {
		if a.Pages == "" || a.Days <= 0 {
			return cfg, fmt.Errorf("config: links.skip_older_than[%d]: give pages (a glob such as blog/**) and days (more than 0)", i)
		}
	}
	for i, r := range cfg.Links.Redirects {
		if f := strings.Fields(r); len(f) < 2 || !strings.HasPrefix(f[0], "/") {
			return cfg, fmt.Errorf("config: links.redirects[%d]: %q is not a rule such as \"/docs/latest/* /docs/2.23/:splat 302\"", i, r)
		}
	}
	if len(cfg.Versions.Current) > 0 && len(cfg.Versions.Folders) == 0 && len(cfg.Versions.Published) == 0 {
		return cfg, fmt.Errorf("config: versions.current needs versions.folders, the folders that hold one version each (such as docs/v2/*)")
	}
	for i, p := range cfg.Versions.Published {
		if !strings.Contains(p.Route, "/:version") {
			return cfg, fmt.Errorf("config: versions.published[%d]: route %q needs a :version part, such as /docs/agent/:version/", i, p.Route)
		}
	}
	for i, m := range cfg.Mounts {
		switch {
		case m.Route == "":
			return cfg, fmt.Errorf("config: mounts[%d]: give the route the folder is served at", i)
		case (m.Source == "") == (m.Repo == ""):
			return cfg, fmt.Errorf("config: mounts[%d]: give either source (a local folder) or repo, ref and path (a folder docsbot fetches)", i)
		case m.Repo != "" && m.Ref == "":
			return cfg, fmt.Errorf("config: mounts[%d]: give the ref the site builds from (a branch, tag or commit)", i)
		}
	}
	for i, p := range cfg.Versions.Published {
		if p.Sitemap != "" && !isURL(p.Sitemap) {
			return cfg, fmt.Errorf("config: versions.published[%d]: sitemap %q is not an http(s) URL", i, p.Sitemap)
		}
	}
	for i, p := range cfg.Versions.Latest {
		if _, err := check.NewRelease(p.Name, p.Version, p.Oldest); err != nil {
			return cfg, fmt.Errorf("config: versions.latest[%d]: %w", i, err)
		}
	}
	return cfg, nil
}

func newClient(cfg config.Config) *fetch.Client {
	cacheDir := cfg.CacheDir
	if cfg.NoCache {
		cacheDir = ""
	}
	return fetch.New(fetch.Options{
		Concurrency:  cfg.Concurrency,
		Delay:        cfg.Delay,
		Timeout:      cfg.Timeout,
		UserAgent:    userAgent(cfg),
		CacheDir:     cacheDir,
		CacheTTL:     cfg.CacheTTL,
		MaxRedirects: cfg.Links.MaxRedirects,
		PerHost:      cfg.Links.ExternalPerHost,
	})
}

// userAgent is the configured User-Agent, or docsbot's own with its version.
func userAgent(cfg config.Config) string {
	if cfg.UserAgent != "" {
		return cfg.UserAgent
	}
	return "docsbot/" + Version + " (+docs link checker)"
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// loadSite crawls a live site or reads a local repo.
func loadSite(ctx context.Context, cfg config.Config, client *fetch.Client, source string) (*crawl.Site, error) {
	start := time.Now()
	var s *crawl.Site
	cfg, fetched, err := resolveRemote(ctx, cfg, client)
	if err != nil {
		return nil, &exitError{code: ExitError, msg: "error: " + err.Error()}
	}
	if isURL(source) {
		progress("discovering pages on %s", source)
		s, err = crawl.LoadLive(ctx, client, source, crawl.LiveOptions{
			MaxPages: cfg.MaxPages, Follow: cfg.FollowLinks(), Workers: cfg.Concurrency,
			Include: cfg.Include, Exclude: cfg.Exclude,
			Progress: throttle(func(done, queued int) { progress("  fetched %d pages (%d queued)", done, queued) }),
		})
	} else {
		s, err = crawl.LoadLocal(source, localOptions(cfg))
	}
	if err != nil {
		return nil, err
	}
	if s.Mode == crawl.Live && (len(cfg.Versions.Folders) > 0 || len(cfg.Versions.Published) > 0) {
		// versions.folders and versions.published routes, as URL paths
		s.Versions = crawl.LiveVersions(cfg.Versions.Folders, cfg.Versions.Current, published(cfg.Versions.Published))
	}
	s.EntryPages = cfg.Check.EntryPages
	s.Fetched = fetched
	if len(s.Pages) == 0 {
		if n := len(s.Scripted); n > 0 {
			return nil, fmt.Errorf("no page found on %s can be checked: %s. docsbot doesn't run JavaScript, so check the docs' source repository instead", source, strings.Join(nonEmpty(s.GatedNote(), s.ScriptedNote()), "; "))
		}
		if n := len(s.Gated); n > 0 {
			return nil, fmt.Errorf("all %d pages found on %s need sign-in (the site served a sign-in page in their place), so there is nothing to check; check the docs' source repository instead", n, source)
		}
		if s.Mode == crawl.Local {
			return nil, fmt.Errorf("no pages found in %s (looked in content root %q for .md, .mdx, .html and .adoc files); set the folder with --content-dir or content_dir", source, s.Content)
		}
		return nil, fmt.Errorf("no pages found in %s", source)
	}
	where := ""
	if s.Mode == crawl.Local {
		where = fmt.Sprintf(" (content root %s, nav from %s, %s anchors)", s.Content, s.Nav.Source, s.AnchorStyle)
		if s.Generator != "" {
			where = fmt.Sprintf(" (%s site, content root %s, nav from %s, %s anchors)", s.Generator, s.Content, s.Nav.Source, s.AnchorStyle)
		}
	}
	progress("read %d pages%s in %s", len(s.Pages)-len(s.SoftNotFound()), where, time.Since(start).Round(time.Millisecond))
	if n := len(s.Skipped); n > 0 {
		progress("left out %d URLs that are not pages: %s", n, strings.Join(s.Skipped[:min(n, 3)], ", ")+map[bool]string{true: ", …", false: ""}[n > 3])
	}
	for _, n := range []string{finding.LimitNote(s.Truncated), s.GatedNote(), s.SoftNotFoundNote(), s.ScriptedNote()} {
		if n != "" {
			progress("%s", n)
		}
	}
	for _, n := range s.Notes {
		progress("%s", n)
	}
	return s, nil
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// localOptions are the settings for reading a local repository.
func localOptions(cfg config.Config) crawl.LocalOptions {
	var rw []crawl.Rewrite
	for _, r := range cfg.Links.Rewrite {
		if re, err := regexp.Compile(r.Match); err == nil { // loadConfig reports bad patterns
			rw = append(rw, crawl.Rewrite{Match: re, Replace: r.Replace, Pages: r.Pages})
		}
	}
	var ages []crawl.AgeRule
	for _, a := range cfg.Links.SkipOlderThan { // loadConfig reports bad rules
		ages = append(ages, crawl.AgeRule{Glob: a.Pages, MaxAge: time.Duration(a.Days) * 24 * time.Hour,
			Label: fmt.Sprintf("links.skip_older_than (%s, %d days)", a.Pages, a.Days)})
	}
	return crawl.LocalOptions{
		SkipOlderThan: ages,
		ContentDir:    cfg.ContentDir, Routes: cfg.Routes, StaticDirs: cfg.StaticDirs, BaseURL: cfg.BaseURL,
		Include: cfg.Include, Exclude: cfg.Exclude, MaxPages: cfg.MaxPages,
		AnchorStyle: cfg.AnchorStyle, NavFile: cfg.NavFile, MDXLinkProps: cfg.MDXLinkProps,
		Rewrites: rw, IncludeDirs: cfg.IncludeDirs, IncludeShortcodes: cfg.IncludeShortcodes, SkipPages: cfg.Links.SkipPages,
		RelativeURL:     cfg.Links.Relative == "url",
		NoProjectPolicy: !cfg.UseProjectPolicy(),
		Versions:        crawl.NewVersions(cfg.Versions.Folders, cfg.Versions.Current),
		Redirects:       cfg.Links.Redirects,
		LinkCacheFile:   cfg.Links.CacheFile,
		Mounts:          mounts(cfg.Mounts),
		KnownRoutes:     cfg.KnownRoutes,
		Published:       published(cfg.Versions.Published),
	}
}

func mounts(ms []config.MountConfig) []crawl.Mount {
	var out []crawl.Mount
	for _, m := range ms {
		if m.Repo != "" {
			continue // not fetched (resolveRemote): there is no folder to read
		}
		out = append(out, crawl.Mount{Source: m.Source, Route: m.Route, Skip: m.Skip, RootLinks: m.RootLinks, Label: m.Label})
	}
	return out
}

func published(ps []config.PublishedVersions) []crawl.PublishedVersions {
	var out []crawl.PublishedVersions
	for _, p := range ps {
		out = append(out, crawl.PublishedVersions{Route: p.Route, Names: p.Versions})
	}
	return out
}

func progress(format string, a ...any) {
	if gf.quiet {
		return
	}
	fmt.Fprintf(os.Stderr, format+"\n", a...)
}

// out returns the output writer and a close func.
func out() (io.Writer, func() error, error) {
	if gf.output == "" || gf.output == "-" {
		return os.Stdout, func() error { return nil }, nil
	}
	f, err := os.Create(gf.output)
	if err != nil {
		return nil, nil, err
	}
	return f, f.Close, nil
}

// throttle limits a progress callback to one call every two seconds.
func throttle(f func(a, b int)) func(a, b int) {
	var mu sync.Mutex
	last := time.Now()
	return func(a, b int) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(last) >= 2*time.Second {
			last = time.Now()
			f(a, b)
		}
	}
}

// findingFormat rejects formats the finding reporters don't know.
func findingFormat() error {
	for _, f := range finding.Formats {
		if f == gf.format {
			return nil
		}
	}
	return &exitError{code: ExitError, msg: "error: --format must be one of " + strings.Join(finding.Formats, ", ")}
}

// textOrJSON rejects CI-only formats for commands that don't produce findings.
func textOrJSON() error {
	if gf.format != "text" && gf.format != "json" {
		return &exitError{code: ExitError, msg: "error: this command supports --format text or json"}
	}
	return nil
}

func firstArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}
