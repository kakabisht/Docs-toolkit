package crawl

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"gopkg.in/yaml.v3"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// LinkPolicy is the project's own link-check policy: links its link checker
// never checks, and pages whose links it doesn't check (old blog posts, for
// example). docsbot reads it from the lychee and htmltest configurations, the
// link_check_exclude_path front matter key and the links.skip_pages setting,
// so findings on those pages can be reported apart from the rest.
type LinkPolicy struct {
	Sources []string         // files and settings the rules came from
	Exclude []*regexp.Regexp // links never checked (lychee exclude)
	pages   []pageRule
}

type pageRule struct {
	source string
	re     *regexp.Regexp // site-relative path (blog/2019/post/), or the build output path for lychee
	lychee bool
	glob   string // path relative to the content root (links.skip_pages)
	// pages matching glob are skipped once their date is before this
	// (links.skip_older_than)
	before time.Time
}

// AgeRule skips the links of pages matching Glob once their front matter
// date is older than MaxAge.
type AgeRule struct {
	Glob   string
	MaxAge time.Duration
	Label  string // how the rule is named in findings and notes
}

// SkipsPage returns where the rule that excludes p's links comes from, or ""
// when the project checks p's links.
func (lp *LinkPolicy) SkipsPage(p *model.Page) string {
	if lp == nil {
		return ""
	}
	site := strings.TrimPrefix(p.Key, "/")
	if site != "" {
		site += "/"
	}
	built := "/public" + strings.TrimSuffix(p.Key, "/") + "/index.html"
	for _, r := range lp.pages {
		switch {
		case !r.before.IsZero():
			if p.Path != "" && Match(r.glob, p.Path) {
				if d, ok := PageDate(p); ok && d.Before(r.before) {
					return r.source
				}
			}
		case r.glob != "":
			if p.Path != "" && Match(r.glob, p.Path) {
				return r.source
			}
		case r.lychee:
			if r.re.MatchString(built) {
				return r.source
			}
		default:
			if r.re.MatchString(site) {
				return r.source
			}
		}
	}
	return ""
}

// SkipsLink reports whether the project's link checker never checks a link,
// given the forms it can take: as written, and resolved.
func (lp *LinkPolicy) SkipsLink(forms ...string) bool {
	if lp == nil {
		return false
	}
	for _, re := range lp.Exclude {
		for _, f := range forms {
			if f != "" && re.MatchString(f) {
				return true
			}
		}
	}
	return false
}

