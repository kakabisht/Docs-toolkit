package crawl

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// LocalOptions configures LoadLocal.
type LocalOptions struct {
	ContentDir   string // relative to the repo root; auto-detected when empty
	StaticDirs   []string
	BaseURL      string
	Include      []string
	Exclude      []string
	MaxPages     int
	AnchorStyle  string            // github | mkdocs | sphinx | kramdown; detected from the generator when empty
	NavFile      string            // explicit navigation file, relative to the repo root
	MDXLinkProps []string          // JSX props holding link targets
	Routes       map[string]string // content folder -> published path prefix
	NoGit        bool              // skip git history (last-modified dates)
	// Overlay holds page contents to read instead of the files on disk, by
	// absolute path: a proposed edit is checked against the rest of the
	// repository without writing it.
	Overlay map[string][]byte
	// Rewrites change links before they are resolved, as a link render hook does.
	Rewrites []Rewrite
	// IncludeDirs are folders (relative to the repository root) searched for
	// included files after the usual places.
	IncludeDirs []string
	// IncludeShortcodes maps project shortcodes that wrap an include to the
	// file they include (include_shortcodes).
	IncludeShortcodes map[string]string
	// RelativeURL resolves relative links from the published page before the
	// source file's folder (links.relative: url).
	RelativeURL bool
	// SkipPages are globs of pages whose links the project doesn't maintain;
	// their link findings are reported as info (links.skip_pages).
	SkipPages []string
	// SkipOlderThan are globs of pages whose link findings are reported as
	// info once their front matter date is older than an age
	// (links.skip_older_than).
	SkipOlderThan []AgeRule
	// Now is the time ages are measured from (default: the time of the run).
	Now time.Time
	// NoProjectPolicy ignores the project's own link-check configuration
	// (lychee, link_check_exclude_path).
	NoProjectPolicy bool
	// Versions says where the site keeps a copy of its docs per version, and
	// which versions readers use now (the versions setting).
	Versions *Versions
	// Redirects are redirect rules in the _redirects format that the site
	// serves but no file holds, such as rules a template generates
	// (links.redirects).
	Redirects []string
	// LinkCacheFile is the project's link checker cache, relative to the
	// repository root, when it isn't at a usual path (links.cache_file).
	LinkCacheFile string
	// Mounts are folders, such as another repository's docs, that the site
	// serves at a route (mounts).
	Mounts []Mount
	// KnownRoutes are routes, or globs of routes, that the site publishes
	// from something docsbot doesn't read (known_routes).
	KnownRoutes []string
	// Published are the versions of the docs the site serves
	// (versions.published).
	Published []PublishedVersions
}

var skipDirs = map[string]bool{".git": true, "node_modules": true, "vendor": true, ".next": true, ".docusaurus": true, "build": true, "dist": true, "public": true, "resources": true, "_site": true, "site": true}

var pageExts = map[string]bool{".md": true, ".mdx": true, ".markdown": true, ".html": true, ".htm": true, ".adoc": true, ".asciidoc": true}

