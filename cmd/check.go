package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kakabisht/Docs-toolkit/internal/check"
	"github.com/kakabisht/Docs-toolkit/internal/config"
	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/gitref"
	"github.com/kakabisht/Docs-toolkit/internal/renames"
	"github.com/kakabisht/Docs-toolkit/internal/vocab"
)

type checkFlags struct {
	only        []string
	offline     bool
	changedOnly bool
	base        string
	failLevel   string
	rules       []string
	extAnchors  bool
	renames     string
	validate    bool
	issueForm   string
	baseline    string
	writeBase   string
}

func newCheckCmd() *cobra.Command {
	var f checkFlags
	c := &cobra.Command{
		Use:   "check [SOURCE]",
		Short: "Validate links, images, navigation, structure and front matter",
		Long: `Validates a docs set and reports findings with file, line and a hint.
It never edits files.

SOURCE is a docs directory (default "."), a single file, or a site URL.

Rule groups (--only): links, images, structure, metadata, examples, drafts.
Run "docsbot rules" to list every rule and its default severity.

Exit codes: 0 clean or only findings below --fail-level, 1 findings at or
above it, 2 usage or internal error.`,
		Args: cobra.MaximumNArgs(1),
		Example: `  docsbot check
  docsbot check docs --only links --offline
  docsbot check --changed-only --base origin/main -f github
  docsbot check docs/guide/install.md
  docsbot check -f sarif -o docsbot.sarif`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCheck(cmd, args, f)
		},
	}
	addCheckFlags(c, &f, true)
	return c
}

func newLinksCmd() *cobra.Command {
	var f checkFlags
	c := &cobra.Command{
		Use:   "links [SOURCE]",
		Short: "Check links and images only (shortcut for check --only links,images)",
		Args:  cobra.MaximumNArgs(1),
		Example: `  docsbot links docs
  docsbot links docs --offline
  docsbot links https://docs.example.com`,
		RunE: func(cmd *cobra.Command, args []string) error {
			f.only = []string{"links", "images"}
			return runCheck(cmd, args, f)
		},
	}
	addCheckFlags(c, &f, false)
	return c
}

func addCheckFlags(c *cobra.Command, f *checkFlags, withOnly bool) {
	if withOnly {
		c.Flags().StringSliceVar(&f.only, "only", nil, "rule groups to run: links, images, structure, metadata, examples, drafts")
	}
	c.Flags().BoolVar(&f.offline, "offline", false, "don't fetch external URLs")
	c.Flags().BoolVar(&f.changedOnly, "changed-only", false, "report only on files changed against --base (for pull requests)")
	c.Flags().StringVar(&f.base, "base", "origin/main", "git ref to compare against with --changed-only")
	c.Flags().StringVar(&f.failLevel, "fail-level", "", "lowest severity that exits 1: error (default), warning, info, off")
	c.Flags().StringArrayVar(&f.rules, "rule", nil, "override a rule's severity, e.g. --rule page-orphan=off (repeatable)")
	c.Flags().BoolVar(&f.extAnchors, "external-anchors", false, "also check #fragments on external pages")
	c.Flags().BoolVar(&f.validate, "validate-examples", false, "run check.code_validators on code examples (they run local commands)")
	c.Flags().StringVar(&f.issueForm, "issue-form", "", "GitHub issue form to fill for -f issue (default: the repository's docs form in .github/ISSUE_TEMPLATE)")
	c.Flags().StringVar(&f.baseline, "baseline", "", "file of known findings: report and fail on new ones only (default: check.baseline)")
	c.Flags().StringVar(&f.writeBase, "write-baseline", "", "write this run's findings to a baseline file, and exit 0")
	c.Flags().StringVar(&f.renames, "renames", "", "rename map of old component names to report (default: check.renames; build one with docsbot renames build)")
}

