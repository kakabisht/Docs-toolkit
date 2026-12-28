package readiness

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// SiteChecks are the checks of what a site serves besides its pages:
// robots.txt, an MCP server it tells agents about, the canonical URLs of
// its version copies, and whether its HTML keeps the code languages its
// Markdown declares.
func SiteChecks(s *crawl.Site) []Check {
	out := []Check{robotsCheck(s), mcpCheck(s)}
	if c, ok := versionCanonicals(s); ok {
		out = append(out, c)
	}
	if len(s.Scripted) > 0 {
		out = append(out, scriptedCheck(s))
	}
	var pairs []CodePair
	for _, p := range s.Pages {
		if p.HTMLCode != nil {
			pairs = append(pairs, CodePair{Key: p.Key, Source: p.CodeBlocks, HTML: p.HTMLCode})
		}
	}
	if len(pairs) > 0 {
		out = append(out, RenderedCodeCheck(pairs))
	}
	return out
}

// scriptedCheck scores the share of a live site's pages that can be read
// without running JavaScript, which many agents don't do.
func scriptedCheck(s *crawl.Site) Check {
	c := Check{ID: "content-without-javascript", Title: "Pages have their content without JavaScript", Weight: 2}
	read := 0
	for _, p := range s.Pages {
		if p.Err == "" {
			read++
		}
	}
	n, total := len(s.Scripted), len(s.Scripted)+read
	c.Score = float64(read) / float64(total)
	c.Status = grade3(c.Score, 1, 0.95)
	c.Message = fmt.Sprintf("%d of %d pages have no content without JavaScript", n, total)
	c.Fix = "Render these pages on the server or at build time, so their text is in the HTML that agents fetch."
	c.Examples = s.Scripted[:min(n, 5)]
	return c
}

func robotsCheck(s *crawl.Site) Check {
	c := Check{ID: "robots-txt", Title: "robots.txt guides crawlers and names the sitemap", Weight: 0.5, Score: 1, Status: Pass}
	r := s.Robots
	switch {
	case r == nil:
		c.Status, c.Message = Skip, "no robots.txt in the repository's static folders"
	case r.Generated != "":
		c.Status, c.Message = Skip, "the site writes robots.txt from "+r.Generated+"; check the live site"
	case !r.Found:
		c.Status, c.Score, c.Message = Warn, 0.5, "no robots.txt at "+r.Location
		c.Fix = "Serve a robots.txt with a Sitemap: line, so crawlers and agents find every page."
	case r.Directives == 0 && r.Sitemaps == 0:
		c.Status, c.Score = Warn, 0.5
		c.Message = r.Location + " has no directives and no Sitemap line (it may be an HTML page served at that address)"
		c.Fix = "Serve a plain-text robots.txt with User-agent rules and a Sitemap: line."
	case r.Sitemaps == 0:
		c.Message = fmt.Sprintf("%s has %d directives and no Sitemap line", r.Location, r.Directives)
		c.Fix = "Add a Sitemap: line, so crawlers find every page."
	default:
		c.Message = fmt.Sprintf("%s has %d directives and %d Sitemap lines", r.Location, r.Directives, r.Sitemaps)
	}
	return c
}

var (
	mcpWord = regexp.MustCompile(`(?i)\bMCP\b`)
	mcpHref = regexp.MustCompile(`(?i)^[a-z]+://[^/]*\bmcp\b|/mcp(/|$|\.json)|\.well-known/mcp`)
)

