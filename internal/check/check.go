// Package check validates a docs set: internal and external links, images,
// navigation, structure and metadata. It only reports; it never edits files.
package check

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/mdcopy"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
	"github.com/kakabisht/Docs-toolkit/internal/renames"
	"github.com/kakabisht/Docs-toolkit/internal/vocab"
)

// Options configures a run.
type Options struct {
	Policy      finding.Policy
	Filter      map[string]bool // report only on these files (--changed-only, single file)
	Offline     bool            // skip external URLs
	Client      *fetch.Client
	IgnoreURLs  []*regexp.Regexp // external URLs never fetched (added to the built-in list)
	IgnoreHrefs []*regexp.Regexp // raw hrefs skipped entirely
	// IgnoreFragments are #fragments never checked, on internal or external
	// links: anchors a script adds in the browser (#type-, #tab-).
	IgnoreFragments []*regexp.Regexp
	ExternalAnchor  bool // also check #fragments on external HTML pages
	Schema          *jsonschema.Schema
	Vocab           *vocab.Vocab
	TodoPatterns    []*regexp.Regexp
	EntryKeys       []string // pages that are allowed to have no inbound links (home page)
	CheckLocalhost  bool     // check localhost URLs too (staging sites, tests)
	// Renames are old component names to report (rule deprecated-name).
	Renames *renames.Map
	// Validators run local commands on code examples (rule
	// code-example-invalid), in ValidateDir (default: the repository root).
	Validators  []CodeValidator
	ValidateDir string
	Progress    func(done, total int)
	// Stats, when set, is filled in with what the run checked and how.
	Stats *Stats
	// Scope sorts findings out of scope (work tracked elsewhere) or into
	// the list a maintainer decides on.
	Scope []ScopeRule
	// Releases are products' latest releases: examples that use a version
	// older than the oldest supported one are reported (rule
	// version-outdated).
	Releases []*Release
	// RepoDocs are files at the repository root that describe the
	// repository (check.repo_docs): their links and the paths they name are
	// checked on a run of the whole repository.
	RepoDocs []string
}

// ScopeRule matches findings on pages (globs relative to the content root)
// and of rules (ids or groups; none: every rule).
type ScopeRule struct {
	Scope  string // finding.ScopeOut or finding.ScopeDecide
	Pages  []string
	Rules  map[string]bool
	Reason string // ends the message: "tracked in #10962"
}

// DefaultIgnoreURLs are hosts that never resolve publicly: localhost,
// reserved example domains and obvious placeholders.
var DefaultIgnoreURLs = []*regexp.Regexp{
	regexp.MustCompile(`^https?://(localhost|127\.\d+\.\d+\.\d+|0\.0\.0\.0|\[::1\])([:/]|$)`),
	regexp.MustCompile(`^https?://([^/]+\.)?example(\.(com|org|net))?([:/]|$)`),
	regexp.MustCompile(`^https?://[^/]+\.(invalid|test|local|localhost|internal|example)([:/]|$)`),
	regexp.MustCompile(`^https?://[^/]*(<|>|\{|\}|%3C|%7B|your-|my-|YOUR_|<your)`),
	// placeholder accounts in example URLs: github.com/my-org/my-plugin
	regexp.MustCompile(`^https?://[^/]+/(my|your)-(org|organization|user|username|account|company|team|project|repo)(/|$)`),
}

// DefaultTodo matches leftover markers. Inline code and code blocks are not searched.
var DefaultTodo = []*regexp.Regexp{
	regexp.MustCompile(`\b(TODO|FIXME|TBD|XXX)\b`),
	regexp.MustCompile(`(?i)lorem ipsum`),
	regexp.MustCompile(`\[(?:PLACEHOLDER|INSERT [^\]]+)\]`),
}

// Run checks every page of s and returns sorted findings.
func Run(ctx context.Context, s *crawl.Site, opt Options) []finding.Finding {
	e := &finding.Emitter{Policy: opt.Policy, Filter: opt.Filter}
	if s.Only != "" && e.Filter == nil {
		e.Filter = map[string]bool{s.Only: true}
	}
	c := &checker{s: s, opt: opt, e: e, inbound: map[string]bool{}, external: map[string][]extRef{}, conditional: map[fileLine]bool{}, refText: map[fileLine][]int{}}
	c.links(ctx)
	c.navigation()
	c.structure()
	c.metadata()
	c.drafts()
	c.validateExamples(ctx) // before deprecatedNames, which shows its results
	c.deprecatedNames()
	c.outdatedVersions()
	c.sitemapNoIndex()
	c.redirectRules()
	e.Findings = suppressed(e.Findings, s.Pages, c.refText)
	e.Findings = c.policy(e.Findings)
	e.Findings = c.scope(e.Findings)
	e.Findings = c.conditionals(e.Findings)
	e.Findings = c.shortcodeAnchors(e.Findings)
	e.Findings = c.versioned(e.Findings)
	e.Findings = sitewide(e.Findings, len(s.Pages))
	if opt.Stats != nil {
		*opt.Stats = *c.stats()
	}
	fs := e.Result()
	excerpts(fs, s)
	return fs
}

