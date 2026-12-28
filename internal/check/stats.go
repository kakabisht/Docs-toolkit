package check

import (
	"sort"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/mdcopy"
)

// Stats says what a run checked and how, so a report can say why a URL was
// or wasn't checked (Options.Stats).
type Stats struct {
	Pages        int // pages read
	PolicyPages  int // pages whose link findings the project's policy makes info
	External     int // distinct external URLs the pages link to
	Live, Cached int // of those fetched: from the network now, from docsbot's cache
	// NotFetched counts the distinct external URLs that were not fetched, by
	// reason.
	NotFetched map[string]int
	URLs       []finding.URLCheck // every external URL, sorted
	// Examples run through a code validator, and examples a validator
	// could not take (fragments).
	Validated, Unvalidated int
	Copies                 *mdcopy.Result // Markdown copies (live sites)
	LinkCache              string         // the project's link cache file, when results were compared with it
	LinkCacheURLs          int
}

// Reasons an external URL is not fetched.
const (
	NotFetchedOffline     = "--offline"
	NotFetchedPolicy      = "the project's link-check policy"
	NotFetchedIgnoreHrefs = "links.ignore_hrefs"
	NotFetchedIgnored     = "placeholder, local or links.ignore_urls host"
)

// notFetched records an external URL that is not fetched, the first reason
// it is skipped for.
func (c *checker) notFetched(u, reason string) {
	if u == "" || !strings.Contains(u, "://") {
		return
	}
	if c.skipped == nil {
		c.skipped = map[string]string{}
	}
	if _, ok := c.skipped[u]; !ok {
		c.skipped[u] = reason
	}
}

// fetched records what fetching an external URL returned.
func (c *checker) fetched(u string, r *fetch.Response) {
	if c.results == nil {
		c.results = map[string]*fetch.Response{}
	}
	c.results[u] = r
}

// stats fills in what the run checked.
func (c *checker) stats() *Stats {
	st := &Stats{Pages: len(c.s.Pages) - len(c.s.SoftNotFound()), NotFetched: map[string]int{}, Validated: c.validated, Unvalidated: c.unvalidated, Copies: c.mdcopies}
	if c.s.Policy != nil {
		for _, p := range c.s.Pages {
			if c.s.Policy.SkipsPage(p) != "" {
				st.PolicyPages++
			}
		}
	}
	if lc := c.s.LinkCache; lc != nil && len(c.results) > 0 {
		st.LinkCache, st.LinkCacheURLs = lc.File, lc.Len()
	}
	seen := map[string]bool{}
	for u, r := range c.results {
		seen[u] = true
		how := "live"
		if r.FromCache {
			how = "cache"
			st.Cached++
		} else {
			st.Live++
		}
		at := r.FetchedAt.UTC()
		st.URLs = append(st.URLs, finding.URLCheck{URL: u, How: how, Status: r.Status, FetchedAt: &at})
	}
	for u := range c.external {
		if !seen[u] {
			seen[u] = true
			reason := "the run was stopped"
			st.NotFetched[reason]++
			st.URLs = append(st.URLs, finding.URLCheck{URL: u, How: "not fetched", Reason: reason})
		}
	}
	for u, reason := range c.skipped {
		if !seen[u] {
			seen[u] = true
			st.NotFetched[reason]++
			st.URLs = append(st.URLs, finding.URLCheck{URL: u, How: "not fetched", Reason: reason})
		}
	}
	st.External = len(seen)
	sort.Slice(st.URLs, func(i, j int) bool { return st.URLs[i].URL < st.URLs[j].URL })
	return st
}