// LoadLocal reads a docs repo from disk. root may also be a single file: the
// repository around it is still read so its links resolve, and Only is set.
func LoadLocal(root string, opt LocalOptions) (*Site, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	var only string
	if !fi.IsDir() {
		only = root
		root = findRepoRoot(filepath.Dir(root))
	}
	s := &Site{Mode: Local, Source: root, Root: root, files: map[string]string{}, dirs: map[string]string{}, Duplicates: map[string][]string{}}
	if opt.BaseURL != "" {
		if s.Base, err = url.Parse(opt.BaseURL); err != nil {
			return nil, fmt.Errorf("base_url: %w", err)
		}
	}
	s.Generator = detectGenerator(root)
	var hugo hugoConfig
	if s.Generator == "hugo" {
		hugo = readHugoConfig(root)
	}
	s.Content = opt.ContentDir
	if s.Content == "" && s.Generator == "hugo" {
		s.Content = hugo.contentRoot(root)
	}
	if s.Content == "" && s.Generator == "nextjs" {
		// a Next.js site loads Markdown from folders its own code names, at
		// their paths (docs/x.md at /docs/x)
		s.Content = "."
	}
	if s.Content == "" {
		s.Content = detectContent(root)
	}
	s.Content = filepath.ToSlash(path.Clean(s.Content))
	// Hugo module mounts decide where each content file is published
	mounts := hugo.contentMounts(s.Content)
	s.rewrites, s.includeDirs, s.relativeURL = opt.Rewrites, opt.IncludeDirs, opt.RelativeURL
	s.known, s.patterns = opt.KnownRoutes, routePatterns(opt.Routes)
	if s.Generator == "hugo" {
		s.docsy = hugo.Docsy
		s.docsyFull = hugo.Docsy && !hugo.SidebarCompact
		s.staticMounts = hugo.staticMounts()
		s.langMounts = hugo.langMounts()
		if hugo.InSubdir {
			s.defaultLang = hugo.DefaultLang
		}
		for _, m := range mounts {
			if m.src != "" || m.route != "/" {
				s.routeMounts = append(s.routeMounts, routeMount{route: m.route, src: path.Join(s.Content, m.src)})
			}
		}
	}
	s.AnchorStyle = opt.AnchorStyle
	if s.AnchorStyle == "" {
		s.AnchorStyle = map[string]string{"mkdocs": parse.StyleMkDocs, "jekyll": parse.StyleKramdown, "sphinx": parse.StyleSphinx}[s.Generator]
		if s.AnchorStyle == "" {
			s.AnchorStyle = parse.StyleGitHub
		}
	}
	s.mdOpts = parse.Options{AnchorStyle: s.AnchorStyle, MDXLinkProps: opt.MDXLinkProps, IncludeShortcodes: opt.IncludeShortcodes,
		ShortcodesInCode: s.Generator == "hugo"}
	if s.Generator == "hugo" {
		s.mdOpts.DefinitionTermIDs = hugoTermIDs(root)
	}
	s.Static = opt.StaticDirs
	if len(s.Static) == 0 {
		for _, d := range []string{"static", "public", "assets", "docs/public", "docs/static", "docs/assets", "."} {
			if fi, err := os.Stat(filepath.Join(root, d)); err == nil && fi.IsDir() {
				s.Static = append(s.Static, d)
			}
		}
	}
	contentAbs := filepath.Join(root, s.Content)
	if only != "" {
		if rel, err := filepath.Rel(contentAbs, only); err != nil || strings.HasPrefix(rel, "..") {
			// the file lives outside the detected content root: treat its folder as the content
			s.Content, _ = filepath.Rel(root, filepath.Dir(only))
			s.Content = filepath.ToSlash(s.Content)
			contentAbs = filepath.Dir(only)
		}
		rel, _ := filepath.Rel(root, only)
		s.Only = filepath.ToSlash(rel)
	}

	// every file in the repo, for asset and include resolution
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) && !isUnder(rel, s.Content) && !isStatic(rel, s.Static) {
				return filepath.SkipDir
			}
			if p != root && (d.Name() == "node_modules" || d.Name() == ".git" || (s.Generator == "nextjs" && d.Name() == ".next")) {
				return filepath.SkipDir
			}
			if p != root {
				s.dirs[strings.ToLower(rel)] = rel
			}
			return nil
		}
		s.files[strings.ToLower(rel)] = rel
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = filepath.WalkDir(contentAbs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p == contentAbs {
				return nil
			}
			if d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			// "_" folders hold partials and includes that are never published (Hugo _common, Docusaurus _partials),
			// unless a Hugo mount publishes them
			if strings.HasPrefix(d.Name(), "_") {
				rel, _ := filepath.Rel(contentAbs, p)
				if !mountedUnderscore(filepath.ToSlash(rel), mounts) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), "_") && !IsIndexFile(d.Name()) {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		rel, _ := filepath.Rel(contentAbs, p)
		rel = filepath.ToSlash(rel)
		if !pageExts[ext] || rel == "SUMMARY.md" { // mdBook/GitBook navigation, not a page
			return nil
		}
		if s.Generator == "nextjs" && s.Content == "." && nextSkip(rel) {
			return nil
		}
		excluded := !keep(rel, opt.Include, opt.Exclude)
		if !excluded && opt.MaxPages > 0 && len(s.Pages) >= opt.MaxPages {
			s.Truncated = opt.MaxPages
			return filepath.SkipAll
		}
		b, ok := opt.Overlay[p]
		if !ok {
			if b, err = os.ReadFile(p); err != nil {
				return nil
			}
		}
		if excluded {
			// not checked, but still published: links to it are not broken
			s.addTarget(b, ext, rel, path.Join(s.Content, rel), "excluded from this run (include or exclude)", mounts, opt.Routes)
			return nil
		}
		pg, fm := s.parseFile(b, ext)
		if why := s.unrendered(fm); why != "" {
			s.addTarget(b, ext, rel, path.Join(s.Content, rel), why, mounts, opt.Routes)
			return nil
		}
		pg.Path = rel
		pg.RepoPath = path.Join(s.Content, rel)
		pg.Source = "local"
		pg.Key = localRoute(rel, fm, s.Generator)
		if fm.URL == "" && len(mounts) > 0 {
			routes, ok := mountRoutes(rel, pg.Key, mounts)
			if !ok {
				return nil // no mount publishes this file
			}
			// served at every mount that includes it; the first is canonical
			pg.Key = routes[0]
			pg.Aliases = append(pg.Aliases, routes[1:]...)
		}
		if fm.URL == "" {
			pg.Key = s.routed(rel, pg.Key, opt.Routes)
		}
		s.addPage(pg, contentAbs)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.Generator == "hugo" && only == "" {
		s.readOutsideMounts(hugoOutside(hugo.outsideMounts(s.Content)), opt, contentAbs, "Hugo mounts")
	}
	if len(opt.Mounts) > 0 {
		s.readOutsideMounts(s.configuredMounts(opt.Mounts), opt, contentAbs, "mounts")
	}
	if s.Generator == "nextjs" {
		s.addRouteTargets(appRoutes(root))
	}
	s.Duplicates = dedupeKeys(s.Pages)
	var dates map[string]int64
	if !opt.NoGit {
		dates = gitDates(root)
	}
	owners := loadCodeowners(root)
	for _, p := range s.Pages {
		p.LastModified = dates[p.RepoPath]
		if p.Owner == "" {
			p.Owner = owners.owner(p.RepoPath)
		}
	}
	s.index()
	s.setPublished(opt.Published)
	if s.docsy {
		s.docsyLists()
	}
	s.LLMSTxt = s.localLLMSTxt()
	s.Robots = s.localRobots()
	s.Versions = opt.Versions
	if n := s.versionNote(); n != "" {
		s.Notes = append(s.Notes, n)
	}
	s.loadNav(opt.NavFile)
	s.loadRedirects(opt.Redirects)
	s.loadPolicy(opt, !opt.NoProjectPolicy)
	return s, nil
}