func runCheck(cmd *cobra.Command, args []string, f checkFlags) error {
	if err := findingFormat(); err != nil {
		return err
	}
	cfg, err := loadConfig(firstArg(args))
	if err != nil {
		return err
	}
	source := "."
	if len(args) > 0 {
		source = args[0]
	}
	opt, err := checkOptions(cfg, f)
	if err != nil {
		return err
	}
	var base *finding.Baseline
	basePath := firstNonEmpty(f.baseline, cfg.Check.Baseline)
	switch {
	case f.writeBase != "" && f.baseline != "":
		return fmt.Errorf("use --baseline to compare with a baseline, or --write-baseline to write one, not both")
	case f.writeBase != "" && f.changedOnly:
		return fmt.Errorf("--write-baseline needs a full run: leave out --changed-only")
	case f.writeBase == "" && basePath != "":
		if base, err = finding.LoadBaseline(basePath); err != nil {
			return err
		}
	}
	client := newClient(cfg)
	opt.Client = client
	cfg.Offline = f.offline
	s, err := loadSite(cmd.Context(), cfg, client, source)
	if err != nil {
		return err
	}
	if f.writeBase != "" && s.Only != "" {
		return fmt.Errorf("--write-baseline needs a full run: give the docs folder, not one page")
	}
	if f.changedOnly {
		if s.Mode != crawl.Local {
			return fmt.Errorf("--changed-only needs a local directory")
		}
		changed, err := crawl.ChangedFiles(s.Root, f.base)
		if err != nil {
			return fmt.Errorf("--changed-only: git diff against %s failed (fetch the base ref first, e.g. actions/checkout with fetch-depth: 0): %w", f.base, err)
		}
		opt.Filter = changed
		progress("checking %d changed files against %s", len(changed), f.base)
	}
	if !opt.Offline && !gf.quiet {
		opt.Progress = throttle(func(d, t int) { progress("  checked %d/%d external URLs", d, t) })
	}
	var stats check.Stats
	opt.Stats = &stats
	fs := check.Run(cmd.Context(), s, opt)
	if f.writeBase != "" {
		b := finding.NewBaseline(fs)
		if err := b.Write(f.writeBase); err != nil {
			return err
		}
		progress("wrote %d findings to %s; compare later runs with --baseline %s", b.Total(), f.writeBase, f.writeBase)
		return nil
	}
	run := runSummary(s, &stats)
	var known []finding.Finding
	if base != nil {
		fs, known, run.Baseline = compareBaseline(base, basePath, fs, opt.Offline, !f.changedOnly && len(f.only) == 0 && s.Only == "")
	}
	if s.Mode == crawl.Local {
		// paths relative to the repository root; print them relative to the working directory when inside it
		for _, list := range [][]finding.Finding{fs, known} {
			for i := range list {
				list[i].File = displayPath(s.Root, list[i].File)
			}
		}
	}
	w, done, err := out()
	if err != nil {
		return err
	}
	defer done()
	rep := finding.Report{Findings: fs, Known: known, Run: run}
	if gf.format == "issue" {
		if rep.Issue, err = issueForm(s, f.issueForm); err != nil {
			return err
		}
	}
	if err := finding.Write(w, gf.format, rep); err != nil {
		return err
	}
	level := finding.Error
	if lv := firstNonEmpty(f.failLevel, cfg.Check.FailLevel); lv != "" {
		if level, err = finding.ParseSeverity(lv); err != nil {
			return err
		}
	}
	if finding.Fails(fs, level) {
		return &exitError{code: ExitFindings}
	}
	return nil
}

// compareBaseline splits fs into the findings that aren't in the baseline
// and those that are. Only a full run can tell that an entry is gone, and an
// offline one can't tell for external links.
func compareBaseline(b *finding.Baseline, path string, fs []finding.Finding, offline, full bool) (fresh, known []finding.Finding, c *finding.BaselineCounts) {
	fresh, known, missing := b.Split(fs)
	c = &finding.BaselineCounts{File: path, Known: len(known)}
	for _, e := range missing {
		if full && !(offline && strings.HasPrefix(e.Rule, "link-external")) {
			c.Missing++
		}
	}
	return fresh, known, c
}

