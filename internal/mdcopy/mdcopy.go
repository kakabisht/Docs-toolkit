// Package mdcopy checks the links in a site's Markdown copies: the .md files
// that llms.txt lists for agents. An agent follows a link in a copy as
// written, so a link the source file keeps (overview.md) has to be a
// published URL too, not only a file in the repository.
package mdcopy

import (
	"context"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// Link is one link in a Markdown copy.
type Link struct {
	Copy      string `json:"copy"` // the copy's URL
	Line      int    `json:"line,omitempty"`
	Column    int    `json:"column,omitempty"`
	Href      string `json:"href"` // as written
	URL       string `json:"url"`  // resolved against the copy's URL
	Reference bool   `json:"reference,omitempty"`
	Status    int    `json:"status,omitempty"` // for a broken link: what its URL returns (0: unreachable)
}

// Result counts what was checked, so a reader can compare the numbers with
// a scan of their own.
type Result struct {
	Copies int      `json:"copies"`           // Markdown copies read
	Failed []string `json:"failed,omitempty"` // copies that could not be fetched
	// Links are the copies' links to the same site, by style; images and
	// links to a fragment of the same copy are not counted.
	Inline    int `json:"inline"`
	Reference int `json:"reference"`
	// MDInline and MDReference are the links whose path ends in .md: file
	// links a source file keeps.
	MDInline    int `json:"md_inline"`
	MDReference int `json:"md_reference"`
	// Fetched are the distinct link targets that are not published routes
	// and were fetched to see what they return.
	Fetched int    `json:"fetched"`
	Broken  []Link `json:"broken,omitempty"`
}

// BrokenBy counts the broken links by style.
func (r *Result) BrokenBy() (inline, reference int) {
	for _, l := range r.Broken {
		if l.Reference {
			reference++
		} else {
			inline++
		}
	}
	return
}

// Copies returns the Markdown copies among llms.txt links: .md URLs on the
// site's host, resolved against the llms.txt location.
func Copies(llmsLocation string, links []string) []string {
	base, err := url.Parse(llmsLocation)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, h := range links {
		ref, err := url.Parse(h)
		if err != nil {
			continue
		}
		u := base.ResolveReference(ref)
		u.Fragment = ""
		if !strings.EqualFold(u.Host, base.Host) || !isMarkdown(u.Path) {
			continue
		}
		if s := u.String(); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func isMarkdown(p string) bool {
	low := strings.ToLower(p)
	return strings.HasSuffix(low, ".md") || strings.HasSuffix(low, ".mdx")
}

// Routes is the set of URLs a site publishes: its pages, their Markdown
// copies and what its sitemap lists. Paths compare without a trailing slash
// or index.html, and never without .md: overview.md is not overview/.
type Routes map[string]bool

// Add adds published URLs.
func (r Routes) Add(us ...string) {
	for _, u := range us {
		if k := routeKey(u); k != "" {
			r[k] = true
		}
	}
}

// Has reports whether u is published.
func (r Routes) Has(u string) bool { return r[routeKey(u)] }

func routeKey(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	p := strings.TrimSuffix(u.Path, "/index.html")
	p = strings.TrimSuffix(p, "/")
	return strings.ToLower(u.Host) + p
}

// Check fetches each copy, reads its links and checks those to the same site
// against routes. A target that is not a route is fetched once to see what it
// returns: 404 and 410 are broken, anything that loads is fine. client's
// per-host limits and cache apply.
func Check(ctx context.Context, client *fetch.Client, copies []string, routes Routes) *Result {
	res := &Result{}
	type page struct {
		url   string
		links []Link
	}
	pages := make([]page, len(copies))
	var wg sync.WaitGroup
	var mu sync.Mutex
	work := make(chan int)
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				u := copies[i]
				r := client.Get(ctx, u)
				if !r.OK() {
					mu.Lock()
					res.Failed = append(res.Failed, u)
					mu.Unlock()
					continue
				}
				pages[i] = page{url: u, links: links(u, r.Body)}
			}
		}()
	}
	for i := range copies {
		if ctx.Err() != nil {
			break
		}
		work <- i
	}
	close(work)
	wg.Wait()
	sort.Strings(res.Failed)

	// targets that are not routes, fetched once each
	status := map[string]int{}
	for _, p := range pages {
		if p.url == "" {
			continue
		}
		res.Copies++
		for _, l := range p.links {
			if l.Reference {
				res.Reference++
			} else {
				res.Inline++
			}
			if isMarkdown(mustPath(l.URL)) {
				if l.Reference {
					res.MDReference++
				} else {
					res.MDInline++
				}
			}
			if !routes.Has(l.URL) {
				status[l.URL] = -1
			}
		}
	}
	targets := make([]string, 0, len(status))
	for u := range status {
		targets = append(targets, u)
	}
	sort.Strings(targets)
	res.Fetched = len(targets)
	work2 := make(chan string)
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range work2 {
				r := client.Check(ctx, u)
				mu.Lock()
				status[u] = r.Status
				mu.Unlock()
			}
		}()
	}
	for _, u := range targets {
		if ctx.Err() != nil {
			break
		}
		work2 <- u
	}
	close(work2)
	wg.Wait()
	for _, p := range pages {
		for _, l := range p.links {
			if s, ok := status[l.URL]; ok && (s == 404 || s == 410) {
				l.Status = s
				res.Broken = append(res.Broken, l)
			}
		}
	}
	return res
}

// links returns the links in a copy to its own site, resolved.
func links(copyURL string, body []byte) []Link {
	base, err := url.Parse(copyURL)
	if err != nil {
		return nil
	}
	var out []Link
	for _, l := range parse.Markdown(body).Links {
		h := strings.TrimSpace(l.Href)
		if l.Image || h == "" || strings.HasPrefix(h, "#") {
			continue
		}
		ref, err := url.Parse(h)
		if err != nil || (ref.Scheme != "" && ref.Scheme != "http" && ref.Scheme != "https") {
			continue
		}
		u := base.ResolveReference(ref)
		if !strings.EqualFold(u.Host, base.Host) {
			continue
		}
		u.Fragment, u.RawQuery = "", ""
		out = append(out, Link{Copy: copyURL, Line: l.Line, Column: l.Column, Href: h, URL: u.String(), Reference: l.Reference})
	}
	return out
}

func mustPath(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return path.Clean(u.Path)
}
