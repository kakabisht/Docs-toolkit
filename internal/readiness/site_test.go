package readiness

import (
	"net/url"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

func byID(cs []Check) map[string]Check {
	m := map[string]Check{}
	for _, c := range cs {
		m[c.ID] = c
	}
	return m
}

func liveSite(pages ...*model.Page) *crawl.Site {
	s := &crawl.Site{Mode: crawl.Live, Pages: pages}
	s.Base, _ = url.Parse("https://lumen.example.com/")
	s.Versions = crawl.LiveVersions(nil, nil, []crawl.PublishedVersions{{Route: "/docs/agent/:version/"}})
	for _, p := range pages {
		s.Sitemap = append(s.Sitemap, p.URL)
	}
	return s
}

func page(u string, canonical string) *model.Page {
	return &model.Page{URL: u, FinalURL: u, Key: strings.TrimPrefix(u, "https://"), Canonical: canonical, Title: "Install"}
}

// Two copies of a page, the latest and a numbered one, that are each their
// own canonical and both in the sitemap compete in search and in agents'
// indexes.
func TestVersionCanonicals(t *testing.T) {
	latest := "https://lumen.example.com/docs/agent/latest/install/"
	numbered := "https://lumen.example.com/docs/agent/3.17/install/"
	c := byID(SiteChecks(liveSite(page(latest, latest), page(numbered, numbered))))["version-canonicals"]
	if c.Status != Warn || !strings.Contains(c.Message, "3.17") {
		t.Errorf("self-canonical copies: %s: %s", c.Status, c.Message)
	}
	c = byID(SiteChecks(liveSite(page(latest, latest), page(numbered, latest))))["version-canonicals"]
	if c.Status != Pass {
		t.Errorf("numbered copy points at latest: %s: %s", c.Status, c.Message)
	}
}

func TestRobotsTxt(t *testing.T) {
	s := liveSite()
	s.Robots = &model.Robots{Location: "https://lumen.example.com/robots.txt", Found: true}
	if c := byID(SiteChecks(s))["robots-txt"]; c.Status != Warn || !strings.Contains(c.Message, "Sitemap") {
		t.Errorf("empty robots.txt: %s: %s", c.Status, c.Message)
	}
	s.Robots.Directives, s.Robots.Sitemaps = 2, 1
	if c := byID(SiteChecks(s))["robots-txt"]; c.Status != Pass {
		t.Errorf("robots.txt with a sitemap: %s: %s", c.Status, c.Message)
	}
	s.Robots = &model.Robots{Generated: "src/app/robots.ts"}
	if c := byID(SiteChecks(s))["robots-txt"]; c.Status != Skip {
		t.Errorf("generated robots.txt: %s: %s", c.Status, c.Message)
	}
}

func TestMCPServer(t *testing.T) {
	p := page("https://lumen.example.com/docs/agent/latest/install/", "")
	s := liveSite(p)
	c := byID(SiteChecks(s))["mcp-server"]
	if c.Status != Warn || c.Weight != 0 {
		t.Errorf("no MCP server: %s (weight %v): %s", c.Status, c.Weight, c.Message)
	}
	p.Links = append(p.Links, model.Link{Href: "https://lumen.mcp.example.ai/sse", Text: "MCP server"})
	if c := byID(SiteChecks(s))["mcp-server"]; c.Status != Pass || !strings.Contains(c.Message, "lumen.mcp.example.ai") {
		t.Errorf("an MCP server link: %s: %s", c.Status, c.Message)
	}
	s = liveSite()
	s.LLMSTxt = model.LLMSTxt{Found: true, Text: "# Lumen\n\n> Ask our MCP server at https://lumen.example.com/mcp\n"}
	if c := byID(SiteChecks(s))["mcp-server"]; c.Status != Pass {
		t.Errorf("llms.txt names an MCP server: %s: %s", c.Status, c.Message)
	}
}

// The Markdown declares a language that the site's HTML leaves out, as a
// highlighter that drops the language-* class does.
func TestRenderedCodeLanguages(t *testing.T) {
	p := page("https://lumen.example.com/docs/agent/latest/install/", "")
	p.CodeBlocks = []model.CodeBlock{{Lang: "yaml", Fenced: true}, {Lang: "bash", Fenced: true}, {Fenced: true}}
	p.HTMLCode = []model.CodeBlock{{Fenced: true}, {Lang: "bash", Fenced: true}, {Fenced: true}}
	c := RenderedCodeCheck([]CodePair{{Key: p.Key, Source: p.CodeBlocks, HTML: p.HTMLCode}})
	if c.Status == Pass || !strings.Contains(c.Message, "1 of 2") {
		t.Errorf("dropped language: %s: %s", c.Status, c.Message)
	}
	if c := byID(SiteChecks(liveSite(p)))["code-languages-html"]; c.Status == Pass || c.Status == Skip {
		t.Errorf("from a live Markdown twin: %s: %s", c.Status, c.Message)
	}
	if c := RenderedCodeCheck(nil); c.Status != Skip {
		t.Errorf("nothing to compare: %s", c.Status)
	}
}