func checkOptions(cfg config.Config, f checkFlags) (check.Options, error) {
	opt := check.Options{Offline: f.offline || !cfg.CheckExternal(), ExternalAnchor: f.extAnchors || cfg.Links.ExternalAnchors}
	pol := finding.Policy{Overrides: map[string]finding.Severity{}}
	for id, sev := range cfg.Check.Rules {
		s, err := finding.ParseSeverity(sev)
		if err != nil {
			return opt, fmt.Errorf("check.rules.%s: %w", id, err)
		}
		if _, ok := finding.Rules[id]; !ok {
			return opt, fmt.Errorf("check.rules: unknown rule %q (see `docsbot rules`)", id)
		}
		pol.Overrides[id] = s
	}
	for _, r := range f.rules {
		id, sev, ok := strings.Cut(r, "=")
		if !ok {
			return opt, fmt.Errorf("--rule %q: want RULE=SEVERITY", r)
		}
		s, err := finding.ParseSeverity(sev)
		if err != nil {
			return opt, err
		}
		if _, ok := finding.Rules[id]; !ok {
			return opt, fmt.Errorf("--rule: unknown rule %q (see `docsbot rules`)", id)
		}
		pol.Overrides[id] = s
	}
	if len(f.only) > 0 {
		pol.Only = map[finding.Category]bool{}
		for _, o := range f.only {
			cat := finding.Category(strings.TrimSpace(o))
			switch cat {
			case finding.Links, finding.Images, finding.Structure, finding.Metadata, finding.Examples, finding.Drafts:
				pol.Only[cat] = true
			default:
				return opt, fmt.Errorf("--only %q: want links, images, structure, metadata, examples or drafts", o)
			}
		}
	}
	opt.Policy = pol
	var err error
	if opt.IgnoreURLs, err = compileAll(cfg.Links.ExcludeURLs, "links.exclude_urls"); err != nil {
		return opt, err
	}
	if opt.IgnoreHrefs, err = compileAll(cfg.Links.IgnoreHrefs, "links.ignore_hrefs"); err != nil {
		return opt, err
	}
	if opt.IgnoreFragments, err = compileAll(cfg.Links.IgnoreFragments, "links.ignore_fragments"); err != nil {
		return opt, err
	}
	if len(cfg.Check.TodoPatterns) > 0 {
		if opt.TodoPatterns, err = compileAll(cfg.Check.TodoPatterns, "check.todo_patterns"); err != nil {
			return opt, err
		}
	}
	if cfg.Check.Schema != "" {
		if opt.Schema, err = check.CompileSchema(cfg.Check.Schema); err != nil {
			return opt, fmt.Errorf("check.schema: %w", err)
		}
	}
	if path := firstNonEmpty(f.renames, cfg.Check.Renames); path != "" {
		if opt.Renames, err = renames.Load(path); err != nil {
			return opt, fmt.Errorf("renames: %w", err)
		}
	}
	if len(cfg.Check.CodeValidators) > 0 && !f.validate {
		progress("%d code validators are configured (check.code_validators); they run commands, so they run only with --validate-examples", len(cfg.Check.CodeValidators))
	}
	if f.validate {
		if len(cfg.Check.CodeValidators) == 0 {
			return opt, fmt.Errorf("--validate-examples: no check.code_validators in the config")
		}
		for i, vc := range cfg.Check.CodeValidators {
			v, err := codeValidator(vc, filepath.Dir(cfg.File))
			if err != nil {
				return opt, fmt.Errorf("check.code_validators[%d]: %w", i, err)
			}
			opt.Validators = append(opt.Validators, v)
		}
	}
	if opt.Scope, err = scopeRules(cfg.Check.Scope); err != nil {
		return opt, err
	}
	if opt.Vocab, err = vocab.Load(cfg.Vocabulary); err != nil {
		return opt, fmt.Errorf("vocabulary: %w", err)
	}
	for _, e := range cfg.Check.EntryPages {
		opt.EntryKeys = append(opt.EntryKeys, crawl.RouteKey(e))
	}
	opt.RepoDocs = cfg.Check.RepoDocs
	for i, p := range cfg.Versions.Latest {
		r, err := check.NewRelease(p.Name, p.Version, p.Oldest)
		if err != nil {
			return opt, fmt.Errorf("versions.latest[%d]: %w", i, err)
		}
		opt.Releases = append(opt.Releases, r)
	}
	return opt, nil
}

