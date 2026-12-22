package crawl

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// Mount serves a folder at a route, as a build step that copies another
// repository's docs into the site does (the mounts setting). Source is a
// local folder, relative to the repository root or absolute; docsbot reads
// it where it is and fetches nothing.
type Mount struct {
	Source string
	Route  string   // where its files are published, such as /docs/agent/latest/
	Skip   []string // globs, relative to Source, of files the build leaves out
	// RootLinks is where a link that starts with / in these pages points,
	// such as https://github.com/lumen/agent/blob/main/: the build sends
	// such links to the file in the other repository.
	RootLinks string
	// Label, when set, names the folder in findings instead of Source, such
	// as github.com/lumen/agent@v3.2/docs for a folder fetched into the cache.
	Label string
}

// rootLink sends links that start with / on pages under route to base.
type rootLink struct {
	route string // RouteKey of the mount
	base  string
}

// outsideMount is a folder outside the content root that is published at a
// route: a Hugo module mount or a Mount.
type outsideMount struct {
	source string // slash path relative to the repository root; may start with ../; or a label
	dir    string // the folder on disk, when source is a label
	route  string // content-relative route folder, without slashes; "" for the root
	allow  func(within string) bool
}

// codeDirs are folders of a Next.js project that hold code: Markdown there
// is imported by components, not published at its own route.
var codeDirs = map[string]bool{"src": true, "app": true, "pages": true, "components": true, "lib": true, "scripts": true, "public": true}

// nextSkip reports a Markdown file a Next.js site doesn't publish at its
// path: files at the top of the repository (README.md, CONTRIBUTING.md and
// guides for contributors), a README.md in any folder, which GitHub shows,
// and Markdown kept with the code.
func nextSkip(rel string) bool {
	if path.Dir(rel) == "." || strings.EqualFold(path.Base(rel), "readme.md") {
		return true
	}
	first, _, _ := strings.Cut(rel, "/")
	return first != rel && codeDirs[first]
}

// appRoutes are the routes a Next.js project publishes from page components:
// page.tsx (or .jsx, .js, .ts, .mdx) under app/ or src/app/, and files under
// pages/ or src/pages/. A folder in parentheses is a route group, and adds
// nothing to the route; a folder starting with _ is private. Routes with a
// [segment] take it from data, so only the fixed routes are returned.
func appRoutes(root string) map[string]string {
	out := map[string]string{} // route -> repository path
	isPage := map[string]bool{".tsx": true, ".jsx": true, ".js": true, ".ts": true, ".mdx": true, ".md": true}
	for _, base := range []string{"app", "src/app", "pages", "src/pages"} {
		abs := filepath.Join(root, filepath.FromSlash(base))
		router := path.Base(base)
		_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if p != abs && (strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") || name == "node_modules" || (router == "pages" && name == "api")) {
					return filepath.SkipDir
				}
				return nil
			}
			ext := path.Ext(name)
			if !isPage[ext] {
				return nil
			}
			rel, _ := filepath.Rel(abs, p)
			rel = filepath.ToSlash(rel)
			var dir string
			switch {
			case router == "app" && strings.TrimSuffix(name, ext) == "page":
				dir = path.Dir(rel)
			case router == "pages" && !strings.HasPrefix(name, "_"):
				dir = strings.TrimSuffix(rel, ext)
				if path.Base(dir) == "index" {
					dir = path.Dir(dir)
				}
			default:
				return nil
			}
			var segs []string
			for _, sg := range strings.Split(dir, "/") {
				switch {
				case sg == "." || sg == "" || (strings.HasPrefix(sg, "(") && strings.HasSuffix(sg, ")")) || strings.HasPrefix(sg, "@"):
				case strings.HasPrefix(sg, "["):
					return nil // filled in from data
				default:
					segs = append(segs, sg)
				}
			}
			route := RouteKey("/" + strings.Join(segs, "/"))
			if _, ok := out[route]; !ok {
				out[route] = path.Join(base, rel)
			}
			return nil
		})
	}
	return out
}