// addTarget records a page that is published but not checked: one the run
// excludes, or one the generator doesn't write. Only its front matter is
// read, for its route and aliases, so a link to it resolves without the cost
// of parsing it.
func (s *Site) addTarget(b []byte, ext, rel, repoPath, why string, mounts []contentMount, routes map[string]string) {
	var fm parse.FrontMatter
	if ext != ".html" && ext != ".htm" {
		fm, _, _ = parse.SplitFrontMatter(b)
	}
	pg := &model.Page{Path: rel, RepoPath: repoPath, Source: "local", Title: fm.Title, Aliases: fm.Aliases, Draft: fm.Draft, NotChecked: why}
	pg.Key = localRoute(rel, fm, s.Generator)
	if fm.URL == "" && len(mounts) > 0 {
		rs, ok := mountRoutes(rel, pg.Key, mounts)
		if !ok {
			return // no mount publishes this file
		}
		pg.Key = rs[0]
		pg.Aliases = append(pg.Aliases, rs[1:]...)
	}
	if fm.URL == "" {
		pg.Key = s.routed(rel, pg.Key, routes)
	}
	if s.Base != nil {
		u := *s.Base
		u.Path = strings.TrimSuffix(s.Base.Path, "/") + pg.Key
		pg.URL = u.String()
	}
	s.targets = append(s.targets, pg)
}

// unrendered says why Hugo writes no page for a file with this front matter
// (build.render never or link, or the older _build.render false), or "".
func (s *Site) unrendered(fm parse.FrontMatter) string {
	if s.Generator != "hugo" {
		return ""
	}
	for _, key := range []string{"build", "_build"} {
		b, ok := fm.Raw[key].(map[string]any)
		if !ok {
			continue
		}
		switch v := b["render"].(type) {
		case bool:
			if !v {
				return fmt.Sprintf("Hugo doesn't write it (%s.render: false)", key)
			}
		case string:
			if r := strings.ToLower(strings.TrimSpace(v)); r == "never" || r == "link" || r == "false" {
				return fmt.Sprintf("Hugo doesn't write it (%s.render: %s)", key, r)
			}
		}
	}
	return ""
}