// codeValidator checks one configured validator. Its command must be on the
// PATH (or a path), so a typo fails the run instead of every example.
// codeValidator checks a check.code_validators entry. A command given as a
// path (./bin/validate) is relative to dir, the config file's folder, as the
// config's other paths are; a bare name is looked up on PATH. Either way it
// is resolved here, so it runs from the repository root as it was checked.
func codeValidator(vc config.CodeValidatorConfig, dir string) (check.CodeValidator, error) {
	v := check.CodeValidator{Name: vc.Name, Timeout: vc.Timeout, Langs: map[string]bool{}, Prepare: vc.Prepare}
	switch vc.Prepare {
	case "":
	case check.PrepareCollector:
		if len(vc.Langs) == 0 {
			vc.Langs = []string{"yaml", "yml"}
		}
	default:
		return v, fmt.Errorf("prepare: %q is not known (leave it out, or collector)", vc.Prepare)
	}
	for _, l := range vc.Langs {
		v.Langs[strings.ToLower(strings.TrimSpace(l))] = true
	}
	if len(v.Langs) == 0 {
		return v, fmt.Errorf("langs: name the code block languages it validates, such as [yaml, yml]")
	}
	var err error
	if v.Command, err = check.SplitCommand(vc.Command); err != nil {
		return v, fmt.Errorf("command: %w", err)
	}
	name := v.Command[0]
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator) {
		if !filepath.IsAbs(name) {
			name = filepath.Join(dir, name)
		}
		if name, err = filepath.Abs(name); err != nil {
			return v, fmt.Errorf("command: %w", err)
		}
	}
	found, err := exec.LookPath(name)
	if err != nil {
		return v, fmt.Errorf("command: %s not found: install it or give its path (relative to the config file)", v.Command[0])
	}
	if !filepath.IsAbs(found) {
		if found, err = filepath.Abs(found); err != nil {
			return v, fmt.Errorf("command: %w", err)
		}
	}
	if v.Name == "" {
		v.Name = filepath.Base(v.Command[0])
	}
	v.Command[0] = found
	for _, p := range []struct {
		src string
		re  **regexp.Regexp
		key string
	}{{vc.Match, &v.Match, "match"}, {vc.Skip, &v.Skip, "skip"}} {
		if p.src == "" {
			continue
		}
		if *p.re, err = regexp.Compile(p.src); err != nil {
			return v, fmt.Errorf("%s: %w", p.key, err)
		}
	}
	return v, nil
}

func compileAll(pats []string, name string) ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for _, p := range pats {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", name, p, err)
		}
		out = append(out, re)
	}
	return out, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// displayPath shows repo-relative paths relative to the working directory.
func displayPath(root, rel string) string {
	if rel == "" || strings.Contains(rel, "://") {
		return rel
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if wd, err := filepath.Abs("."); err == nil {
		if r, err := filepath.Rel(wd, abs); err == nil && !strings.HasPrefix(r, "..") {
			return filepath.ToSlash(r)
		}
	}
	return rel
}

func newRulesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rules",
		Short: "List every check rule with its group and default severity",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := textOrJSON(); err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if gf.format == "json" {
				var rs []finding.Rule
				for _, id := range finding.RuleIDs() {
					rs = append(rs, finding.Rules[id])
				}
				return writeJSON(w, rs)
			}
			for _, id := range finding.RuleIDs() {
				r := finding.Rules[id]
				fmt.Fprintf(w, "%-28s %-10s %-8s %s\n", id, r.Category, r.Severity, r.Summary)
			}
			return nil
		},
	}
}