// suppressed drops findings that a comment in the page turns off, such as
// <!-- markdownlint-disable heading-increment --> for heading-skipped-level.
// A reference-style link is reported where its URL is written, but the
// comment is by the link text, as markdownlint reads it: the finding is
// dropped when the rule is off where every link that uses the URL is written.
func suppressed(fs []finding.Finding, pages []*model.Page, refText map[fileLine][]int) []finding.Finding {
	byFile := map[string]*model.Page{}
	for _, p := range pages {
		if len(p.Suppress) > 0 {
			byFile[fileOf(p)] = p
		}
	}
	if len(byFile) == 0 {
		return fs
	}
	out := fs[:0]
	for _, f := range fs {
		if p := byFile[f.File]; p != nil && (p.Suppressed(f.Rule, f.Line) || allSuppressed(p, f.Rule, refText[fileLine{f.File, f.Line}])) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// allSuppressed reports whether rule is off at each of lines (and there is one).
func allSuppressed(p *model.Page, rule string, lines []int) bool {
	for _, l := range lines {
		if !p.Suppressed(rule, l) {
			return false
		}
	}
	return len(lines) > 0
}

// policy reports link findings on pages the project's own link checker skips
// (old blog posts, for example) as info, and says so in the message, so they
// are listed apart from the rest and don't fail the run.
func (c *checker) policy(fs []finding.Finding) []finding.Finding {
	if c.s.Policy == nil {
		return fs
	}
	skip := map[string]string{}
	for _, p := range c.s.Pages {
		if src := c.s.Policy.SkipsPage(p); src != "" {
			skip[fileOf(p)] = src
		}
	}
	for i := range fs {
		if src, ok := skip[fs[i].File]; ok && linkRule(fs[i].Rule) {
			fs[i].Severity = finding.Info
			fs[i].Scope = finding.ScopeOut
			fs[i].Message += " (the project's link checker skips this page: " + src + ")"
		}
	}
	return fs
}

// scope applies the scope rules: the first that matches a finding in scope
// puts it out of scope or in the list a maintainer decides on, as info.
func (c *checker) scope(fs []finding.Finding) []finding.Finding {
	if len(c.opt.Scope) == 0 {
		return fs
	}
	paths := map[string]string{} // file -> path relative to the content root
	for _, p := range c.s.Pages {
		paths[fileOf(p)] = p.Path
	}
	for i := range fs {
		f := &fs[i]
		if f.Scope != "" {
			continue
		}
		for _, r := range c.opt.Scope {
			if len(r.Rules) > 0 && !r.Rules[f.Rule] && !r.Rules[string(finding.Rules[f.Rule].Category)] {
				continue
			}
			p := paths[f.File]
			hit := false
			for _, g := range r.Pages {
				if p != "" && crawl.Match(g, p) {
					hit = true
					break
				}
			}
			if hit {
				f.Scope, f.Severity = r.Scope, finding.Info
				f.Message += " (" + r.Reason + ")"
				break
			}
		}
	}
	return fs
}

// conditionals reports link findings on links written inside a template
// {{ if }} or {{ with }} block of an included file as info: docsbot doesn't
// evaluate the condition, so the link may not render on the page it fails on.
func (c *checker) conditionals(fs []finding.Finding) []finding.Finding {
	for i := range fs {
		if c.conditional[fileLine{fs[i].File, fs[i].Line}] && linkRule(fs[i].Rule) && fs[i].Severity != finding.Info {
			fs[i].Severity = finding.Info
			fs[i].Message += " (written inside a template {{ if }} or {{ with }} block of this included file: it may not render on every page that includes it)"
		}
	}
	return fs
}

func (c *checker) ignoredFragment(f string) bool {
	for _, re := range c.opt.IgnoreFragments {
		if re.MatchString(f) {
			return true
		}
	}
	return false
}

// sitewide folds a link finding that repeats on at least half the pages (and
// on five or more) into one, on the first of them, with the page count. Such a
// link is in the site's header, footer or sidebar, so it is fixed once.
func sitewide(fs []finding.Finding, pages int) []finding.Finding {
	least := max(5, (pages+1)/2)
	type key struct{ rule, target, msg string }
	files := map[key]map[string]bool{}
	for _, f := range fs {
		if !linkRule(f.Rule) || f.Target == "" {
			continue
		}
		k := key{f.Rule, f.Target, f.Message}
		if files[k] == nil {
			files[k] = map[string]bool{}
		}
		files[k][f.File] = true
	}
	finding.Sort(fs)
	out := fs[:0:0]
	done := map[key]bool{}
	for _, f := range fs {
		k := key{f.Rule, f.Target, f.Message}
		if n := len(files[k]); linkRule(f.Rule) && f.Target != "" && n >= least {
			if done[k] {
				continue
			}
			done[k] = true
			f.Message = fmt.Sprintf("%s (on %d of %d pages)", f.Message, n, pages)
			f.Hint = strings.TrimSpace(f.Hint + " The link is on most pages, so it is probably in the site's header, footer or sidebar: fix it once in the template.")
		}
		out = append(out, f)
	}
	return out
}

func linkRule(id string) bool {
	return strings.HasPrefix(id, "link-") || strings.HasPrefix(id, "image-")
}

type extRef struct {
	file      string
	line, col int
	href      string
	fragment  string
	image     bool
	internal  bool // live mode: an internal page that was not crawled
}

type checker struct {
	s        *crawl.Site
	opt      Options
	e        *finding.Emitter
	inbound  map[string]bool
	external map[string][]extRef
	// links written inside a template conditional of an included file, by
	// file and line
	conditional map[fileLine]bool
	// refText: for the line a reference-style link's URL is written on, the
	// lines of the link texts that use it
	refText     map[fileLine][]int
	yaml        []yamlBlock // YAML examples, read once
	validated   int         // examples run through a validator
	unvalidated int         // examples a validator could not take (fragments)
	verdicts    map[fileLine]verdict
	pageKinds   map[*model.Page]map[string]map[string]bool // component kinds each page's examples use
	kindsUsed   map[string]map[string]bool
	mdcopies    *mdcopy.Result // links in the Markdown copies llms.txt lists (live mode)
	results     map[string]*fetch.Response
	skipped     map[string]string // external URLs not fetched, and why
	// written: missing anchors on pages with shortcodes that may write
	// them, by the link's file, line and target: the shortcodes' names
	written map[linkAt][]string
	lines   map[string][]string // source files' lines, read once
}

type linkAt struct {
	file string
	line int
	href string
}

// mayWrite notes a missing anchor on a page whose shortcodes may write it.
func (c *checker) mayWrite(file string, line int, href string, target *model.Page) {
	if len(target.BlockShortcodes) == 0 {
		return
	}
	if c.written == nil {
		c.written = map[linkAt][]string{}
	}
	c.written[linkAt{file, line, href}] = target.BlockShortcodes
}

// shortcodeAnchors reports a missing anchor as info when the page it is on
// has a shortcode docsbot doesn't run, which may write the heading when the
// site is built.
func (c *checker) shortcodeAnchors(fs []finding.Finding) []finding.Finding {
	for i := range fs {
		f := &fs[i]
		names, ok := c.written[linkAt{f.File, f.Line, f.Target}]
		if !ok || f.Rule != "link-missing-anchor" || f.Severity == finding.Info {
			continue
		}
		f.Severity = finding.Info
		f.Message += fmt.Sprintf(" in its source, but it uses %s, which docsbot doesn't run and which may write the heading when the site is built", shortcodeList(names))
		f.Hint = "Check the built page has the section; if it does, ignore this."
	}
	return fs
}

func shortcodeList(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = "{{< " + n + " >}}"
	}
	if len(quoted) == 1 {
		return "the shortcode " + quoted[0]
	}
	return "the shortcodes " + listSome(quoted, 3)
}

type fileLine struct {
	file string
	line int
}

// fileOf is the location a page's findings are reported against.
func fileOf(p *model.Page) string {
	if p.RepoPath != "" {
		return p.RepoPath
	}
	if p.FinalURL != "" {
		return p.FinalURL
	}
	return p.URL
}

func (c *checker) ignoredHref(h string) bool {
	for _, re := range c.opt.IgnoreHrefs {
		if re.MatchString(h) {
			return true
		}
	}
	return false
}

func (c *checker) ignoredURL(u string) bool {
	for i, re := range DefaultIgnoreURLs {
		if i == 0 && c.opt.CheckLocalhost {
			continue
		}
		if re.MatchString(u) {
			return true
		}
	}
	for _, re := range c.opt.IgnoreURLs {
		if re.MatchString(u) {
			return true
		}
	}
	return false
}

func (c *checker) links(ctx context.Context) {
	s := c.s
	// a page linked only from the menu of a page that isn't checked, such as
	// one drawn in the browser, is not an orphan
	for _, p := range s.Targets() {
		for _, l := range p.Links {
			if t := s.Resolve(p, l.Href); t.Kind == crawl.KindInternal && t.Page != nil && t.Page.Key != p.Key {
				c.inbound[t.Page.Key] = true
			}
		}
	}
	for _, p := range s.Pages {
		if p.Err != "" {
			continue
		}
		for _, l := range p.Links {
			if l.Nav || l.Generated {
				// Site navigation and the lists a generator writes (Docsy
				// section pages) are not checked, but a page they link to
				// is not an orphan.
				if t := s.Resolve(p, l.Href); t.Kind == crawl.KindInternal && t.Page != nil && t.Page.Key != p.Key {
					c.inbound[t.Page.Key] = true
				}
				continue
			}
			file := fileOf(p)
			from := p
			if l.From != "" {
				// Written in a partial: reported where it is written. Inlined
				// includes (Hugo, MkDocs snippets, AsciiDoc) resolve from the
				// including page, as readers see them; MDX imports resolve from
				// the partial's own folder, as Docusaurus does.
				file = l.From
				if l.Conditional {
					c.conditional[fileLine{file, l.Line}] = true
				}
				if l.FromModule {
					rel, err := filepath.Rel(s.Content, l.From)
					if err != nil {
						rel = l.From
					}
					from = &model.Page{Key: p.Key, Path: filepath.ToSlash(rel), Anchors: p.Anchors, URL: p.URL, FinalURL: p.FinalURL}
				}
			}
			if l.Reference && l.TextLine > 0 && l.TextLine != l.Line {
				k := fileLine{file, l.Line}
				c.refText[k] = append(c.refText[k], l.TextLine)
			}
			c.link(p, from, l, file)
		}
	}
	c.repoDocs()
	c.checkExternal(ctx)
	c.markdownCopies(ctx)
	// orphans
	entries := map[string]bool{"/": true}
	for _, k := range c.opt.EntryKeys {
		entries[k] = true
	}
	if s.Base != nil {
		entries[crawl.NormalizeURL(s.Base)] = true
	}
	if s.Nav != nil {
		s.Nav.Walk(func(n *crawl.NavEntry, _ int, _ *crawl.NavEntry) {
			if n.Key != "" {
				c.inbound[n.Key] = true
			}
		})
	}
	for _, p := range s.Pages {
		if p.Err != "" || p.Draft || entries[p.Key] || c.inbound[p.Key] {
			continue
		}
		hint := "Link to it from a related page or add it to the navigation."
		if s.Nav != nil && !s.Nav.Explicit {
			hint = "Link to it from a related page, or add an index page to its folder so it gets a section listing."
		}
		c.e.Add("page-orphan", fileOf(p), 1, 0, "", "No page or navigation entry links to this page", hint)
	}
	// duplicate slugs
	keys := make([]string, 0, len(s.Duplicates))
	for k := range s.Duplicates {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		files := s.Duplicates[k]
		for _, f := range files {
			others := without(files, f)
			c.e.Add("page-duplicate-slug", f, 1, 0, k, fmt.Sprintf("Publishes to %s, as does %s", k, strings.Join(others, ", ")), "Rename one file or set a distinct slug in front matter.")
		}
	}
	// missing includes
	for _, p := range s.Pages {
		for _, inc := range p.Includes {
			if inc.Path == "" && !strings.Contains(inc.Target, "{") && !strings.HasPrefix(inc.Target, "@") {
				c.e.Add("include-missing", fileOf(p), inc.Line, 0, inc.Target, fmt.Sprintf("Included file %q does not exist", inc.Target), "")
			}
		}
	}
}

func without(ss []string, x string) []string {
	var out []string
	for _, s := range ss {
		if s != x {
			out = append(out, s)
		}
	}
	return out
}

func (c *checker) link(p, from *model.Page, l model.Link, file string) {
	s := c.s
	href := strings.TrimSpace(l.Href)
	if href == "" {
		c.e.Add("link-empty", file, l.Line, l.Column, "", "Link has an empty target", "Add the destination or remove the link.")
		return
	}
	if c.ignoredHref(href) {
		c.notFetched(href, NotFetchedIgnoreHrefs)
		return
	}
	if l.Image && strings.TrimSpace(l.Text) == "" && !l.Decorative {
		c.e.Add("image-missing-alt", file, l.Line, l.Column, href, "Image has no alt text", "Describe what the image shows, for screen readers and agents. For a decorative image, set alt=\"\" in HTML.")
	}
	t := s.Resolve(from, href)
	if s.Policy != nil && s.Policy.SkipsLink(linkForms(s, href, t)...) {
		if t.Kind == crawl.KindExternal {
			c.notFetched(t.URL, NotFetchedPolicy)
		}
		// the project's link checker never checks this link; it still links
		if t.Page != nil && t.Page.Key != p.Key {
			c.inbound[t.Page.Key] = true
		}
		return
	}
	if t.Fragment != "" && c.ignoredFragment(t.Fragment) {
		t.Fragment = ""
	}
	missingRule, caseRule := "link-missing-file", "link-case-mismatch"
	if l.Image {
		missingRule, caseRule = "image-missing", "image-case-mismatch"
	}
	switch t.Kind {
	case crawl.KindOther:
		if t.Version != "" {
			c.e.Add("link-other-version", file, l.Line, l.Column, href, fmt.Sprintf("Links to version %s, which the site serves but this run doesn't read, so the link isn't checked", t.Version),
				"Read that version too (mounts), or link to the version this run reads.")
		}
		return
	case crawl.KindAnchor:
		if !hasAnchor(p.Anchors, t.Fragment) {
			c.e.Add("link-missing-anchor", file, l.Line, l.Column, href, fmt.Sprintf("No heading or element with id %q on this page", t.Fragment), suggestAnchor(p.Anchors, t.Fragment))
			c.mayWrite(file, l.Line, href, p)
		}
	case crawl.KindInternal, crawl.KindAsset:
		if !t.Exists {
			if s.Mode == crawl.Live && t.URL != "" {
				c.external[t.URL] = append(c.external[t.URL], extRef{file, l.Line, l.Column, href, t.Fragment, l.Image, true})
				return
			}
			what := "a page or file"
			if l.Image {
				what = "an image"
			}
			if t.VersionRetired {
				c.e.Add(missingRule, file, l.Line, l.Column, href, fmt.Sprintf("Links to version %s of the docs, which isn't among the versions the site serves: %s", t.Version, href),
					fmt.Sprintf("Link to a version the site serves (versions.published: %s). If the site still serves %s, add it to versions.published.", listSome(t.Versions, 6), t.Version))
				return
			}
			c.e.Add(missingRule, file, l.Line, l.Column, href, fmt.Sprintf("Links to %s that does not exist: %s", what, href), c.suggestPage(t))
			return
		}
		if t.CaseMismatch {
			c.e.Add(caseRule, file, l.Line, l.Column, href, fmt.Sprintf("%s only matches %s when case is ignored", href, t.Actual), "Match the file name's case exactly; Linux servers and CI are case-sensitive.")
		}
		if t.Page == nil {
			return
		}
		c.inbound[t.Page.Key] = c.inbound[t.Page.Key] || t.Page.Key != p.Key
		if t.Page.NotFound() {
			msg := fmt.Sprintf("%s returns %d", t.URL, t.Page.Status)
			if t.Page.SoftNotFound {
				msg = fmt.Sprintf("%s answers %d with a not-found page", t.URL, t.Page.Status)
			}
			c.e.Add(missingRule, file, l.Line, l.Column, href, msg, "Update the link to the page's new address, or remove it.")
			return
		}
		if t.ViaAlias {
			c.e.Add("link-redirect", file, l.Line, l.Column, href, fmt.Sprintf("%s is an alias or redirect for %s", href, t.Page.Key), "Link to the canonical page to avoid a redirect hop.")
		}
		if t.Page.NotChecked != "" {
			return // published, but not read: its anchors and navigation entry are not known
		}
		if t.Fragment != "" && !hasAnchor(t.Page.Anchors, t.Fragment) {
			c.e.Add("link-missing-anchor", file, l.Line, l.Column, href, fmt.Sprintf("%s has no heading or element with id %q", fileOf(t.Page), t.Fragment), suggestAnchor(t.Page.Anchors, t.Fragment))
			c.mayWrite(file, l.Line, href, t.Page)
		}
		if s.Nav != nil && s.Nav.Explicit && !s.Nav.Contains(t.Page.Key) && !t.Page.Draft {
			c.e.Add("link-not-in-nav", file, l.Line, l.Column, href, fmt.Sprintf("Links to %s, which is not in the navigation (%s)", fileOf(t.Page), s.Nav.Source), "Add the page to the navigation, or link to a page that is.")
		}
	case crawl.KindExternal:
		if _, err := url.Parse(href); err != nil {
			c.e.Add("link-malformed", file, l.Line, l.Column, href, fmt.Sprintf("%s is not a valid URL: %s", href, shortErr(err.Error())), "Fix the typo; a stray backslash or space is the usual cause.")
			return
		}
		switch {
		case c.opt.Offline:
			c.notFetched(t.URL, NotFetchedOffline)
			return
		case c.ignoredURL(t.URL):
			c.notFetched(t.URL, NotFetchedIgnored)
			return
		}
		c.external[t.URL] = append(c.external[t.URL], extRef{file, l.Line, l.Column, href, t.Fragment, l.Image, false})
	}
}

// linkForms are the ways a project's link-check exclusions may name a link:
// as written, as the route and fragment it resolves to, and as a full URL.
func linkForms(s *crawl.Site, href string, t crawl.Target) []string {
	forms := []string{href}
	switch t.Kind {
	case crawl.KindInternal, crawl.KindAsset, crawl.KindAnchor:
		k := t.Key
		if t.Page != nil {
			k = t.Page.Key
		}
		if t.Fragment != "" {
			k += "#" + t.Fragment
		}
		forms = append(forms, k)
		if s.Base != nil {
			forms = append(forms, strings.TrimSuffix(s.Base.String(), "/")+k)
		}
	case crawl.KindExternal:
		u := t.URL
		if t.Fragment != "" {
			u += "#" + t.Fragment
		}
		forms = append(forms, u)
	}
	return forms
}

func hasAnchor(anchors map[string]bool, frag string) bool {
	if anchors[frag] {
		return true
	}
	if f, err := url.PathUnescape(frag); err == nil && anchors[f] {
		return true
	}
	return frag == "top"
}

// suggestAnchor names the closest existing anchor, if any is close.
func suggestAnchor(anchors map[string]bool, frag string) string {
	best, bestD := "", 1<<30
	for a := range anchors {
		if d := levenshtein(strings.ToLower(a), strings.ToLower(frag)); d < bestD || (d == bestD && a < best) {
			best, bestD = a, d
		}
	}
	if best != "" && bestD <= max(2, len(frag)/3) {
		return fmt.Sprintf("Did you mean #%s?", best)
	}
	return "Check the heading text; anchors are generated from it."
}

func (c *checker) suggestPage(t crawl.Target) string {
	want := path.Base(strings.TrimSuffix(t.URL, "/"))
	if want == "" || want == "." || want == "/" {
		want = path.Base(t.Key)
	}
	if crawl.IsSourceExt(path.Ext(want)) {
		want = strings.TrimSuffix(want, path.Ext(want)) // a file name: compare without .md
	}
	if want == "" || want == "/" || want == "." {
		// the site root has no name to compare
		return "Fix the path, or remove the link if the page was deleted."
	}
	best, bestD := "", 1<<30
	for _, p := range c.s.Pages {
		name := path.Base(p.Key)
		if d := levenshtein(strings.ToLower(name), strings.ToLower(want)); d < bestD || (d == bestD && fileOf(p) < best) {
			best, bestD = fileOf(p), d
		}
	}
	if best != "" && bestD <= max(2, len(want)/3) && bestD < len([]rune(want)) {
		return "Did you mean " + best + "?"
	}
	return "Fix the path, or remove the link if the page was deleted."
}

func levenshtein(a, b string) int {
	if a == b {
		return 0
	}
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// checkExternal fetches every distinct external URL once, with the client's
// per-host limits, retries and cache.
func (c *checker) checkExternal(ctx context.Context) {
	if len(c.external) == 0 || c.opt.Client == nil {
		return
	}
	urls := make([]string, 0, len(c.external))
	for u := range c.external {
		urls = append(urls, u)
	}
	sort.Strings(urls)
	needBody := map[string]bool{}
	if c.opt.ExternalAnchor {
		for _, u := range urls {
			for _, r := range c.external[u] {
				if r.fragment != "" && !r.internal && checkableFragment(u, r.fragment) && !c.ignoredFragment(r.fragment) {
					needBody[u] = true
				}
			}
		}
	}
	results := make([]*fetch.Response, len(urls))
	raws := make([]*fetch.Response, len(urls)) // GitHub: the raw Markdown a page's anchors come from
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	jobs := make(chan int)
	for w := 0; w < 16; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				switch raw, gh := githubRaw(urls[i]); {
				case needBody[urls[i]] && gh:
					// GitHub adds heading ids in the browser: read them from the Markdown
					results[i] = c.opt.Client.Check(ctx, urls[i])
					if raw != "" && results[i].OK() {
						raws[i] = c.opt.Client.Get(ctx, raw)
					}
				case needBody[urls[i]]:
					results[i] = c.opt.Client.Get(ctx, urls[i])
				default:
					results[i] = c.opt.Client.Check(ctx, urls[i])
				}
				mu.Lock()
				done++
				d := done
				mu.Unlock()
				if c.opt.Progress != nil {
					c.opt.Progress(d, len(urls))
				}
			}
		}()
	}
	for i := range urls {
		if ctx.Err() != nil {
			break
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for i, u := range urls {
		r := results[i]
		if r == nil {
			continue
		}
		c.fetched(u, r)
		var anchors map[string]bool
		hidden := ""                // why anchors may be missing from the HTML
		var moved map[string]string // anchors a script on the page forwards elsewhere
		if _, gh := githubRaw(u); gh {
			if rr := raws[i]; rr != nil && rr.OK() {
				anchors = githubAnchors(rr.Body)
			}
		} else if needBody[u] && r.OK() && strings.Contains(strings.ToLower(r.ContentType), "html") {
			page := parse.HTML(r.Body)
			anchors, hidden, moved = page.Anchors, page.AnchorsHidden, page.AnchorRedirects
		}
		for _, ref := range c.external[u] {
			c.classify(u, r, ref, anchors, hidden, moved)
		}
	}
}

// codeHostFragment matches line anchors and generated ids that code hosts
// add with scripts.
var codeHostFragment = regexp.MustCompile(`^(L\d+|issuecomment-|diff-|:~:)`)

// checkableFragment reports whether a fragment on external URL u names an
// element that can be looked for. Fragments that hold an app's state
// (#config=..., #heading=h.x, #/route, #!/route) are not element ids, and
// GitHub's #readme is the README box on a repository page.
func checkableFragment(u, f string) bool {
	if codeHostFragment.MatchString(f) || strings.ContainsAny(f, "=&") || strings.HasPrefix(f, "/") || strings.HasPrefix(f, "!") {
		return false
	}
	if f == "readme" {
		if _, gh := githubRaw(u); gh {
			return false
		}
	}
	return true
}

// classify reports what fetching u found for one link to it. anchors are the
// ids on the fetched page, and hidden says why some may be added in the
// browser instead (an anchor script): a missing anchor is then unverified,
// not broken. moved are the old anchors a script on the page forwards to a
// new address: one it lists has moved, and one it doesn't list lands on the
// script's fallback page.
func (c *checker) classify(u string, r *fetch.Response, ref extRef, anchors map[string]bool, hidden string, moved map[string]string) {
	add := func(rule, msg, hint string) {
		if r.FromCache {
			// say when a result is not from now, so it isn't taken for one
			msg += fmt.Sprintf(" (docsbot's cache, fetched %s; --no-cache fetches it again)", r.FetchedAt.UTC().Format("2006-01-02"))
		}
		if ref.internal {
			switch rule {
			case "link-external-broken":
				rule = "link-missing-file"
				if ref.image {
					rule = "image-missing"
				}
			case "link-external-redirect":
				rule = "link-redirect"
			}
		}
		c.e.Add(rule, ref.file, ref.line, ref.col, ref.href, msg, hint)
	}
	c.staleCache(u, r, ref)
	switch {
	case r.Status == 404 || r.Status == 410:
		add("link-external-broken", fmt.Sprintf("%s returns %d", u, r.Status), "Update the link to the page's new address, or remove it.")
	case r.Status >= 500:
		add("link-external-server-error", fmt.Sprintf("%s returns %d (after %d retries)", u, r.Status, r.Retried), "Often temporary; the scheduled full run will confirm.")
	case (r.Status == 401 || r.Status == 403) && !ref.internal && c.sameHost(u):
		// The docs site's own product pages (dashboards, settings) need a
		// login. The docs pages on this host were fetched, so this is not
		// bot protection, and a link checker can never verify them.
	case r.Status == 401 || r.Status == 403 || r.Status == 429 || r.Status == 999:
		add("link-external-unverified", fmt.Sprintf("%s refused an automated check (%d)", u, r.Status), "Bot protection, not necessarily a broken link. Open it in a browser to confirm.")
	case r.Status == 0 && r.Timeout():
		add("link-external-timeout", fmt.Sprintf("%s timed out", u), "Check the URL; the site may be slow or down.")
	case r.Status == 0:
		add("link-external-timeout", fmt.Sprintf("%s could not be reached: %s", u, shortErr(r.Err)), "Check the host name; DNS or the connection failed.")
	case r.Status >= 400:
		add("link-external-unverified", fmt.Sprintf("%s returns %d", u, r.Status), "Unusual status for a link check; verify by hand.")
	default:
		switch {
		case len(r.Chain) == 0 || trivialRedirect(u, r.FinalURL) || harmlessRedirect(u, r.FinalURL):
		case lostPage(u, r.FinalURL):
			add("link-external-lost", fmt.Sprintf("%s redirects to %s, a home page or section index, not the page linked to", u, r.FinalURL), "The page was probably removed. Find where its content went, or remove the link.")
		case r.Chain[0].Status == 301 || r.Chain[0].Status == 308:
			msg := fmt.Sprintf("%s permanently redirects to %s", u, r.FinalURL)
			if len(r.Chain) > 1 {
				msg = fmt.Sprintf("%s redirects %d times, ending at %s", u, len(r.Chain), r.FinalURL)
			}
			add("link-external-redirect", msg, "Update the link to the final URL.")
		}
		if anchors != nil && ref.fragment != "" && checkableFragment(u, ref.fragment) && !c.ignoredFragment(ref.fragment) && !hasAnchor(anchors, ref.fragment) {
			switch to, ok := moved[ref.fragment]; {
			case ok:
				add("link-external-redirect", fmt.Sprintf("%s#%s is forwarded by a script on the page to %s", u, ref.fragment, to), "Update the link to the section's new address.")
			case len(moved) > 0:
				add("link-external-anchor", fmt.Sprintf("%s has no element with id %q, and the script that forwards the page's old anchors doesn't list it, so readers land on the script's fallback page", u, ref.fragment), "Find the section's new address, or link to the page without the anchor.")
			case hidden != "":
				add("link-external-unverified", fmt.Sprintf("%s has no element with id %q in its HTML, but %s", u, ref.fragment, hidden), "Open the link in a browser to check the section is there.")
			default:
				add("link-external-anchor", fmt.Sprintf("%s has no element with id %q", u, ref.fragment), "The section may have been renamed.")
			}
		}
	}
}

// staleCache reports a link that fails now but that the project's link cache
// records as passing: the project's link checker reads the cached pass and
// won't report it until the entry expires.
func (c *checker) staleCache(u string, r *fetch.Response, ref extRef) {
	failed := r.Status == 404 || r.Status == 410 || (r.Status == 0 && !r.Timeout())
	if !failed || c.s.LinkCache == nil {
		return
	}
	e, ok := c.s.LinkCache.Lookup(u)
	if !ok || !e.Passed() {
		return
	}
	now := fmt.Sprintf("returns %d", r.Status)
	if r.Status == 0 {
		now = "could not be reached (" + shortErr(r.Err) + ")"
	}
	if r.FromCache {
		now = strings.Replace(now, "returns", "returned", 1) + " when docsbot fetched it on " + r.FetchedAt.UTC().Format("2006-01-02")
	} else {
		now += " live"
	}
	cached := fmt.Sprintf("%d", e.Status)
	if !e.When.IsZero() {
		cached += " on " + e.When.UTC().Format("2006-01-02")
	}
	c.e.Add("link-cache-stale", ref.file, ref.line, ref.col, ref.href,
		fmt.Sprintf("%s %s, but %s records it as passing (%s)", u, now, c.s.LinkCache.File, cached),
		fmt.Sprintf("The project's link check reads the cached result, so it won't report this link until the entry expires. Fix the link, then remove its entry from %s.", c.s.LinkCache.File))
}

// markdownCopies checks the links in the Markdown copies llms.txt lists, on
// a live site: agents read the copies and follow their links as written.
func (c *checker) markdownCopies(ctx context.Context) {
	if c.s.Mode != crawl.Live || c.opt.Client == nil || c.opt.Offline || !c.s.LLMSTxt.Found {
		return
	}
	if _, on := c.e.Policy.Enabled("markdown-copy-link-broken"); !on {
		return
	}
	copies := mdcopy.Copies(c.s.LLMSTxt.Location, c.s.LLMSTxt.Links)
	if len(copies) == 0 {
		return
	}
	c.mdcopies = mdcopy.Check(ctx, c.opt.Client, copies, LiveRoutes(c.s, copies))
	for _, l := range c.mdcopies.Broken {
		style := ""
		if l.Reference {
			style = " (reference-style)"
		}
		c.e.Add("markdown-copy-link-broken", l.Copy, l.Line, l.Column, l.Href,
			fmt.Sprintf("%s%s resolves to %s, which returns %d", l.Href, style, l.URL, l.Status),
			"Agents follow the copy's links as written. Point them at published URLs: a file link the source keeps (page.md) resolves next to the copy, where nothing is published.")
	}
}

// LiveRoutes are the URLs a live site publishes: the pages crawled, where
// they ended up, the sitemap, and the Markdown copies.
func LiveRoutes(s *crawl.Site, copies []string) mdcopy.Routes {
	r := mdcopy.Routes{}
	r.Add(s.Sitemap...)
	r.Add(copies...)
	for _, p := range s.Pages {
		if p.Err == "" {
			r.Add(p.URL, p.FinalURL)
			r.Add(p.Aliases...)
		}
	}
	return r
}

// sameHost reports whether u is on the docs site's own host, ignoring www.
func (c *checker) sameHost(u string) bool {
	if c.s.Base == nil || c.s.Base.Host == "" {
		return false
	}
	pu, err := url.Parse(u)
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(strings.ToLower(pu.Host), "www."), strings.TrimPrefix(strings.ToLower(c.s.Base.Host), "www."))
}