// addPage sets a local page's URL, pulls in its includes and adds it.
func (s *Site) addPage(pg *model.Page, contentAbs string) {
	if s.Base != nil {
		u := *s.Base
		u.Path = strings.TrimSuffix(s.Base.Path, "/") + pg.Key
		pg.URL = u.String()
	}
	s.resolveIncludes(pg, contentAbs, 0)
	s.Pages = append(s.Pages, pg)
}

// readOutsideMounts reads the pages mounted from folders outside the
// content root, such as pages a build step copies into tmp/ (Hugo) or
// another repository's docs (mounts), and publishes each at its mount's
// route. A mount whose folder doesn't exist is noted, and links into the
// route it would publish are not checked. what names the mounts in the note.
func (s *Site) readOutsideMounts(mounts []outsideMount, opt LocalOptions, contentAbs, what string) {
	taken := map[string]bool{}
	for _, p := range s.Pages {
		taken[p.Key] = true
	}
	var missing []string
	for _, m := range mounts {
		t := m.route
		abs := filepath.Join(s.Root, filepath.FromSlash(m.source))
		if filepath.IsAbs(filepath.FromSlash(m.source)) {
			abs = filepath.FromSlash(m.source)
		}
		if m.dir != "" {
			abs = m.dir
		}
		fi, err := os.Stat(abs)
		if err != nil {
			missing = append(missing, m.source)
			if r := routeOf(t); r != "/" {
				s.unbuilt = append(s.unbuilt, r)
			}
			continue
		}
		s.routeMounts = append(s.routeMounts, routeMount{route: "/" + t, src: m.source})
		add := func(file, rel, repoPath string) {
			ext := strings.ToLower(path.Ext(file))
			excluded := !keep(rel, opt.Include, opt.Exclude)
			if !pageExts[ext] {
				return
			}
			if !excluded && opt.MaxPages > 0 && len(s.Pages) >= opt.MaxPages {
				s.Truncated = opt.MaxPages
				return
			}
			b, ok := opt.Overlay[file]
			if !ok {
				if b, err = os.ReadFile(file); err != nil {
					return
				}
			}
			if excluded {
				s.addTarget(b, ext, rel, repoPath, "excluded from this run (include or exclude)", nil, opt.Routes)
				return
			}
			pg, fm := s.parseFile(b, ext)
			if why := s.unrendered(fm); why != "" {
				s.addTarget(b, ext, rel, repoPath, why, nil, opt.Routes)
				return
			}
			pg.Path, pg.RepoPath, pg.Source = rel, repoPath, "local"
			pg.Key = localRoute(rel, fm, s.Generator)
			if fm.URL == "" {
				pg.Key = s.routed(rel, pg.Key, opt.Routes)
			}
			if taken[pg.Key] {
				return // a file in the content root publishes this route
			}
			taken[pg.Key] = true
			s.addPage(pg, contentAbs)
		}
		if !fi.IsDir() {
			add(abs, t, m.source)
			continue
		}
		outside := m.dir != "" || strings.HasPrefix(m.source, "../") || filepath.IsAbs(filepath.FromSlash(m.source))
		_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if p != abs && (name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
					return filepath.SkipDir
				}
				return nil
			}
			within, _ := filepath.Rel(abs, p)
			within = filepath.ToSlash(within)
			if m.allow != nil && !m.allow(within) {
				return nil
			}
			if outside {
				// the repository walk doesn't see these: record them for images and other assets
				rp := path.Join(m.source, within)
				s.files[strings.ToLower(rp)] = rp
			}
			if strings.HasPrefix(name, "_") && !IsIndexFile(name) {
				return nil
			}
			add(p, path.Join(t, within), path.Join(m.source, within))
			return nil
		})
	}
	if len(missing) > 0 {
		s.Notes = append(s.Notes, fmt.Sprintf("%d %s publish folders that don't exist yet (%s): a build step creates them. Their pages aren't checked and links into them aren't checked either; run the site's build step first to include them.", len(missing), what, listFew(missing, 3)))
	}
}

