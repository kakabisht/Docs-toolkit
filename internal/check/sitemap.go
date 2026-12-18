package check

import (
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

// sitemapNoIndex reports, once per sitemap file, the pages it lists that are
// marked noindex (a robots or googlebot meta tag). A sitemap asks search
// engines to index what it lists; the page asks them not to. Search Console
// reports these as "Submitted URL marked noindex". The pages are grouped by
// their first two folders, so a set of old versions reads as a few lines.
func (c *checker) sitemapNoIndex() {
	if c.s.Mode != crawl.Live || len(c.s.Sitemap) == 0 {
		return
	}
	listed := map[string]int{} // sitemap file -> URLs it lists
	for _, u := range c.s.Sitemap {
		listed[c.s.SitemapFrom[u]]++
	}
	noindex := map[string][]string{} // sitemap file -> noindex URLs
	for _, p := range c.s.Pages {
		if !p.NoIndex || p.Source != "sitemap" {
			continue
		}
		noindex[c.s.SitemapFrom[p.URL]] = append(noindex[c.s.SitemapFrom[p.URL]], p.URL)
	}
	files := make([]string, 0, len(noindex))
	for f := range noindex {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, file := range files {
		us := noindex[file]
		sort.Strings(us)
		groups := map[string]int{}
		for _, u := range us {
			groups[sectionOf(u)]++
		}
		names := make([]string, 0, len(groups))
		for g := range groups {
			names = append(names, g)
		}
		sort.Slice(names, func(i, j int) bool {
			if groups[names[i]] != groups[names[j]] {
				return groups[names[i]] > groups[names[j]]
			}
			return names[i] < names[j]
		})
		var parts []string
		for i, g := range names {
			if i == 10 {
				parts = append(parts, fmt.Sprintf("and %d more", len(names)-10))
				break
			}
			parts = append(parts, fmt.Sprintf("%s (%d)", g, groups[g]))
		}
		where := file
		if where == "" {
			where = "sitemap"
		}
		c.e.Add("sitemap-noindex", where, 0, 0, us[0],
			fmt.Sprintf("%d of the %d URLs in this sitemap are pages marked noindex: %s", len(us), listed[file], strings.Join(parts, ", ")),
			"Leave noindex pages out of the sitemap (in Hugo, sitemap: {disable: true} in the section's cascade), or remove noindex from the pages if they should be found.")
	}
}

// sectionOf is a URL's path up to its first two folders: /docs/1.76/.
func sectionOf(u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return u
	}
	segs := strings.Split(strings.Trim(pu.Path, "/"), "/")
	if len(segs) > 2 {
		segs = segs[:2]
	}
	if len(segs) == 1 && segs[0] == "" {
		return "/"
	}
	return "/" + path.Join(segs...) + "/"
}