// mcpCheck reports whether the site tells agents about an MCP server: in
// llms.txt, or with a link on a page. It is not scored: many projects don't
// run one.
func mcpCheck(s *crawl.Site) Check {
	c := Check{ID: "mcp-server", Title: "The site tells agents about an MCP server", Weight: 0, Score: 1, Status: Pass}
	var where []string
	if s.LLMSTxt.Found {
		if mcpWord.MatchString(s.LLMSTxt.Text) {
			where = append(where, "llms.txt")
		}
		for _, l := range s.LLMSTxt.Links {
			if mcpHref.MatchString(l) {
				where = append(where, "llms.txt links to "+l)
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range s.Pages {
		for _, l := range p.Links {
			if mcpHref.MatchString(l.Href) && !seen[l.Href] {
				seen[l.Href] = true
				where = append(where, p.Key+" links to "+l.Href)
			}
		}
	}
	if len(where) == 0 {
		c.Status, c.Score = Warn, 0
		c.Message = "no MCP server named in llms.txt or linked from a page"
		c.Fix = "If the project runs an MCP server (a docs search server, for example), name its URL in llms.txt and on a page for agents."
		return c
	}
	sort.Strings(where)
	c.Message = "named in " + strings.Join(sample(where, 3), "; ")
	return c
}

// versionCanonicals finds numbered copies of a page that are their own
// canonical while a latest copy exists, with both copies in the sitemap: the
// copies compete in search results and in agents' indexes.
func versionCanonicals(s *crawl.Site) (Check, bool) {
	c := Check{ID: "version-canonicals", Title: "Version copies point their canonical at the latest copy", Weight: 0.5, Score: 1, Status: Pass}
	if s.Mode != crawl.Live || s.Versions == nil {
		return c, false
	}
	inSitemap := map[string]bool{}
	for _, u := range s.Sitemap {
		inSitemap[normURL(u)] = true
	}
	type copyOf struct {
		p *model.Page
		v crawl.Version
	}
	groups := map[string][]copyOf{}
	for _, p := range s.Pages {
		if v, ok := s.VersionOf(p); ok {
			// the same page in each version: the folder above the versions, and the path within
			k := path.Dir(v.Folder) + "\x00" + strings.Trim(v.Within, "/")
			groups[k] = append(groups[k], copyOf{p, v})
		}
	}
	var bad, versions []string
	seenV := map[string]bool{}
	pairs := 0
	for _, cs := range groups {
		var latest *model.Page
		for _, x := range cs {
			if latestName(x.v.Name) {
				latest = x.p
			}
		}
		if latest == nil || !inSitemap[normURL(pageURL(latest))] {
			continue
		}
		for _, x := range cs {
			if x.p == latest {
				continue
			}
			pairs++
			u := pageURL(x.p)
			self := x.p.Canonical == "" || normURL(x.p.Canonical) == normURL(u)
			if self && inSitemap[normURL(u)] {
				bad = append(bad, u)
				if !seenV[x.v.Name] {
					seenV[x.v.Name] = true
					versions = append(versions, x.v.Name)
				}
			}
		}
	}
	if pairs == 0 {
		return c, false
	}
	sort.Strings(bad)
	crawl.SortVersions(versions)
	c.Score = 1 - float64(len(bad))/float64(pairs)
	c.Message = fmt.Sprintf("%d of %d numbered copies point their canonical at the latest copy", pairs-len(bad), pairs)
	if len(bad) > 0 {
		c.Status = Warn
		c.Message = fmt.Sprintf("%d of %d numbered copies (versions %s) are their own canonical while a latest copy exists, and both are in the sitemap", len(bad), pairs, strings.Join(sample(versions, 5), ", "))
		c.Fix = "Set each numbered copy's <link rel=\"canonical\"> to its latest copy, or leave the numbered copies out of the sitemap."
		c.Examples = sample(bad, 5)
	}
	return c, true
}

func latestName(n string) bool {
	switch strings.ToLower(n) {
	case "latest", "stable", "current":
		return true
	}
	return false
}

func pageURL(p *model.Page) string {
	if p.FinalURL != "" {
		return p.FinalURL
	}
	return p.URL
}

func normURL(u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return u
	}
	return crawl.NormalizeURL(pu)
}

// CodePair is a page's code blocks as its Markdown declares them and as its
// HTML has them.
type CodePair struct {
	Key          string
	Source, HTML []model.CodeBlock
}

// RenderedCodeCheck compares the languages a page's Markdown declares with
// its HTML's: a highlighter that drops the language-* class leaves agents
// reading the HTML with untagged code. Pages whose two versions have a
// different number of blocks are left out.
func RenderedCodeCheck(pairs []CodePair) Check {
	c := Check{ID: "code-languages-html", Title: "The HTML keeps the code languages the Markdown declares", Weight: 1, Score: 1}
	declared, dropped := 0, 0
	var ex []string
	for _, p := range pairs {
		src, html := taggable(p.Source), taggable(p.HTML)
		if len(src) != len(html) {
			continue
		}
		n := 0
		for i := range src {
			if src[i].Lang == "" {
				continue
			}
			declared++
			if html[i].Lang == "" {
				dropped++
				n++
			}
		}
		if n > 0 {
			ex = append(ex, fmt.Sprintf("%s (%d)", p.Key, n))
		}
	}
	if declared == 0 {
		c.Status, c.Message = Skip, "no page's Markdown and HTML could be compared"
		return c
	}
	c.Score = 1 - float64(dropped)/float64(declared)
	c.Status = grade3(c.Score, 0.95, 0.8)
	c.Message = fmt.Sprintf("the HTML drops the language of %d of %d code blocks whose Markdown declares one", dropped, declared)
	if dropped > 0 {
		c.Fix = "Have the renderer keep the language: highlighters such as Shiki leave out the language-* class unless configured to add it (or a data-language attribute) to <pre> or <code>."
		c.Examples = sample(ex, 5)
	}
	return c
}

func taggable(cbs []model.CodeBlock) []model.CodeBlock {
	var out []model.CodeBlock
	for _, cb := range cbs {
		if cb.Taggable() {
			out = append(out, cb)
		}
	}
	return out
}