// hugoOutside turns Hugo's mounts of folders outside the content root into
// outsideMounts.
func hugoOutside(ms []hugoMount) []outsideMount {
	var out []outsideMount
	for _, m := range ms {
		t, _ := targetRel(m.Target)
		files := m.Files
		out = append(out, outsideMount{source: m.Source, route: t, allow: func(w string) bool { return hugoFilesAllow(w, files) }})
	}
	return out
}

// configuredMounts turns the mounts setting into outsideMounts, and records
// where their links starting with / point.
func (s *Site) configuredMounts(ms []Mount) []outsideMount {
	var out []outsideMount
	for _, m := range ms {
		src := filepath.ToSlash(filepath.Clean(filepath.FromSlash(m.Source)))
		if !filepath.IsAbs(m.Source) {
			src = path.Clean(filepath.ToSlash(m.Source))
		}
		skip := m.Skip
		route := strings.Trim(RouteKey(m.Route), "/")
		dir := ""
		if m.Label != "" {
			src, dir = path.Clean(m.Label), m.Source
		}
		out = append(out, outsideMount{source: src, dir: dir, route: route, allow: func(w string) bool {
			for _, g := range skip {
				if Match(g, w) {
					return false
				}
			}
			return true
		}})
		if m.RootLinks != "" {
			s.rootLinks = append(s.rootLinks, rootLink{route: RouteKey("/" + route), base: m.RootLinks})
		}
	}
	return out
}

// listFew joins up to n items and says how many more there are.
func listFew(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:n], ", "), len(items)-n)
}

// docsyLists adds the links Docsy writes on a section page (_index.md): a
// list of the section's pages and subsections, unless the section sets
// no_list. Pages that set hide_summary are left out, and drafts are not
// published. A page in a folder without an _index.md belongs to the nearest
// section above it, as in Hugo.
func (s *Site) docsyLists() {
	sections := map[string]*model.Page{}
	for _, p := range s.Pages {
		if p.Path != "" && isBranchIndex(p.Path) {
			sections[path.Dir(p.Path)] = p
		}
	}
	for _, p := range s.Pages {
		if p.Path == "" || p.Draft || fmBool(p, "hide_summary") {
			continue
		}
		d := path.Dir(p.Path)
		if isBranchIndex(p.Path) {
			if d == "." {
				continue
			}
			d = path.Dir(d)
		}
		var sec *model.Page
		for {
			if x, ok := sections[d]; ok {
				sec = x
				break
			}
			if d == "." || d == "/" || d == "" {
				break
			}
			d = path.Dir(d)
		}
		// the home page is a landing page, not a section list
		if sec == nil || sec == p || sec.Key == "/" || fmBool(sec, "no_list") {
			continue
		}
		sec.Links = append(sec.Links, model.Link{Href: p.Key, Text: p.Title, Generated: true})
	}
}

// isBranchIndex reports whether p is a Hugo section page (_index.md).
func isBranchIndex(p string) bool {
	return strings.EqualFold(strings.TrimSuffix(path.Base(p), path.Ext(p)), "_index")
}

// fmBool reads a boolean front matter key, at the top level or under params.
func fmBool(p *model.Page, key string) bool {
	if b, ok := p.FrontMatter[key].(bool); ok {
		return b
	}
	if params, ok := p.FrontMatter["params"].(map[string]any); ok {
		b, _ := params[key].(bool)
		return b
	}
	return false
}

func (s *Site) parseFile(b []byte, ext string) (*model.Page, parse.FrontMatter) {
	var fm parse.FrontMatter
	switch ext {
	case ".html", ".htm":
		return parse.HTML(b), fm
	case ".adoc", ".asciidoc":
		pg := parse.AsciiDoc(b, s.mdOpts)
		return pg, parse.FrontMatter{Title: pg.Title, Aliases: pg.Aliases}
	}
	fm, _, _ = parse.SplitFrontMatter(b)
	return parse.MarkdownWith(b, s.mdOpts), fm
}

// findRepoRoot walks up from dir to the nearest folder that looks like the
// root of a docs repository: it has .git, a docsbot config or a site
// generator config. Without one it returns dir.
func findRepoRoot(dir string) string {
	markers := []string{".git", "docsbot.yml", "docsbot.yaml", "mkdocs.yml", "hugo.toml", "docusaurus.config.js", "docusaurus.config.ts", "conf.py", "antora.yml", "astro.config.mjs", "mint.json", "docs.json"}
	for d := dir; ; d = filepath.Dir(d) {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(d, m)); err == nil {
				return d
			}
		}
		if filepath.Dir(d) == d {
			return dir
		}
	}
}