// runSummary says what the run checked and how, for every report format.
func runSummary(s *crawl.Site, st *check.Stats) *finding.Run {
	r := &finding.Run{
		Tool: "docsbot", Version: Version, Command: commandLine(), Source: s.Source,
		Pages: st.Pages, PolicyPages: st.PolicyPages,
		External: st.External, Live: st.Live, Cached: st.Cached, LinkCache: st.LinkCache, URLs: st.URLs,
	}
	if len(st.NotFetched) > 0 {
		r.NotFetched = st.NotFetched
	}
	r.Truncated = s.Truncated
	r.SoftNotFound, r.Scripted = s.SoftNotFound(), s.Scripted
	for _, g := range s.Gated {
		r.Gated = append(r.Gated, finding.Gated{URL: g.URL, Why: g.Why})
	}
	for _, f := range s.Fetched {
		r.Fetched = append(r.Fetched, finding.Fetched{For: f.For, Source: f.Source, Commit: f.Commit, Cached: f.Cached, At: f.At})
	}
	if s.Policy != nil {
		r.Policy = s.Policy.Sources
	}
	if s.Mode == crawl.Local && s.Root != "" {
		if id, err := gitref.Resolve(s.Root, "HEAD"); err == nil {
			r.Commit, r.Dirty = id, gitref.Dirty(s.Root)
		}
	}
	if st.Validated+st.Unvalidated > 0 {
		r.Examples = &finding.ExampleCounts{Validated: st.Validated, Unvalidated: st.Unvalidated}
	}
	if m := st.Copies; m != nil {
		bi, br := m.BrokenBy()
		r.MarkdownCopies = &finding.CopyCounts{Copies: m.Copies, Failed: len(m.Failed), Inline: m.Inline, Reference: m.Reference,
			MDInline: m.MDInline, MDReference: m.MDReference, BrokenInline: bi, BrokenReference: br}
	}
	return r
}

// commandLine is the command as run, with arguments that hold spaces quoted.
func commandLine() string {
	parts := []string{"docsbot"}
	for _, a := range os.Args[1:] {
		if a == "" || strings.ContainsAny(a, " \t\"'$") {
			a = strconv.Quote(a)
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// issueForm reads the issue form -f issue fills in: the one given, else the
// repository's docs form, else none (the built-in fields).
func issueForm(s *crawl.Site, path string) (*finding.IssueForm, error) {
	var form *finding.IssueForm
	switch {
	case path != "":
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("--issue-form: %w", err)
		}
		if form, err = finding.ParseIssueForm(b); err != nil {
			return nil, fmt.Errorf("--issue-form %s: %w", path, err)
		}
		form.File = path
	case s.Mode == crawl.Local && s.Root != "":
		var err error
		if form, err = finding.LoadIssueForm(s.Root); err != nil {
			return nil, err
		}
	}
	if form == nil {
		form = finding.DefaultIssueForm()
	}
	form.Titles = map[string]string{}
	for _, p := range s.Pages {
		if p.Title != "" {
			form.Titles[displayPath(s.Root, p.RepoPath)] = p.Title
		}
	}
	return form, nil
}

// scopeRules checks check.scope and turns it into rules.
func scopeRules(sc config.ScopeConfig) ([]check.ScopeRule, error) {
	var out []check.ScopeRule
	add := func(key string, i int, r config.ScopeRule, scope, reason string) error {
		if len(r.Pages) == 0 {
			return fmt.Errorf("check.scope.%s[%d]: give pages (globs such as docs/zero-code/obi/**)", key, i)
		}
		rules := map[string]bool{}
		for _, id := range r.Rules {
			if _, ok := finding.Rules[id]; !ok && !isCategory(id) {
				return fmt.Errorf("check.scope.%s[%d]: %q is not a rule or a rule group (see docsbot rules)", key, i, id)
			}
			rules[id] = true
		}
		out = append(out, check.ScopeRule{Scope: scope, Pages: r.Pages, Rules: rules, Reason: reason})
		return nil
	}
	for i, r := range sc.Tracked {
		if strings.TrimSpace(r.Issue) == "" {
			return nil, fmt.Errorf("check.scope.tracked[%d]: give the issue the work is tracked in", i)
		}
		if err := add("tracked", i, r, finding.ScopeOut, "tracked in "+r.Issue); err != nil {
			return nil, err
		}
	}
	for i, r := range sc.Decide {
		if strings.TrimSpace(r.Reason) == "" {
			return nil, fmt.Errorf("check.scope.decide[%d]: give the reason a maintainer has to decide", i)
		}
		if err := add("decide", i, r, finding.ScopeDecide, "needs a maintainer's decision: "+r.Reason); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func isCategory(s string) bool {
	for _, r := range finding.Rules {
		if string(r.Category) == s {
			return true
		}
	}
	return false
}
