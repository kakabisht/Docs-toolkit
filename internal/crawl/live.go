package crawl

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// LiveOptions configures LoadLive.
type LiveOptions struct {
	MaxPages int
	Follow   bool // also crawl internal links found in pages
	Workers  int
	Include  []string // globs matched against the URL path
	Exclude  []string
	Progress func(done, queued int)
}

// LoadLive discovers pages from llms.txt, robots.txt/sitemap.xml and (optionally)
// internal links, then fetches and parses them.
func LoadLive(ctx context.Context, c *fetch.Client, base string, opt LiveOptions) (*Site, error) {
	bu, err := url.Parse(base)
	if err != nil || bu.Host == "" {
		return nil, fmt.Errorf("invalid URL %q", base)
	}
	if bu.Path == "" {
		bu.Path = "/"
	}
	s := &Site{Mode: Live, Source: base, Base: bu}
	if opt.Workers <= 0 {
		opt.Workers = 8
	}
	if opt.MaxPages <= 0 {
		opt.MaxPages = 2000
	}

	// 1. llms.txt: under the base path first, then at the origin, with the
	// section indexes it links to.
	for _, cand := range llmsCandidates(bu) {
		r := c.Get(ctx, cand)
		if r.OK() && !looksHTML(r) {
			s.LLMSTxt = followLLMSTxt(ctx, c, cand, r.Body)
			break
		}
	}
	if !s.LLMSTxt.Found {
		s.LLMSTxt.Location = llmsCandidates(bu)[0]
	}

	// 2. sitemap, from robots.txt or the default location.
	origin := &url.URL{Scheme: bu.Scheme, Host: bu.Host}
	var maps []string
	s.Robots = &model.Robots{Location: origin.String() + "/robots.txt"}
	if r := c.Get(ctx, origin.String()+"/robots.txt"); r.OK() {
		maps = parse.RobotsSitemaps(r.Body)
		s.Robots.Found = true
		s.Robots.Directives, s.Robots.Sitemaps = parse.RobotsCounts(r.Body)
	}
	if len(maps) == 0 {
		maps = []string{origin.String() + "/sitemap.xml"}
		if p := strings.TrimSuffix(bu.Path, "/"); p != "" {
			maps = append([]string{origin.String() + p + "/sitemap.xml"}, maps...)
		}
	}
	seenMap := map[string]bool{}
	for i := 0; i < len(maps) && i < 50; i++ {
		if seenMap[maps[i]] {
			continue
		}
		seenMap[maps[i]] = true
		r := c.Get(ctx, maps[i])
		if !r.OK() {
			continue
		}
		pages, nested := parse.Sitemap(r.Body)
		maps = append(maps, nested...)
		for _, p := range pages {
			if pu, err := url.Parse(p); err == nil && s.isInternalURL(pu) {
				s.Sitemap = append(s.Sitemap, p)
				if s.SitemapFrom == nil {
					s.SitemapFrom = map[string]string{}
				}
				if _, ok := s.SitemapFrom[p]; !ok {
					s.SitemapFrom[p] = maps[i]
				}
			}
		}
	}

	// 3. seed the crawl. Sitemap URLs first: they are what humans and links use;
	// llms.txt often points at .md twins of the same pages.
	type job struct{ url, source string }
	var seeds []job
	for _, p := range s.Sitemap {
		seeds = append(seeds, job{p, "sitemap"})
	}
	for _, h := range s.LLMSTxt.Links {
		ref, err := url.Parse(h)
		if err != nil {
			continue
		}
		abs := mustParse(s.LLMSTxt.Location).ResolveReference(ref)
		abs.Fragment = ""
		if s.isInternalURL(abs) {
			seeds = append(seeds, job{abs.String(), "llms.txt"})
		}
	}
	seeds = append(seeds, job{bu.String(), "crawl"})

	// The crawl goes level by level: the pages of a level are fetched in
	// parallel, and the next level is made from their links in order. So a
	// crawl that stops at MaxPages reads the same pages each time, whichever
	// responses come back first.
	queued := map[string]bool{}
	var next []job
	enqueue := func(j job) {
		u, err := url.Parse(j.url)
		if err != nil {
			return
		}
		u.Fragment = ""
		if isAssetPath(u.Path) {
			return
		}
		if !keep(strings.TrimPrefix(u.Path, "/"), opt.Include, opt.Exclude) {
			return
		}
		k := NormalizeURL(u)
		if queued[k] {
			return
		}
		if len(queued) >= opt.MaxPages {
			s.Truncated = opt.MaxPages
			return
		}
		queued[k] = true
		next = append(next, job{u.String(), j.source})
	}
	for _, j := range seeds {
		enqueue(j)
	}
	var (
		mu   sync.Mutex
		done int
	)
	for len(next) > 0 && ctx.Err() == nil {
		level := next
		next = nil
		pages := make([]*model.Page, len(level))
		skipped := make([]string, len(level))
		jobs := make(chan int)
		total := len(queued)
		var wg sync.WaitGroup
		for range min(opt.Workers, len(level)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					pages[i], skipped[i] = fetchPage(ctx, c, level[i].url, level[i].source)
					mu.Lock()
					done++
					d := done
					mu.Unlock()
					if opt.Progress != nil {
						opt.Progress(d, total)
					}
				}
			}()
		}
		for i := range level {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		for i, pg := range pages {
			if pg == nil {
				s.Skipped = append(s.Skipped, skipped[i])
				continue
			}
			s.Pages = append(s.Pages, pg)
			if !opt.Follow || pg.Err != "" {
				continue
			}
			base := mustParse(pg.FinalURL)
			for _, l := range pg.Links {
				if l.Image {
					continue
				}
				ref, err := url.Parse(l.Href)
				if err != nil || (ref.Scheme != "" && ref.Scheme != "http" && ref.Scheme != "https") {
					continue
				}
				abs := base.ResolveReference(ref)
				if s.isInternalURL(abs) {
					enqueue(job{abs.String(), "crawl"})
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Strings(s.Skipped)
	// sign-in walls aren't the docs; take them out before redirects to the
	// sign-in page fold them into one
	sort.Slice(s.Pages, func(i, j int) bool { return s.Pages[i].URL < s.Pages[j].URL })
	s.Pages = s.splitWalls(s.Pages)
	// pages whose redirect landed on an already-fetched page are aliases, not new nodes
	s.Pages = s.splitScripted(mergeRedirects(s.Pages))
	s.index()
	return s, nil
}

// LLMSTxt limits: how deep nested indexes are followed, and how many are read.
const (
	maxLLMSDepth   = 3
	maxLLMSIndexes = 200
)

// followLLMSTxt reads an llms.txt file and the llms.txt indexes it links to on
// the same host, breadth first. Links are the pages listed in all of them;
// links from nested indexes are made absolute, since they resolve from their
// own file and the caller resolves Links from Location.
func followLLMSTxt(ctx context.Context, c *fetch.Client, loc string, body []byte) model.LLMSTxt {
	lt := model.LLMSTxt{Location: loc, Found: true, Size: len(body), Text: string(body)}
	type file struct {
		loc   string
		body  []byte
		depth int
	}
	queue := []file{{loc, body, 0}}
	seenIdx := map[string]bool{loc: true}
	seenLink := map[string]bool{}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		base := mustParse(f.loc)
		for _, h := range parse.LLMSTxtLinks(f.body) {
			ref, err := url.Parse(h)
			if err != nil {
				continue
			}
			abs := base.ResolveReference(ref)
			abs.Fragment = ""
			if path.Base(abs.Path) == "llms.txt" && stripWWW(abs.Host) == stripWWW(base.Host) {
				k := abs.String()
				if seenIdx[k] || f.depth >= maxLLMSDepth || len(lt.Indexes) >= maxLLMSIndexes {
					continue
				}
				seenIdx[k] = true
				if r := c.Get(ctx, k); r.OK() && !looksHTML(r) {
					lt.Indexes = append(lt.Indexes, k)
					queue = append(queue, file{k, r.Body, f.depth + 1})
				}
				continue
			}
			link := h
			if f.loc != loc {
				link = abs.String()
			}
			if !seenLink[link] {
				seenLink[link] = true
				lt.Links = append(lt.Links, link)
			}
		}
	}
	return lt
}

// fetchPage fetches and parses one page. A response that is not a page (JSON,
// XML, a PDF or an image served at a page-like URL) returns nil and the URL
// with its content type.
func fetchPage(ctx context.Context, c *fetch.Client, u, source string) (*model.Page, string) {
	r := c.Get(ctx, u)
	pg := softNotFound(r)
	ct := strings.ToLower(r.ContentType)
	switch {
	case pg != nil: // a not-found page, whatever the URL ends in
	case r.Err != "" || !r.OK():
		pg = &model.Page{Format: "unknown", Anchors: map[string]bool{}}
		if err := fetch.ErrStatus(r); err != nil {
			pg.Err = err.Error()
		}
	case strings.Contains(ct, "markdown") || strings.HasSuffix(strings.ToLower(mustParse(r.FinalURL).Path), ".md") || (strings.Contains(ct, "text/plain") && !looksHTML(r)):
		pg = parse.Markdown(r.Body)
		if tw := htmlTwin(r.FinalURL); tw != "" {
			if hr := c.Get(ctx, tw); hr.OK() && looksHTML(hr) {
				mergeHTMLTwin(pg, parse.HTML(hr.Body))
			}
		}
	case !looksLikePage(r):
		return nil, fmt.Sprintf("%s (%s)", u, firstNonEmptyStr(r.ContentType, "no content type"))
	default:
		pg = parse.HTML(r.Body)
	}
	pg.URL = u
	pg.FinalURL = r.FinalURL
	pg.Status = r.Status
	pg.Source = source
	// key pages by where they ended up; the requested URL becomes an alias
	pg.Key = NormalizeURL(mustParse(r.FinalURL))
	if pg.Key != NormalizeURL(mustParse(u)) {
		pg.Aliases = append(pg.Aliases, u)
	}
	return pg, ""
}

// looksLikePage is true for HTML: an HTML content type, or no content type
// (or a text one) with HTML in the first kilobyte. JSON, XML, PDFs and images
// are not pages.
func looksLikePage(r *fetch.Response) bool {
	ct := strings.ToLower(r.ContentType)
	if strings.Contains(ct, "html") {
		return true
	}
	if ct != "" && !strings.HasPrefix(ct, "text/") || strings.Contains(ct, "xml") {
		return false
	}
	head := strings.ToLower(string(r.Body[:min(len(r.Body), 1024)]))
	for _, tag := range []string{"<!doctype html", "<html", "<head", "<body"} {
		if strings.Contains(head, tag) {
			return true
		}
	}
	return false
}

func firstNonEmptyStr(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// htmlTwin returns the rendered page a markdown twin (page.md, dir/index.md)
// stands for, or "" when u is not a markdown file.
func htmlTwin(u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return ""
	}
	low := strings.ToLower(pu.Path)
	var ext string
	for _, e := range []string{".md", ".mdx"} {
		if strings.HasSuffix(low, e) {
			ext = e
		}
	}
	if ext == "" {
		return ""
	}
	p := pu.Path[:len(pu.Path)-len(ext)]
	if strings.EqualFold(path.Base(p), "index") {
		p = path.Dir(p) + "/"
	}
	tw := *pu
	tw.Path, tw.RawPath, tw.RawQuery, tw.Fragment = p, "", "", ""
	return tw.String()
}

// mergeHTMLTwin adds what only the rendered page knows to a page parsed from
// its markdown twin. Readers follow links to the HTML page, whose heading ids
// often differ from the markdown slugs (nested section ids, custom
// slugifiers, ids set by templates), and whose title, description and site
// navigation the markdown file may not carry. Line-level content (headings,
// links, code) stays from the markdown, so findings keep their line numbers.
func mergeHTMLTwin(md, h *model.Page) {
	if h == nil || h.Err != "" {
		return
	}
	if md.Anchors == nil {
		md.Anchors = map[string]bool{}
	}
	for a := range h.Anchors {
		md.Anchors[a] = true
	}
	if md.Title == "" {
		md.Title = h.Title
	}
	md.HTMLTitle = h.HTMLTitle
	md.HTMLCode = h.CodeBlocks
	if md.Canonical == "" {
		md.Canonical = h.Canonical
	}
	if md.Description == "" {
		md.Description = h.Description
	}
	for _, l := range h.Links {
		if l.Nav {
			md.Links = append(md.Links, l)
		}
	}
}

// mergeRedirects folds pages that redirected to the same final URL into one.
func mergeRedirects(pages []*model.Page) []*model.Page {
	byKey := map[string]*model.Page{}
	var out []*model.Page
	for _, p := range pages {
		if t, ok := byKey[p.Key]; ok {
			aliases := append(append([]string(nil), t.Aliases...), p.Aliases...)
			if t.Redirected() && !p.Redirected() {
				*t = *p // prefer the copy fetched without a redirect
			}
			t.Aliases = aliases
			continue
		}
		byKey[p.Key] = p
		out = append(out, p)
	}
	return out
}

func llmsCandidates(bu *url.URL) []string {
	origin := bu.Scheme + "://" + bu.Host
	var c []string
	if p := strings.TrimSuffix(bu.Path, "/"); p != "" {
		c = append(c, origin+p+"/llms.txt")
	}
	return append(c, origin+"/llms.txt")
}

func looksHTML(r *fetch.Response) bool {
	if strings.Contains(strings.ToLower(r.ContentType), "html") {
		return true
	}
	head := strings.ToLower(strings.TrimSpace(string(r.Body[:min(len(r.Body), 512)])))
	return strings.HasPrefix(head, "<!doctype html") || strings.HasPrefix(head, "<html")
}

func mustParse(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		return &url.URL{}
	}
	return u
}