func isUnder(rel, dir string) bool {
	return dir == "." || rel == dir || strings.HasPrefix(rel, dir+"/") || strings.HasPrefix(dir, rel+"/")
}

func isStatic(rel string, dirs []string) bool {
	for _, d := range dirs {
		if d != "." && isUnder(rel, d) {
			return true
		}
	}
	return false
}

// routed is the route of the file at content-relative rel, whose route by
// the generator's rules is key: a routes pattern it matches decides, then
// the routes folder it is in.
func (s *Site) routed(rel, key string, routes map[string]string) string {
	if k, ok := patternRoute(rel, s.patterns); ok {
		return k
	}
	return applyRoutes(key, routes)
}

// applyRoutes moves a page under the published path of its content folder,
// using the longest matching folder in routes.
func applyRoutes(key string, routes map[string]string) string {
	best, to := "", ""
	for from, t := range routes {
		if patternVar.MatchString(from) {
			continue // a pattern, applied to file paths by routed
		}
		f := "/" + strings.ToLower(strings.Trim(filepath.ToSlash(from), "/"))
		if f != "/" && len(f) > len(best) && (key == f || strings.HasPrefix(key, f+"/")) {
			best, to = f, t
		}
	}
	if best == "" {
		return key
	}
	return RouteKey("/" + strings.Trim(to, "/") + strings.TrimPrefix(key, best))
}

// detectContent finds the content root of common docs generators: the first
// candidate folder that holds at least one page. A folder that exists but has no
// pages (Astro's src/pages, which holds .astro files) is passed over.
func detectContent(root string) string {
	for _, c := range []string{"content/en", "content/docs", "content", "docs/content", "src/content/docs", "src/content", "docs", "doc", "documentation", "pages", "src/pages", "modules/ROOT/pages"} {
		if hasPages(filepath.Join(root, c)) {
			return c
		}
	}
	return "."
}

// hasPages reports whether dir holds a page file, skipping the folders the
// content walk skips.
func hasPages(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if pageExts[strings.ToLower(filepath.Ext(p))] {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

var numericPrefix = regexp.MustCompile(`^\d+[-_.]`)

// localRoute is the published path of a source file, honouring url and slug front matter.
func localRoute(rel string, fm parse.FrontMatter, generator string) string {
	if fm.URL != "" {
		return RouteKey(fm.URL)
	}
	dir := path.Dir(rel)
	if dir == "." {
		dir = ""
	}
	name := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	if generator == "docusaurus" {
		// Docusaurus drops number prefixes used for ordering, and honours slug and id
		var segs []string
		for _, sgm := range strings.Split(dir, "/") {
			segs = append(segs, numericPrefix.ReplaceAllString(sgm, ""))
		}
		dir = strings.Join(segs, "/")
		name = numericPrefix.ReplaceAllString(name, "")
		if strings.HasPrefix(fm.Slug, "/") {
			return RouteKey(fm.Slug)
		}
		if fm.ID != "" {
			name = fm.ID
		}
	}
	if IsIndexFile(rel) {
		return RouteKey("/" + dir)
	}
	if fm.Slug != "" {
		name = fm.Slug
	}
	return RouteKey("/" + path.Join(dir, name))
}

// dedupeKeys keeps keys unique when two files map to one route (foo.md and
// foo/index.md), and returns the clashes.
func dedupeKeys(pages []*model.Page) map[string][]string {
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Path < pages[j].Path })
	seen := map[string]int{}
	first := map[string]string{}
	dups := map[string][]string{}
	for _, p := range pages {
		k := p.Key
		if n := seen[k]; n > 0 {
			if len(dups[k]) == 0 {
				dups[k] = []string{first[k]}
			}
			dups[k] = append(dups[k], p.RepoPath)
			p.Key = fmt.Sprintf("%s~%d", k, n)
		} else {
			first[k] = p.RepoPath
		}
		seen[k]++
	}
	return dups
}