func shortErr(s string) string {
	if i := strings.LastIndex(s, ": "); i >= 0 {
		return s[i+2:]
	}
	return s
}

// locale matches a path segment that may name a language or region: en,
// in, en-us, pt-br, zh-hans.
var locale = regexp.MustCompile(`^[a-z]{2}([-_][a-z]{2,4})?$`)

// languages are the ISO 639-1 language codes, so a segment such as /en/ or
// /pt-br/ can be told from a two-letter page name such as /ok.
var languages = map[string]bool{}

func init() {
	for _, l := range strings.Fields(`aa ab ae af ak am an ar as av ay az ba be bg bh bi bm bn bo br bs ca ce ch co cr cs cu cv cy
da de dv dz ee el en eo es et eu fa ff fi fj fo fr fy ga gd gl gn gu gv ha he hi ho hr ht hu hy hz ia id ie ig ii ik
io is it iu ja jv ka kg ki kj kk kl km kn ko kr ks ku kv kw ky la lb lg li ln lo lt lu lv mg mh mi mk ml mn mr ms mt
my na nb nd ne ng nl nn no nr nv ny oc oj om or os pa pi pl ps pt qu rm rn ro ru rw sa sc sd se sg si sk sl sm sn so
sq sr ss st su sv sw ta te tg th ti tk tl tn to tr ts tt tw ty ug uk ur uz ve vi vo wa wo xh yi yo za zh zu`) {
		languages[l] = true
	}
}

