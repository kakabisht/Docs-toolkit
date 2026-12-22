package check

import (
	"fmt"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// redirectRules checks the site's own redirect rules (_redirects,
// netlify.toml, front matter redirects): a rule whose destination doesn't
// exist sends readers to a 404, and a forced rule (301!) over a page that
// exists hides that page. Rules whose destination is filled in from the
// request (:splat, :name) or that leave the site are not checked.
func (c *checker) redirectRules() {
	s := c.s
	if s.Mode != crawl.Local {
		return
	}
	root := &model.Page{Key: "/"}
	for _, r := range s.RedirectRules() {
		if placeholder(r.To) {
			continue
		}
		to, _, _ := strings.Cut(r.To, "?")
		if crawl.RouteKey(r.From) == crawl.RouteKey(to) {
			continue // a trailing slash or case rule
		}
		if r.Forced && !placeholder(r.From) {
			// a section index that holds only front matter is there for its
			// title in the menu: redirecting from it is the intent
			if pg := s.Page(crawl.RouteKey(r.From)); pg != nil && pg.NotChecked == "" && pg.Words > 0 {
				c.e.Add("redirect-shadows-page", r.File, r.Line, 0, r.From,
					fmt.Sprintf("The forced redirect from %s to %s hides %s, which is published at that address", r.From, r.To, fileOf(pg)),
					"Remove the page, or drop the ! so the page is served.")
			}
		}
		t := s.Resolve(root, to)
		switch t.Kind {
		case crawl.KindInternal, crawl.KindAsset:
		default:
			continue
		}
		if !t.Exists {
			c.e.Add("redirect-target-missing", r.File, r.Line, 0, r.To,
				fmt.Sprintf("The redirect from %s goes to %s, which does not exist", r.From, r.To), redirectHint(c.suggestPage(t)))
		}
	}
}

// placeholder reports a route with parts the server fills in: a * splat or a
// :name segment.
func placeholder(route string) bool {
	if i := strings.Index(route, "://"); i >= 0 {
		route = route[i+3:]
	}
	return strings.Contains(route, "*") || strings.Contains(route, "/:") || strings.HasPrefix(route, ":")
}

// redirectHint turns a link's hint into one for a redirect rule.
func redirectHint(h string) string {
	if strings.HasPrefix(h, "Did you mean") {
		return h
	}
	return "Point the rule at the page's new address, or remove the rule if the page is gone."
}