func keep(rel string, include, exclude []string) bool {
	if len(include) > 0 {
		ok := false
		for _, g := range include {
			if Match(g, rel) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	for _, g := range exclude {
		if Match(g, rel) {
			return false
		}
	}
	return true
}

// Match reports whether rel matches glob, one path segment at a time: a
// segment of "**" matches any number of folders (none included), and any
// other segment is a path.Match pattern, so * stays within one folder.
// "docs/v2/2.*/**" matches every page under each docs/v2/2.x folder.
func Match(glob, rel string) bool {
	return matchSegs(strings.Split(glob, "/"), strings.Split(rel, "/"))
}

func matchSegs(glob, rel []string) bool {
	for len(glob) > 0 {
		if glob[0] == "**" {
			for len(glob) > 1 && glob[1] == "**" {
				glob = glob[1:]
			}
			if len(glob) == 1 {
				return true // a trailing ** matches the folder itself and everything below
			}
			for i := 0; i <= len(rel); i++ {
				if matchSegs(glob[1:], rel[i:]) {
					return true
				}
			}
			return false
		}
		if len(rel) == 0 {
			return false
		}
		if ok, _ := path.Match(glob[0], rel[0]); !ok {
			return false
		}
		glob, rel = glob[1:], rel[1:]
	}
	return len(rel) == 0
}

func (s *Site) localLLMSTxt() model.LLMSTxt {
	for _, c := range append([]string{s.Content}, s.Static...) {
		rel := path.Join(c, "llms.txt")
		actual, ok := s.files[strings.ToLower(rel)]
		if !ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.Root, actual))
		if err != nil {
			continue
		}
		return model.LLMSTxt{Location: actual, Found: true, Size: len(b), Links: parse.LLMSTxtLinks(b), Text: string(b)}
	}
	return model.LLMSTxt{Location: "the content root or static folders"}
}

// detectGenerator recognises static site generators whose link rules differ.
func detectGenerator(root string) string {
	checks := []struct {
		gen   string
		files []string
	}{
		{"hugo", []string{"hugo.toml", "hugo.yaml", "hugo.yml", "hugo.json", "config/_default/hugo.toml", "config/_default/hugo.yaml", "config/_default/hugo.yml", "config/_default/hugo.json"}},
		{"docusaurus", []string{"docusaurus.config.js", "docusaurus.config.ts", "docusaurus.config.mjs"}},
		{"mkdocs", []string{"mkdocs.yml", "mkdocs.yaml"}},
		{"sphinx", []string{"conf.py", "docs/conf.py", "source/conf.py"}},
		{"antora", []string{"antora.yml", "antora-playbook.yml"}},
		{"astro", []string{"astro.config.mjs", "astro.config.ts"}},
		{"mintlify", []string{"mint.json", "docs.json"}},
		{"nextjs", []string{"next.config.js", "next.config.mjs", "next.config.ts", "next.config.cjs"}},
		{"jekyll", []string{"_config.yml"}},
	}
	for _, c := range checks {
		for _, f := range c.files {
			if _, err := os.Stat(filepath.Join(root, f)); err == nil {
				return c.gen
			}
		}
	}
	return ""
}

var termIDRe = regexp.MustCompile(`(?i)autoDefinitionTermID["']?\s*[:=]\s*true`)

func hugoTermIDs(root string) bool {
	for _, f := range []string{"hugo.toml", "hugo.yaml", "hugo.yml", "hugo.json", "config.toml", "config/_default/hugo.toml", "config/_default/hugo.yaml", "config/_default/hugo.yml", "config/_default/markup.toml", "config/_default/markup.yaml"} {
		if b, err := os.ReadFile(filepath.Join(root, f)); err == nil && termIDRe.Match(b) {
			return true
		}
	}
	return false
}