// loadPolicy reads the project's link-check policy when project is set, and
// adds the links.skip_pages and links.skip_older_than settings.
func (s *Site) loadPolicy(opt LocalOptions, project bool) {
	skipPages := opt.SkipPages
	if project {
		switch lc, err := loadLinkCache(s.Root, opt.LinkCacheFile); {
		case err != nil:
			s.Notes = append(s.Notes, fmt.Sprintf("the project's link cache could not be read, so cached results are not compared with live ones: %v", err))
		case lc != nil:
			s.LinkCache = lc
		}
	}
	lp := &LinkPolicy{}
	var bad []string
	add := func(source string, pats []string, lychee bool) int {
		n := 0
		for _, p := range pats {
			re, err := regexp.Compile(p)
			if err != nil {
				bad = append(bad, fmt.Sprintf("%s: %q", source, p))
				continue
			}
			lp.pages = append(lp.pages, pageRule{source: source, re: re, lychee: lychee})
			n++
		}
		return n
	}
	seenEx := map[string]bool{}
	lycheeFiles := []string{"lychee.toml", ".lychee.toml", "lychee.base.toml"}
	if !project {
		lycheeFiles = nil
	}
	for _, f := range lycheeFiles {
		b, err := os.ReadFile(filepath.Join(s.Root, f))
		if err != nil {
			continue
		}
		var conf struct {
			Exclude     []string `toml:"exclude"`
			ExcludePath []string `toml:"exclude_path"`
		}
		if _, err := toml.Decode(string(b), &conf); err != nil {
			continue
		}
		n := add(f, conf.ExcludePath, true)
		for _, p := range conf.Exclude {
			if seenEx[p] {
				continue
			}
			seenEx[p] = true
			if re, err := regexp.Compile(p); err == nil {
				lp.Exclude = append(lp.Exclude, re)
				n++
			} else {
				bad = append(bad, fmt.Sprintf("%s: %q", f, p))
			}
		}
		if n > 0 {
			lp.Sources = append(lp.Sources, f)
		}
	}
	if project {
		if conf, f := readHTMLTest(s.Root); conf != nil {
			// IgnoreDirs are folders of the built site htmltest doesn't
			// check; IgnoreURLs are links it never checks
			n := add(f, conf.IgnoreDirs, false)
			for _, p := range conf.IgnoreURLs {
				if seenEx[p] {
					continue
				}
				seenEx[p] = true
				if re, err := regexp.Compile(p); err == nil {
					lp.Exclude = append(lp.Exclude, re)
					n++
				} else {
					bad = append(bad, fmt.Sprintf("%s: %q", f, p))
				}
			}
			if n > 0 {
				lp.Sources = append(lp.Sources, f)
			}
		}
	}
	for _, p := range s.Pages {
		if !project {
			break
		}
		pats := stringList(p.FrontMatter["link_check_exclude_path"])
		if len(pats) > 0 && add(p.RepoPath+" (link_check_exclude_path)", pats, false) > 0 {
			lp.Sources = append(lp.Sources, p.RepoPath+" (link_check_exclude_path)")
		}
	}
	for _, g := range skipPages {
		lp.pages = append(lp.pages, pageRule{source: "links.skip_pages", glob: g})
	}
	if len(skipPages) > 0 {
		lp.Sources = append(lp.Sources, "links.skip_pages")
	}
	now := opt.Now
	if now.IsZero() {
		now = time.Now()
	}
	for _, a := range opt.SkipOlderThan {
		src := a.Label
		if src == "" {
			src = fmt.Sprintf("links.skip_older_than (%s, %s)", a.Glob, a.MaxAge)
		}
		lp.pages = append(lp.pages, pageRule{source: src, glob: a.Glob, before: now.Add(-a.MaxAge)})
		lp.Sources = append(lp.Sources, src)
	}
	if len(lp.Sources) == 0 {
		return
	}
	s.Policy = lp
	skipped := 0
	for _, p := range s.Pages {
		if lp.SkipsPage(p) != "" {
			skipped++
		}
	}
	sort.Strings(bad)
	note := fmt.Sprintf("following the project's link-check policy (%s): links matching its %d exclude patterns are not checked, and link findings on the %d pages it skips are reported as info", strings.Join(lp.Sources, ", "), len(lp.Exclude), skipped)
	if len(bad) > 0 {
		note += fmt.Sprintf("; %d patterns are not valid Go regular expressions and were left out (%s)", len(bad), strings.Join(bad[:min(len(bad), 3)], ", "))
	}
	s.Notes = append(s.Notes, note)
}

// PageDate returns a page's front matter date (date, else publishDate).
func PageDate(p *model.Page) (time.Time, bool) {
	for _, k := range []string{"date", "publishDate", "publishdate"} {
		switch v := p.FrontMatter[k].(type) {
		case time.Time:
			return v, true
		case string:
			for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
				if t, err := time.Parse(layout, strings.TrimSpace(v)); err == nil {
					return t, true
				}
			}
		}
	}
	return time.Time{}, false
}

// htmlTestConf is the part of an htmltest configuration docsbot follows.
type htmlTestConf struct {
	IgnoreURLs      []string `yaml:"IgnoreURLs"`
	IgnoreDirs      []string `yaml:"IgnoreDirs"`
	OutputDir       string   `yaml:"OutputDir"`
	OutputCacheFile string   `yaml:"OutputCacheFile"`
}

// htmlTestFiles are the names htmltest reads its configuration from.
var htmlTestFiles = []string{".htmltest.yml", ".htmltest.yaml", "htmltest.yml"}

// readHTMLTest reads the project's htmltest configuration, if it has one,
// and the file it came from.
func readHTMLTest(root string) (*htmlTestConf, string) {
	for _, f := range htmlTestFiles {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue
		}
		var conf htmlTestConf
		if err := yaml.Unmarshal(b, &conf); err != nil {
			continue
		}
		return &conf, f
	}
	return nil, ""
}

// caches are where htmltest keeps its cache of results: its output folder
// (tmp/.htmltest/refcache.json by default), and the copies projects commit
// so the cache survives between CI runs (Docsy sites keep it in data/ or
// static/).
func (c *htmlTestConf) caches() []string {
	dir, file := c.OutputDir, c.OutputCacheFile
	if dir == "" {
		dir = "tmp/.htmltest"
	}
	if file == "" {
		file = "refcache.json"
	}
	return []string{filepath.ToSlash(filepath.Join(dir, file)), "data/" + file, "static/" + file}
}