// addRouteTargets records the routes page components publish, so links to
// them resolve. They are not read: docsbot reads Markdown and HTML pages.
func (s *Site) addRouteTargets(routes map[string]string) {
	keys := make([]string, 0, len(routes))
	for k := range routes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		pg := &model.Page{Key: k, RepoPath: routes[k], Source: "local", NotChecked: "a Next.js page component (" + routes[k] + "); docsbot reads Markdown pages, not components"}
		if s.Base != nil {
			u := *s.Base
			u.Path = strings.TrimSuffix(s.Base.Path, "/") + k
			pg.URL = u.String()
		}
		s.targets = append(s.targets, pg)
	}
}

// localRobots reads the robots.txt the repository serves, or notes that the
// site writes it from code.
func (s *Site) localRobots() *model.Robots {
	if actual, _ := s.staticFile("robots.txt"); actual != "" {
		r := &model.Robots{Location: actual, Found: true}
		if b, err := os.ReadFile(filepath.Join(s.Root, filepath.FromSlash(actual))); err == nil {
			r.Directives, r.Sitemaps = parse.RobotsCounts(b)
		}
		return r
	}
	for _, f := range []string{"app/robots.ts", "app/robots.js", "src/app/robots.ts", "src/app/robots.js", "layouts/robots.txt"} {
		if actual, ok := s.files[strings.ToLower(f)]; ok {
			return &model.Robots{Location: actual, Generated: actual}
		}
	}
	return nil
}

// IsSourceExt reports a page file's extension (.md, .mdx, .html and the
// like); a dot elsewhere is part of a name, as in spec_2.0.
func IsSourceExt(ext string) bool { return pageExts[strings.ToLower(ext)] }

// knownRoute reports a route that known_routes says the site publishes.
func (s *Site) knownRoute(k string) bool {
	for _, g := range s.known {
		g = strings.Trim(RouteKey(g), "/")
		if k == "/"+g || (strings.Contains(g, "*") && Match(g, strings.TrimPrefix(k, "/"))) {
			return true
		}
	}
	return false
}

// rootLinked rewrites a link that starts with / on a page of a mount with
// root_links to the address the build sends it to.
func (s *Site) rootLinked(p *model.Page, href string) string {
	if p == nil || !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") {
		return href
	}
	for _, r := range s.rootLinks {
		if p.Key == r.route || strings.HasPrefix(p.Key, r.route+"/") {
			return strings.TrimSuffix(r.base, "/") + href
		}
	}
	return href
}

var patternVar = regexp.MustCompile(`:([A-Za-z_][A-Za-z0-9_]*)`)

// routePattern is a routes entry with :name parts, such as
// blog/posts/:year-:month-:day-:slug.md: /blog/:year/:month/:day/:slug/.
type routePattern struct {
	re *regexp.Regexp
	to string
}

func routePatterns(routes map[string]string) []routePattern {
	var out []routePattern
	keys := make([]string, 0, len(routes))
	for k := range routes {
		if patternVar.MatchString(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		var b strings.Builder
		b.WriteString("^")
		last := 0
		for _, m := range patternVar.FindAllStringSubmatchIndex(k, -1) {
			b.WriteString(regexp.QuoteMeta(k[last:m[0]]))
			b.WriteString("(?P<" + k[m[2]:m[3]] + ">[^/]+?)")
			last = m[1]
		}
		b.WriteString(regexp.QuoteMeta(k[last:]) + "$")
		if re, err := regexp.Compile(b.String()); err == nil {
			out = append(out, routePattern{re: re, to: routes[k]})
		}
	}
	return out
}

// patternRoute is the route a file gets from the first pattern its
// content-relative path matches.
func patternRoute(rel string, pats []routePattern) (string, bool) {
	for _, p := range pats {
		m := p.re.FindStringSubmatch(rel)
		if m == nil {
			continue
		}
		to := p.to
		names := p.re.SubexpNames()
		// longest names first, so :day doesn't eat part of :days
		idx := make([]int, 0, len(names))
		for i := range names {
			if names[i] != "" {
				idx = append(idx, i)
			}
		}
		sort.Slice(idx, func(a, b int) bool { return len(names[idx[a]]) > len(names[idx[b]]) })
		for _, i := range idx {
			to = strings.ReplaceAll(to, ":"+names[i], m[i])
		}
		return RouteKey(to), true
	}
	return "", false
}