// resolveIncludes finds each included file, then adds its headings, anchors
// and links to pg. Links from an include keep the include's own file and
// line (Link.From), so a broken link in a partial is reported once, where it
// is written, however many pages include it.
func (s *Site) resolveIncludes(pg *model.Page, contentAbs string, depth int) {
	if depth > 3 {
		return
	}
	incs := pg.Includes
	var nested []model.Include
	for i := range incs {
		inc := &incs[i]
		if depth > 0 && inc.Path != "" {
			continue
		}
		target := strings.TrimPrefix(inc.Target, "/")
		var cands []string
		dir := path.Dir(pg.RepoPath)
		if strings.HasPrefix(inc.Target, "@site/") {
			cands = append(cands, strings.TrimPrefix(inc.Target, "@site/"))
		}
		if !strings.HasPrefix(inc.Target, "/") {
			cands = append(cands, path.Join(dir, target))
		}
		cands = append(cands, path.Join(s.Content, target), target)
		if inc.Kind == "shortcode" && !strings.HasPrefix(inc.Target, "/") && !strings.HasPrefix(inc.Target, ".") {
			// Hugo sites such as opentelemetry.io look an include up in the
			// _includes folder of the page's section, then of each section above
			for d := path.Dir(pg.Path); ; d = path.Dir(d) {
				cands = append(cands, path.Join(s.Content, d, "_includes", target))
				if d == "." || d == "/" || d == "" {
					break
				}
			}
		}
		for _, d := range s.includeDirs {
			cands = append(cands, path.Join(d, target))
		}
		for _, c := range cands {
			for _, ext := range []string{"", ".md", ".mdx", ".adoc"} {
				if actual, ok := s.files[strings.ToLower(path.Clean(c+ext))]; ok {
					inc.Path = actual
					break
				}
			}
			if inc.Path != "" {
				break
			}
		}
		if inc.Path == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.Root, filepath.FromSlash(inc.Path)))
		if err != nil {
			continue
		}
		sub, _ := s.parseFile(b, strings.ToLower(path.Ext(inc.Path)))
		for a := range sub.Anchors {
			pg.Anchors[a] = true
		}
		// headings stay with the partial: their position in the page is unknown
		inCond := conditionalLines(b)
		for _, l := range sub.Links {
			if l.From == "" {
				l.From = inc.Path
				l.FromModule = inc.Kind == "import"
				l.Conditional = inCond(l.Line)
			}
			pg.Links = append(pg.Links, l)
		}
		// code keeps its file too, so findings in it go where it is written
		for _, cb := range sub.CodeBlocks {
			if cb.From == "" {
				cb.From = inc.Path
			}
			pg.CodeBlocks = append(pg.CodeBlocks, cb)
		}
		for _, sp := range sub.InlineCode {
			if sp.From == "" {
				sp.From = inc.Path
			}
			pg.InlineCode = append(pg.InlineCode, sp)
		}
		for _, para := range sub.Paragraphs {
			if para.From == "" {
				para.From = inc.Path
			}
			pg.Paragraphs = append(pg.Paragraphs, para)
		}
		pg.Words += sub.Words
		// nested includes resolve relative to the partial
		subPage := &model.Page{RepoPath: inc.Path, Anchors: pg.Anchors, Includes: sub.Includes}
		if rel, ok := strings.CutPrefix(inc.Path, s.Content+"/"); ok {
			subPage.Path = rel // nested includes are looked up from the partial's section
		}
		s.resolveIncludes(subPage, contentAbs, depth+1)
		pg.Links = append(pg.Links, subPage.Links...)
		for _, si := range subPage.Includes {
			si.Kind += " (nested)"
			nested = append(nested, si)
		}
	}
	pg.Includes = append(incs, nested...)
}

// tmplAction matches the Go template actions that open and close a block.
var tmplAction = regexp.MustCompile(`\{\{-?\s*(if|with|range|block|define|end)\b[^}]*\}\}`)

// conditionalLines reports whether a line of an included file is inside a
// template {{ if }} or {{ with }} block. Hugo include partials that take
// parameters use them, so what such a block holds renders on some including
// pages only.
func conditionalLines(b []byte) func(line int) bool {
	type span struct{ from, to int }
	var spans []span
	if bytes.Contains(b, []byte("{{")) {
		type open struct {
			cond bool
			line int
		}
		var stack []open
		lineAt := func(off int) int { return 1 + bytes.Count(b[:off], []byte("\n")) }
		for _, m := range tmplAction.FindAllSubmatchIndex(b, -1) {
			kw := string(b[m[2]:m[3]])
			if kw != "end" {
				stack = append(stack, open{kw == "if" || kw == "with", lineAt(m[0])})
				continue
			}
			if len(stack) == 0 {
				continue
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if top.cond {
				spans = append(spans, span{top.line, lineAt(m[0])})
			}
		}
	}
	return func(line int) bool {
		for _, s := range spans {
			if line >= s.from && line <= s.to {
				return true
			}
		}
		return false
	}
}