// pathSegs splits a URL path into its lowercase segments.
func pathSegs(p string) []string {
	var out []string
	for _, s := range strings.Split(strings.ToLower(p), "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// withoutLanguage drops the language segments a site puts in front of a
// path: /en/, /pt-br/.
func withoutLanguage(segs []string) []string {
	for len(segs) > 0 && locale.MatchString(segs[0]) && languages[segs[0][:2]] {
		segs = segs[1:]
	}
	return segs
}

// harmlessRedirect reports a redirect that needs no change to the link: a
// site that puts the reader's language or region in front of the same path
// (/blog/post to /in/en/blog/post), or a link to a site's home page, which
// goes wherever the site sends its readers now.
func harmlessRedirect(from, to string) bool {
	a, err1 := url.Parse(from)
	b, err2 := url.Parse(to)
	if err1 != nil || err2 != nil || !strings.EqualFold(stripWWW(a.Host), stripWWW(b.Host)) {
		return false
	}
	fs, ts := pathSegs(a.Path), pathSegs(b.Path)
	if len(fs) == 0 {
		return true
	}
	extra := len(ts) - len(fs)
	if extra <= 0 || strings.Join(ts[extra:], "/") != strings.Join(fs, "/") {
		return false
	}
	for _, s := range ts[:extra] {
		if !locale.MatchString(s) {
			return false
		}
	}
	return true
}

// indexSegs are the section indexes a site sends readers of a removed page to.
var indexSegs = map[string]bool{"blog": true, "news": true, "articles": true, "posts": true, "docs": true, "documentation": true, "resources": true, "learn": true, "help": true, "support": true, "community": true}

// lostPage reports a link to a specific page that now ends at a home page or
// a section index (/blog/), in any language: the page was probably removed.
func lostPage(from, to string) bool {
	a, err1 := url.Parse(from)
	b, err2 := url.Parse(to)
	if err1 != nil || err2 != nil {
		return false
	}
	fs, ts := withoutLanguage(pathSegs(a.Path)), withoutLanguage(pathSegs(b.Path))
	if len(fs) == 0 || len(ts) >= len(fs) {
		return false
	}
	return len(ts) == 0 || (len(ts) == 1 && indexSegs[ts[0]])
}

func stripWWW(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }

// trivialRedirect ignores http to https, trailing-slash and www redirects.
func trivialRedirect(from, to string) bool {
	a, err1 := url.Parse(from)
	b, err2 := url.Parse(to)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(a.Host, "www."), strings.TrimPrefix(b.Host, "www.")) &&
		strings.TrimSuffix(a.Path, "/") == strings.TrimSuffix(b.Path, "/") && a.RawQuery == b.RawQuery
}

func (c *checker) navigation() {
	nav := c.s.Nav
	if nav == nil {
		return
	}
	nav.Walk(func(n *crawl.NavEntry, _ int, _ *crawl.NavEntry) {
		if n.Missing {
			c.e.Add("nav-missing-target", n.File, n.Line, 0, n.Target, fmt.Sprintf("Navigation entry %q points to %s, which does not exist", n.Title, n.Target), "Fix the path or remove the entry.")
		}
	})
}
