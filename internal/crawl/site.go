// Package crawl discovers and parses docs pages from a live site or a local
// repo, and resolves links between them. Every command builds on its Site.
package crawl

import (
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// Mode is where a Site was read from.
type Mode string

const (
	Live  Mode = "live"
	Local Mode = "local"
)

// Site is the parsed set of pages from one docs source.
type Site struct {
	// Fetched is what the run read from elsewhere because the configuration
	// asks for it (mounts with repo, versions from a sitemap).
	Fetched []model.Fetched
	// Robots is what the site's robots.txt says (live sites, and
	// repositories that keep the file).
	Robots *model.Robots
	// EntryPages are the routes readers start from (check.entry_pages), used
	// when the site has no page at / and / doesn't redirect to one.
	EntryPages []string
	Mode       Mode
	Source     string   // URL or directory given by the user
	Base       *url.URL // live site base (live mode, or local mode with base_url)
	Root       string   // local: repo directory
	Content    string   // local: content root directory
	Static     []string // local: directories searched for assets
	// Generator is the detected static site generator (hugo, docusaurus, mkdocs ...), if any.
	Generator string
	mdOpts    parse.Options
	Pages     []*model.Page
	LLMSTxt   model.LLMSTxt
	Sitemap   []string // page URLs listed in the sitemap (live mode)
	// SitemapFrom is the sitemap file that lists each of Sitemap's URLs.
	SitemapFrom map[string]string
	// Skipped are URLs that answered with something other than a page (JSON,
	// XML, PDF, images), each with its content type (live mode).
	Skipped []string
	// Scripted are the URLs of pages that have no content without JavaScript
	// (live mode). They are link targets, not pages.
	Scripted []string
	// Truncated is the page limit, when the run stopped at it with pages left
	// to read; 0 when it read everything.
	Truncated int
	// Gated are the pages that need sign-in: the site served a sign-in page
	// in their place (live mode). They are link targets, not pages.
	Gated []model.Gated

	byKey   map[string]*model.Page
	byPath  map[string]*model.Page
	aliases map[string]*model.Page
	files   map[string]string // local: every file under the repo, lowercased path -> actual path, relative to Root
	dirs    map[string]string // local: every folder under the repo, the same way

	// Duplicates lists route keys that more than one file publishes to (local mode).
	Duplicates map[string][]string
	// AnchorStyle is the heading slug style in use.
	AnchorStyle string
	// Nav is the navigation tree, when one was found or built (local mode).
	Nav *Nav
	// Only is set when a single file was given: findings are limited to it.
	Only string
	// Notes say how the source was read where it may surprise the reader,
	// such as Hugo mounts whose folder a build step creates (local mode).
	Notes []string
	// Policy is the project's own link-check policy, when it has one (local mode).
	Policy *LinkPolicy
	// Versions says where the site keeps a copy of its docs per version and
	// which versions readers use now (local mode, the versions setting).
	Versions *Versions
	// LinkCache is the project's link checker cache, when it has one (local
	// mode): live failures of links it records as passing are reported.
	LinkCache *LinkCache

	docsy        bool         // Hugo site with the Docsy theme
	docsyFull    bool         // Docsy without sidebar_menu_compact: the whole section's menu is on every page
	routeMounts  []routeMount // content folders published at a route other than their path (Hugo mounts)
	staticMounts []routeMount // folders served at a route as static files (Hugo static mounts)
	langMounts   []routeMount // other languages' content, published under /<lang>
	unbuilt      []string     // routes of Hugo mounts whose folder a build step creates
	defaultLang  string       // Hugo: the default content language, when its pages are served under /<lang>
	redirects    []redirect
	// targets are pages that are published but not checked (excluded from
	// the run, or not written by the generator): links to them resolve.
	targets     []*model.Page
	rewrites    []Rewrite
	includeDirs []string
	relativeURL bool           // relative links resolve from the published page first
	known       []string       // known_routes: routes published by something docsbot doesn't read
	rootLinks   []rootLink     // mounts whose links starting with / go elsewhere
	patterns    []routePattern // routes entries with :name parts
	published   []publishedSet // versions.published
}

// Rewrite changes a link before it is resolved, the way a site's link render
// hook does (for example README.md to _index.md).
type Rewrite struct {
	Match   *regexp.Regexp
	Replace string
	Pages   []string // globs of the pages it applies to, relative to the content root; empty means every page
}

// rewrite applies the configured rewrites to href as written on page p.
func (s *Site) rewrite(p *model.Page, href string) string {
	for _, r := range s.rewrites {
		if len(r.Pages) > 0 && (p == nil || !matchAny(r.Pages, p.Path)) {
			continue
		}
		href = r.Match.ReplaceAllString(href, r.Replace)
	}
	return href
}

func matchAny(globs []string, rel string) bool {
	for _, g := range globs {
		if Match(g, rel) {
			return true
		}
	}
	return false
}

func (s *Site) index() {
	s.byKey = map[string]*model.Page{}
	s.byPath = map[string]*model.Page{}
	s.aliases = map[string]*model.Page{}
	sort.Slice(s.Pages, func(i, j int) bool { return s.Pages[i].Key < s.Pages[j].Key })
	for _, p := range s.Pages {
		s.byKey[p.Key] = p
		if p.Path != "" {
			s.byPath[strings.ToLower(p.Path)] = p
		}
		for _, a := range p.Aliases {
			s.aliases[s.AliasKey(p, a)] = p
		}
	}
	// pages that aren't checked are still link targets, where no checked
	// page already takes the route
	for _, p := range s.targets {
		if s.byKey[p.Key] == nil {
			s.byKey[p.Key] = p
		}
		if lp := strings.ToLower(p.Path); p.Path != "" && s.byPath[lp] == nil {
			s.byPath[lp] = p
		}
		for _, a := range p.Aliases {
			if k := s.AliasKey(p, a); s.aliases[k] == nil {
				s.aliases[k] = p
			}
		}
	}
}

// Targets are the pages that are published but not checked: excluded from
// the run, or not written by the generator.
func (s *Site) Targets() []*model.Page { return s.targets }

// Page returns the page with the given key.
func (s *Site) Page(key string) *model.Page { return s.byKey[key] }

// LinkKind classifies a resolved link.
type LinkKind string

const (
	KindInternal LinkKind = "internal" // another docs page
	KindAnchor   LinkKind = "anchor"   // a section on the same page
	KindAsset    LinkKind = "asset"    // image or download inside the docs
	KindExternal LinkKind = "external" // another site
	KindOther    LinkKind = "other"    // mailto:, tel:, javascript:, templated
)

// Target is a link resolved against the page it appears on.
type Target struct {
	Kind     LinkKind
	Key      string // page key for internal/anchor links
	Fragment string
	URL      string // absolute URL (live internal, external), or file path for local assets
	Page     *model.Page
	Exists   bool // target page/asset found (internal, anchor, asset)
	ViaAlias bool // matched through an alias or redirect rather than the canonical address
	// CaseMismatch is set when the target only matched ignoring case; Actual
	// holds the real path. Such links break on case-sensitive file systems.
	CaseMismatch bool
	Actual       string
	// Version is set for a route in a version of the docs that the run
	// doesn't read (versions.published): with VersionRetired, one the site
	// no longer serves, and Versions are the ones it does.
	Version        string
	VersionRetired bool
	Versions       []string
}

// Resolve classifies href as it appears on page p.
func (s *Site) Resolve(p *model.Page, href string) Target {
	href = strings.TrimSpace(href)
	if href == "" || strings.Contains(href, "{{") || strings.Contains(href, "{%") || strings.HasPrefix(href, "{") {
		return Target{Kind: KindOther}
	}
	u, err := url.Parse(href)
	if err != nil {
		return Target{Kind: KindExternal, URL: href}
	}
	switch strings.ToLower(u.Scheme) {
	case "", "http", "https":
	default:
		return Target{Kind: KindOther, URL: href}
	}
	if strings.Contains(u.Path, "cdn-cgi/l/email-protection") {
		// Cloudflare's stand-in for an email address: a script turns it back into mailto:
		return Target{Kind: KindOther, URL: href}
	}
	dropDirective(u)
	frag := u.Fragment
	if u.Scheme == "" && u.Host == "" && u.Path == "" {
		if frag == "" {
			return Target{Kind: KindOther}
		}
		return Target{Kind: KindAnchor, Key: p.Key, Fragment: frag, Page: p, Exists: true}
	}
	if s.Mode == Live {
		return s.resolveLive(p, u)
	}
	if len(s.rootLinks) > 0 {
		if h := s.rootLinked(p, href); h != href {
			if ru, err := url.Parse(h); err == nil {
				return s.resolveLocal(p, ru)
			}
		}
	}
	if len(s.rewrites) > 0 {
		if h := s.rewrite(p, href); h != href {
			if ru, err := url.Parse(h); err == nil {
				u = ru
				dropDirective(u)
			}
		}
	}
	return s.resolveLocal(p, u)
}

// dropDirective removes a fragment directive (#:~:text=), which highlights
// text in the browser and names no id.
func dropDirective(u *url.URL) {
	if i := strings.Index(u.Fragment, ":~:"); i >= 0 {
		u.Fragment, u.RawFragment = u.Fragment[:i], ""
	}
}

func (s *Site) resolveLive(p *model.Page, u *url.URL) Target {
	base := p.FinalURL
	if base == "" {
		base = p.URL
	}
	bu, _ := url.Parse(base)
	abs := bu.ResolveReference(u)
	if !s.isInternalURL(abs) {
		abs.Fragment = ""
		return Target{Kind: KindExternal, URL: abs.String(), Fragment: u.Fragment}
	}
	frag := abs.Fragment
	abs.Fragment = ""
	key := NormalizeURL(abs)
	t := Target{Kind: KindInternal, Key: key, Fragment: frag, URL: abs.String()}
	if isAssetPath(abs.Path) {
		t.Kind = KindAsset
	}
	if pg := s.byKey[key]; pg != nil {
		t.Page, t.Exists, t.Kind = pg, true, KindInternal
	} else if pg := s.aliases[key]; pg != nil {
		t.Page, t.Exists, t.ViaAlias, t.Kind = pg, true, true, KindInternal
	}
	return t
}

func (s *Site) isInternalURL(u *url.URL) bool {
	if s.Base == nil {
		return false
	}
	if !strings.EqualFold(stripWWW(u.Host), stripWWW(s.Base.Host)) {
		return false
	}
	bp := strings.TrimSuffix(s.Base.Path, "/")
	return bp == "" || u.Path == bp || strings.HasPrefix(u.Path, bp+"/")
}

func stripWWW(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }

func (s *Site) resolveLocal(p *model.Page, u *url.URL) Target {
	frag := u.Fragment
	var route string
	switch {
	case u.Scheme != "" || u.Host != "":
		if !s.isInternalURL(u) {
			c := *u
			c.Fragment = ""
			return Target{Kind: KindExternal, URL: c.String(), Fragment: frag}
		}
		route = strings.TrimPrefix(u.Path, strings.TrimSuffix(s.Base.Path, "/"))
	case strings.HasPrefix(u.Path, "/"):
		route = u.Path
		if s.Base != nil {
			if bp := strings.TrimSuffix(s.Base.Path, "/"); bp != "" && strings.HasPrefix(route, bp+"/") {
				route = strings.TrimPrefix(route, bp)
			}
		}
	default:
		// Relative link: first as a file path next to the source file,
		// then as a URL relative to the page's published route; the other
		// way round with links.relative: url, for links that name no file
		// (../, ../install/).
		if s.relativeURL && p.Key != "" && !isAssetPath(u.Path) && !pageExts[strings.ToLower(path.Ext(u.Path))] {
			if pg, alias := s.pageByRoute(path.Join(p.Key+"/", u.Path)); pg != nil {
				return Target{Kind: KindInternal, Key: pg.Key, Fragment: frag, Page: pg, Exists: true, ViaAlias: alias}
			}
		}
		dir := path.Dir(p.Path)
		fp := path.Clean(path.Join(dir, u.Path))
		if pg, exact := s.pageByFile(fp); pg != nil {
			return Target{Kind: KindInternal, Key: pg.Key, Fragment: frag, Page: pg, Exists: true, CaseMismatch: !exact, Actual: pg.Path}
		}
		if isAssetPath(u.Path) {
			t := s.asset(fp, u.Path, p)
			if !t.Exists && s.Generator == "hugo" && p.Key != "" {
				// Hugo publishes page.md at page/, and a browser resolves a
				// relative image from there, not from the file's folder
				if ut := s.asset(strings.TrimPrefix(path.Join(p.Key+"/", u.Path), "/"), u.Path, nil); ut.Exists {
					return ut
				}
			}
			return t
		}
		// pretty URLs (/dir/name/) first, then plain ones (/dir/name.html)
		for _, route := range []string{path.Join(p.Key+"/", u.Path), path.Join(path.Dir(p.Key), u.Path)} {
			if pg, alias := s.pageByRoute(route); pg != nil {
				return Target{Kind: KindInternal, Key: pg.Key, Fragment: frag, Page: pg, Exists: true, ViaAlias: alias}
			}
		}
		// Hugo's link render hook resolves page-relative paths with GetPage, which
		// falls back to the content root.
		if s.Generator == "hugo" {
			if pg, alias := s.pageByRoute("/" + u.Path); pg != nil {
				return Target{Kind: KindInternal, Key: pg.Key, Fragment: frag, Page: pg, Exists: true, ViaAlias: alias}
			}
		}
		// a page of another language, or a route a redirect serves
		if t, ok := s.elsewhere(path.Join(p.Key+"/", u.Path), frag); ok {
			return t
		}
		// report the file-relative reading; it's what an author most likely meant
		return Target{Kind: KindInternal, Key: RouteKey(fp), Fragment: frag, URL: fp}
	}
	if s.defaultLang != "" {
		// Hugo with defaultContentLanguageInSubdir: /en/docs is the page at /docs
		if r, ok := strings.CutPrefix(route, "/"+s.defaultLang); ok && (r == "" || strings.HasPrefix(r, "/")) {
			route = "/" + strings.TrimPrefix(r, "/")
		}
	}
	if isAssetPath(route) {
		t := s.asset(strings.TrimPrefix(route, "/"), route, p)
		if !t.Exists {
			if et, ok := s.elsewhere(route, frag); ok {
				return et
			}
		}
		return t
	}
	if pg, alias := s.pageByRoute(route); pg != nil {
		return Target{Kind: KindInternal, Key: pg.Key, Fragment: frag, Page: pg, Exists: true, ViaAlias: alias}
	}
	// absolute path to a source file, e.g. /docs/intro.md
	if pg, exact := s.pageByFile(strings.TrimPrefix(route, "/")); pg != nil {
		return Target{Kind: KindInternal, Key: pg.Key, Fragment: frag, Page: pg, Exists: true, CaseMismatch: !exact, Actual: pg.Path}
	}
	t := Target{Kind: KindInternal, Key: RouteKey(route), Fragment: frag, URL: route}
	// a static file served at this route (e.g. /llms.txt, /api/openapi.yaml)
	if actual, exact := s.staticFile(strings.TrimPrefix(route, "/")); actual != "" {
		t.Kind, t.Exists, t.CaseMismatch, t.Actual = KindAsset, true, !exact, actual
		return t
	}
	if actual, exact := s.mountedFile(strings.TrimPrefix(route, "/")); actual != "" {
		t.Kind, t.Exists, t.CaseMismatch, t.Actual = KindAsset, true, !exact, actual
		return t
	}
	if et, ok := s.elsewhere(route, frag); ok {
		return et
	}
	if vt, ok := s.versionTarget(RouteKey(route)); ok {
		vt.Fragment, vt.URL = frag, route
		return vt
	}
	return t
}

// elsewhere resolves a route that is not one of the pages read: a page of
// another language (Hugo), or a route a redirect rule sends elsewhere. Such
// targets exist on the published site; they are returned as assets, files
// the site serves that are not pages of this set, so their anchors are not
// checked. A redirect to a page of this set is found by pageByRoute instead.
func (s *Site) elsewhere(route, frag string) (Target, bool) {
	k := RouteKey(route)
	for _, r := range s.unbuilt {
		if k == r || strings.HasPrefix(k, r+"/") {
			// published from a folder a build step creates: can't be checked here
			return Target{Kind: KindOther, Key: k, Fragment: frag, URL: route}, true
		}
	}
	if actual := s.langFile(k); actual != "" {
		return Target{Kind: KindAsset, Key: k, Fragment: frag, URL: route, Exists: true, Actual: actual}, true
	}
	if s.knownRoute(k) {
		// published by something docsbot doesn't read (known_routes)
		return Target{Kind: KindAsset, Key: k, Fragment: frag, URL: route, Exists: true, Actual: "known_routes"}, true
	}
	if to, status, ok := s.redirectTo(k); ok && status != 404 {
		t := Target{Kind: KindAsset, Key: k, Fragment: frag, URL: route, ViaAlias: status != 200}
		switch {
		case strings.HasPrefix(to, "http://") || strings.HasPrefix(to, "https://"):
			t.Exists, t.Actual = true, to // another site; the link checker doesn't follow it
		default:
			tk := RouteKey(to)
			if pg, _ := s.pageByRoute(tk); pg != nil {
				return Target{Kind: KindInternal, Key: pg.Key, Fragment: frag, Page: pg, Exists: true, ViaAlias: status != 200}, true
			}
			if a, _ := s.staticFile(strings.TrimPrefix(tk, "/")); a != "" {
				t.Exists, t.Actual = true, a
			} else if a := s.langFile(tk); a != "" {
				t.Exists, t.Actual = true, a
			}
		}
		if t.Exists {
			return t, true
		}
	}
	return Target{}, false
}

func (s *Site) asset(rel, display string, p *model.Page) Target {
	t := Target{Kind: KindAsset, URL: display}
	if actual, exact := s.staticFile(rel); actual != "" {
		t.Exists, t.CaseMismatch, t.Actual = true, !exact, actual
		return t
	}
	if actual, exact := s.mountedFile(rel); actual != "" {
		t.Exists, t.CaseMismatch, t.Actual = true, !exact, actual
		return t
	}
	// Hugo page bundles: assets sit next to index.md
	if p != nil {
		if actual, exact := s.staticFile(path.Join(path.Dir(p.Path), path.Base(rel))); actual != "" {
			t.Exists, t.CaseMismatch, t.Actual = true, !exact, actual
		}
	}
	return t
}

// staticFile looks rel up under the content root and the static dirs. It
// returns the actual repository path and whether the case matched exactly.
func (s *Site) staticFile(rel string) (string, bool) {
	rel = path.Clean(strings.TrimPrefix(rel, "/"))
	if s.files == nil {
		return "", false
	}
	var loose string
	for _, d := range append([]string{s.Content}, s.Static...) {
		want := path.Join(d, rel)
		if actual, ok := s.files[strings.ToLower(want)]; ok {
			if actual == want {
				return actual, true
			}
			if loose == "" {
				loose = actual
			}
		}
	}
	if loose != "" {
		return loose, false
	}
	// Hugo static mounts: iconography/32x32 served at /img/logos/32x32
	return s.fileUnder(rel, s.staticMounts)
}

// mountedFile looks a route (without its leading slash) up in the content
// folders Hugo mounts at a route other than their path, such as images next
// to pages a build step copies into tmp/.
func (s *Site) mountedFile(rel string) (string, bool) {
	return s.fileUnder(path.Clean(strings.TrimPrefix(rel, "/")), s.routeMounts)
}

// fileUnder finds the repository file a route is served from, given folders
// mounted at routes. The most specific mount wins.
func (s *Site) fileUnder(rel string, mounts []routeMount) (string, bool) {
	var loose string
	best := -1
	for _, m := range mounts {
		r := strings.TrimPrefix(m.route, "/")
		var rest string
		switch {
		case r == "":
			rest = rel
		case rel == r:
		case strings.HasPrefix(rel, r+"/"):
			rest = strings.TrimPrefix(rel, r+"/")
		default:
			continue
		}
		want := path.Join(m.src, rest)
		if actual, ok := s.files[strings.ToLower(want)]; ok && len(r) > best {
			if actual == want {
				return actual, true
			}
			loose, best = actual, len(r)
		}
	}
	return loose, false
}

// langFile finds the source of a route under another language's prefix
// (/zh/docs/intro), or "" when no language publishes it.
func (s *Site) langFile(route string) string {
	rel := strings.TrimPrefix(route, "/")
	for _, m := range s.langMounts {
		r := strings.TrimPrefix(m.route, "/")
		var rest string
		switch {
		case rel == r:
		case strings.HasPrefix(rel, r+"/"):
			rest = strings.TrimPrefix(rel, r+"/")
		default:
			continue
		}
		base := path.Join(m.src, rest)
		cands := []string{}
		for _, ext := range mdExts {
			cands = append(cands, base+ext)
		}
		for _, idx := range []string{"_index", "index"} {
			for _, ext := range mdExts {
				cands = append(cands, path.Join(base, idx+ext))
			}
		}
		if isAssetPath(rest) {
			cands = append([]string{base}, cands...)
		}
		for _, c := range cands {
			if actual, ok := s.files[strings.ToLower(c)]; ok {
				return actual
			}
		}
	}
	return ""
}

// FileExists reports whether rel (relative to the repository root) exists,
// and its actual case.
func (s *Site) FileExists(rel string) (string, bool) {
	a, ok := s.files[strings.ToLower(path.Clean(rel))]
	return a, ok
}

// DirExists reports whether rel (relative to the repository root) is a
// folder of the repository, and its actual case.
func (s *Site) DirExists(rel string) (string, bool) {
	a, ok := s.dirs[strings.ToLower(path.Clean(rel))]
	return a, ok
}

// FilesNamed returns the repository files with this base name.
func (s *Site) FilesNamed(name string) []string {
	var out []string
	name = strings.ToLower(name)
	for k, v := range s.files {
		if path.Base(k) == name {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

var mdExts = []string{".md", ".mdx", ".markdown", ".adoc", ".html", ".htm"}

// pageByFile finds the page for a source path (relative to the content
// root), trying markdown extensions and index files. exact is false when
// only a case-insensitive match exists.
func (s *Site) pageByFile(fp string) (pg *model.Page, exact bool) {
	fp = strings.TrimPrefix(path.Clean(fp), "/")
	// exactness only covers the part the author wrote, not the extension or
	// index file name we filled in
	try := func(c string) bool {
		if p := s.byPath[strings.ToLower(c)]; p != nil {
			pg, exact = p, p.Path == c || (fp != "." && strings.HasPrefix(p.Path, fp) && len(p.Path) > len(fp) && strings.ContainsRune("./", rune(p.Path[len(fp)]))) || fp == "."
			return true
		}
		return false
	}
	if try(fp) {
		return
	}
	if strings.EqualFold(path.Base(fp), "README.md") {
		// a README is a folder's index on GitHub; site generators publish
		// the folder's _index.md or index.md in its place
		for _, idx := range []string{"_index.md", "index.md"} {
			if try(path.Join(path.Dir(fp), idx)) {
				return
			}
		}
	}
	if path.Ext(fp) == "" || fp == "." {
		for _, ext := range mdExts {
			if try(fp + ext) {
				return
			}
		}
		for _, idx := range []string{"_index", "index", "README"} {
			for _, ext := range mdExts {
				if try(path.Join(fp, idx+ext)) {
					return
				}
			}
		}
	}
	return nil, false
}

func (s *Site) pageByRoute(route string) (*model.Page, bool) {
	k := RouteKey(route)
	if pg := s.byKey[k]; pg != nil {
		return pg, false
	}
	if pg := s.aliases[k]; pg != nil {
		return pg, true
	}
	// /guide/intro.html or /guide/intro.md written against a clean-URL site,
	// and /guide/index.md: the Markdown copy of /guide/ that sites such as
	// Hugo with a Markdown output format publish, and llms.txt files link to
	for _, ext := range mdExts {
		if strings.HasSuffix(k, ext) {
			bare := RouteKey(strings.TrimSuffix(k, ext))
			if pg := s.byKey[bare]; pg != nil {
				return pg, false
			}
			if pg := s.aliases[bare]; pg != nil {
				return pg, true
			}
		}
	}
	// a redirect rule (Netlify _redirects, netlify.toml, front matter redirects)
	for i := 0; i < 5; i++ {
		to, status, ok := s.redirectTo(k)
		if !ok || status == 404 || !strings.HasPrefix(to, "/") {
			break
		}
		k = RouteKey(to)
		if pg := s.byKey[k]; pg != nil {
			return pg, status != 200
		}
		if pg := s.aliases[k]; pg != nil {
			return pg, true
		}
	}
	return nil, false
}

// AliasKey is the key an alias of p is served at. Hugo resolves a relative
// alias against the folder above the page's URL, so "../cli" on
// /docs/deployment/cli is /docs/cli and "old" on /docs/new is /docs/old.
func (s *Site) AliasKey(p *model.Page, a string) string {
	if s.Mode == Local && s.Generator == "hugo" && !strings.HasPrefix(a, "/") && !strings.Contains(a, "://") {
		return RouteKey(path.Join(path.Dir(p.Key), a))
	}
	return s.keyFor(a)
}

func (s *Site) keyFor(ref string) string {
	if s.Mode == Live {
		if u, err := url.Parse(ref); err == nil {
			if s.Base != nil {
				u = s.Base.ResolveReference(u)
			}
			return NormalizeURL(u)
		}
	}
	if u, err := url.Parse(ref); err == nil && u.Host != "" {
		ref = u.Path
	}
	return RouteKey(ref)
}

// RouteKey normalizes a site path: lowercase, leading slash, no trailing slash,
// no index.html.
func RouteKey(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	p = strings.ToLower(path.Clean("/" + p))
	for _, idx := range []string{"/index.html", "/index.htm", "/index"} {
		if strings.HasSuffix(p, idx) {
			p = strings.TrimSuffix(p, idx)
		}
	}
	if p == "" || p == "." {
		p = "/"
	}
	return p
}

// NormalizeURL is the page key for a live URL: host + RouteKey(path), with
// .html and .md extensions removed so a page and its markdown twin match.
func NormalizeURL(u *url.URL) string {
	p := strings.ToLower(u.Path)
	for _, ext := range []string{".html", ".htm", ".md", ".mdx"} {
		if strings.HasSuffix(p, ext) {
			p = strings.TrimSuffix(p, ext)
			break
		}
	}
	return stripWWW(u.Host) + RouteKey(p)
}

var assetExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".webp": true, ".avif": true, ".ico": true,
	".pdf": true, ".zip": true, ".gz": true, ".tgz": true, ".mp4": true, ".webm": true, ".mov": true, ".mp3": true,
	".json": true, ".yaml": true, ".yml": true, ".txt": true, ".csv": true, ".xml": true, ".css": true, ".js": true,
	".woff": true, ".woff2": true, ".ttf": true,
}

func isAssetPath(p string) bool { return assetExts[strings.ToLower(path.Ext(p))] }

// IsIndexFile reports whether p is a section index (_index.md, index.md, README.md).
func IsIndexFile(p string) bool {
	b := strings.ToLower(strings.TrimSuffix(path.Base(p), path.Ext(p)))
	return b == "_index" || b == "index" || b == "readme"
}

// Find looks a page up by route (/guide/install), file path (relative to
// the repository or the content root), or URL. It returns nil when nothing
// matches.
func (s *Site) Find(ref string) *model.Page {
	ref = strings.TrimSpace(ref)
	clean := strings.TrimPrefix(path.Clean(strings.TrimPrefix(ref, "./")), "/")
	for _, p := range s.Pages {
		if p.RepoPath == clean || p.Path == clean {
			return p
		}
	}
	if pg, _ := s.pageByRoute(s.keyFor(ref)); pg != nil {
		return pg
	}
	return nil
}

// HiddenPages is how many pages Published leaves out because a robots meta
// tag marks them noindex: readers and agents aren't sent to them. When every
// page is marked, the tag hides the whole site (a staging copy, for example)
// and says nothing about a page, so none is left out.
func (s *Site) HiddenPages() int {
	hidden, read := 0, 0
	for _, p := range s.Pages {
		if p.Err != "" {
			continue
		}
		read++
		if p.NoIndex {
			hidden++
		}
	}
	if hidden == read {
		return 0
	}
	return hidden
}

// Published is the site without its draft pages, which generators don't
// publish, without the versions readers don't use now (the versions
// setting), and without pages marked noindex: the view the audit and the
// knowledge graph measure. Links still resolve to those pages, so a link to
// one can be told apart from a broken link.
func (s *Site) Published() *Site {
	hide := s.HiddenPages() > 0
	v := *s
	v.Pages = make([]*model.Page, 0, len(s.Pages))
	for _, p := range s.Pages {
		if !p.Draft && !s.OldVersion(p) && !(hide && p.NoIndex && p.Err == "") {
			v.Pages = append(v.Pages, p)
		}
	}
	if len(v.Pages) == len(s.Pages) {
		return s
	}
	return &v
}
