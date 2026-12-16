package crawl

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"gopkg.in/yaml.v3"

	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// hugoMount is a content mount from a Hugo site's module configuration.
// Source and Target are relative to the repo root; Files holds Hugo's
// include and exclude globs ("! pattern" excludes).
type hugoMount struct {
	Source string
	Target string
	Files  []string
	// Langs are the languages the mount is for (lang, or sites.matrix.languages
	// in newer Hugo versions); empty means every language.
	Langs []string
}

// forLang reports whether the mount publishes content for lang.
func (m hugoMount) forLang(lang string) bool {
	if len(m.Langs) == 0 {
		return true
	}
	for _, l := range m.Langs {
		if strings.EqualFold(l, lang) {
			return true
		}
	}
	return false
}

// hugoConfig is the part of a Hugo site's configuration that decides where
// content files are published.
type hugoConfig struct {
	ContentDir string
	Mounts     []hugoMount
	// DefaultLang is defaultContentLanguage (en when unset). Its pages are
	// served at the site root, or under /<lang> when InSubdir is set.
	DefaultLang string
	InSubdir    bool
	// Languages maps each configured language to its contentDir, "" when the
	// language gets its content from mounts.
	Languages map[string]string
	// Docsy is set when the site uses the Docsy theme, whose section pages
	// list their children and whose sidebar lists the section's pages.
	Docsy bool
	// SidebarCompact is Docsy's params.ui.sidebar_menu_compact: the sidebar
	// shows only the current page's branch, not the whole section.
	SidebarCompact bool
}

var hugoExts = []string{".toml", ".yaml", ".yml", ".json"}

// readHugoConfig reads contentDir, languages, the theme and module mounts
// from the site config. Mounts may live in hugo.* or config.* under
// module.mounts, or at the top level of config/_default/module.*; Hugo's
// config folder may also split params and languages into files of their own.
// Files that fail to parse are skipped.
func readHugoConfig(root string) hugoConfig {
	hc := hugoConfig{Languages: map[string]string{}}
	var params map[string]any
	readLanguages := func(v any) {
		langs, _ := v.(map[string]any)
		for lang, lv := range langs {
			dir := ""
			if lm, ok := lv.(map[string]any); ok {
				if d, _ := lm["contentDir"].(string); d != "" {
					dir = cleanRel(d)
				}
			}
			hc.Languages[strings.ToLower(lang)] = dir
		}
	}
	readModule := func(mod map[string]any) {
		hc.Mounts = append(hc.Mounts, parseMounts(mod["mounts"])...)
		imports, _ := mod["imports"].([]any)
		if l, ok := mod["imports"].([]map[string]any); ok {
			for _, x := range l {
				imports = append(imports, x)
			}
		}
		for _, x := range imports {
			if im, ok := x.(map[string]any); ok && strings.Contains(strings.ToLower(fmt.Sprint(im["path"])), "docsy") {
				hc.Docsy = true
			}
		}
	}
	for _, base := range []string{"hugo", "config", "config/_default/hugo", "config/_default/config"} {
		for _, ext := range hugoExts {
			m := readConfigMap(filepath.Join(root, base+ext))
			if m == nil {
				continue
			}
			if hc.ContentDir == "" {
				hc.ContentDir, _ = m["contentDir"].(string)
			}
			if hc.DefaultLang == "" {
				hc.DefaultLang, _ = m["defaultContentLanguage"].(string)
			}
			if b, ok := m["defaultContentLanguageInSubdir"].(bool); ok {
				hc.InSubdir = b
			}
			readLanguages(m["languages"])
			if mod, ok := m["module"].(map[string]any); ok {
				readModule(mod)
			}
			for _, t := range stringList(m["theme"]) {
				if strings.Contains(strings.ToLower(t), "docsy") {
					hc.Docsy = true
				}
			}
			if p, ok := m["params"].(map[string]any); ok && params == nil {
				params = p
			}
		}
	}
	for _, ext := range hugoExts {
		if m := readConfigMap(filepath.Join(root, "config/_default/module"+ext)); m != nil {
			readModule(m)
		}
		if m := readConfigMap(filepath.Join(root, "config/_default/languages"+ext)); m != nil {
			readLanguages(map[string]any(m))
		}
		if m := readConfigMap(filepath.Join(root, "config/_default/params"+ext)); m != nil && params == nil {
			params = m
		}
	}
	if fi, err := os.Stat(filepath.Join(root, "themes", "docsy")); err == nil && fi.IsDir() {
		hc.Docsy = true
	}
	if ui, ok := params["ui"].(map[string]any); ok {
		hc.SidebarCompact, _ = ui["sidebar_menu_compact"].(bool)
	}
	hc.DefaultLang = strings.ToLower(hc.DefaultLang)
	if hc.DefaultLang == "" {
		hc.DefaultLang = "en"
	}
	return hc
}

func readConfigMap(p string) map[string]any {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var m map[string]any
	if strings.HasSuffix(p, ".toml") {
		if _, err := toml.Decode(string(b), &m); err != nil {
			return nil
		}
	} else if err := yaml.Unmarshal(b, &m); err != nil { // YAML is a superset of JSON
		return nil
	}
	return m
}

func parseMounts(v any) []hugoMount {
	var out []hugoMount
	list, _ := v.([]any)
	if l, ok := v.([]map[string]any); ok { // TOML arrays of tables
		for _, x := range l {
			list = append(list, x)
		}
	}
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		src, _ := m["source"].(string)
		tgt, _ := m["target"].(string)
		if src == "" || tgt == "" {
			continue
		}
		hm := hugoMount{Source: cleanRel(src), Target: cleanRel(tgt)}
		if l, _ := m["lang"].(string); l != "" {
			hm.Langs = []string{l}
		}
		if sites, ok := m["sites"].(map[string]any); ok {
			if mx, ok := sites["matrix"].(map[string]any); ok {
				hm.Langs = append(hm.Langs, stringList(mx["languages"])...)
			}
		}
		hm.Files = stringList(m["files"])
		// older Hugo versions: includeFiles and excludeFiles
		hm.Files = append(hm.Files, stringList(m["includeFiles"])...)
		for _, e := range stringList(m["excludeFiles"]) {
			hm.Files = append(hm.Files, "! "+e)
		}
		out = append(out, hm)
	}
	return out
}

func stringList(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	}
	return nil
}

func cleanRel(p string) string {
	return strings.Trim(path.Clean(filepath.ToSlash(p)), "/")
}

// contentRoot is the folder Hugo serves at the site root: the source of a
// mount whose target is "content", else contentDir.
func (hc hugoConfig) contentRoot(root string) string {
	for _, m := range hc.Mounts {
		if m.Target == "content" && m.forLang(hc.DefaultLang) && hasPages(filepath.Join(root, m.Source)) {
			return m.Source
		}
	}
	for _, d := range []string{hc.ContentDir, hc.Languages[hc.DefaultLang]} {
		if d != "" && hasPages(filepath.Join(root, d)) {
			return cleanRel(d)
		}
	}
	// Hugo's default is "content": content/docs is a section of it, not the
	// root. content/<lang> is kept for multilingual sites whose language
	// settings are not in a file DocsBot reads.
	for _, d := range []string{"content/" + hc.DefaultLang, "content"} {
		if hasPages(filepath.Join(root, d)) {
			return d
		}
	}
	return ""
}

// targetRel is a content mount's target relative to the content root:
// "content/docs/specs" is "docs/specs", "content" is "". ok is false for
// mounts of other components (static, assets, layouts).
func targetRel(target string) (string, bool) {
	if target == "content" {
		return "", true
	}
	if t, ok := strings.CutPrefix(target, "content/"); ok {
		return t, true
	}
	return "", false
}

// underDir reports whether rel is dir or inside it.
func underDir(rel, dir string) bool {
	return dir == "." || rel == dir || strings.HasPrefix(rel, dir+"/")
}

// outsideMounts are the content mounts of the default language whose source
// is outside the content root, such as pages a build step copies into tmp/.
// Their pages are read from the source and published at the target.
func (hc hugoConfig) outsideMounts(content string) []hugoMount {
	var out []hugoMount
	for _, m := range hc.Mounts {
		if _, ok := targetRel(m.Target); !ok || !m.forLang(hc.DefaultLang) {
			continue
		}
		if underDir(m.Source, content) || underDir(content, m.Source) {
			continue // inside the content root (contentMounts), or holding it
		}
		if hc.otherLangDir(m.Source) {
			continue // another language's content, published under /<lang>
		}
		out = append(out, m)
	}
	return out
}

// otherLangDir reports whether dir is, or is inside, the content folder of a
// language other than the default one.
func (hc hugoConfig) otherLangDir(dir string) bool {
	for lang, d := range hc.Languages {
		if lang != hc.DefaultLang && d != "" && underDir(dir, d) {
			return true
		}
	}
	for _, m := range hc.Mounts {
		if _, ok := targetRel(m.Target); ok && len(m.Langs) > 0 && !m.forLang(hc.DefaultLang) && underDir(dir, m.Source) {
			return true
		}
	}
	return false
}

// routeMount publishes the files of a repository folder (src) at a route.
type routeMount struct {
	route string // "/img/logos/32x32"
	src   string // "iconography/32x32", relative to the repository root
}

// staticMounts are the mounts that serve files at the site root (static).
func (hc hugoConfig) staticMounts() []routeMount {
	var out []routeMount
	for _, m := range hc.Mounts {
		if !m.forLang(hc.DefaultLang) {
			continue
		}
		if m.Target == "static" || strings.HasPrefix(m.Target, "static/") {
			out = append(out, routeMount{route: "/" + strings.TrimPrefix(strings.TrimPrefix(m.Target, "static"), "/"), src: m.Source})
		}
	}
	return out
}

// langMounts are the folders each language other than the default one
// publishes under /<lang>: its contentDir and the mounts made for it,
// including fallback mounts of default-language folders.
func (hc hugoConfig) langMounts() []routeMount {
	var out []routeMount
	for lang, d := range hc.Languages {
		if lang != hc.DefaultLang && d != "" {
			out = append(out, routeMount{route: "/" + lang, src: d})
		}
	}
	for _, m := range hc.Mounts {
		t, ok := targetRel(m.Target)
		if !ok {
			continue
		}
		for _, lang := range m.Langs {
			if lang = strings.ToLower(lang); lang != hc.DefaultLang {
				out = append(out, routeMount{route: path.Join("/"+lang, t), src: m.Source})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].route+out[i].src < out[j].route+out[j].src })
	return out
}

// contentMount is a Hugo mount of a folder or file inside the content root,
// with its source relative to the content root ("" for the root itself) and
// the route it is published at.
type contentMount struct {
	src   string
	route string
	files []string
}

// contentMounts keeps the mounts that publish part of the content root as
// pages. Mounts of folders outside it (generated or fetched content) are
// left out, since their pages are not read.
func (hc hugoConfig) contentMounts(content string) []contentMount {
	var out []contentMount
	for _, m := range hc.Mounts {
		if m.Target != "content" && !strings.HasPrefix(m.Target, "content/") {
			continue
		}
		if !m.forLang(hc.DefaultLang) {
			continue // another language's fallback or content: published under /<lang>
		}
		var src string
		switch {
		case m.Source == content:
		case strings.HasPrefix(m.Source, content+"/"):
			src = strings.TrimPrefix(m.Source, content+"/")
		case content == ".":
			src = m.Source
		default:
			continue
		}
		route := "/"
		if t := strings.TrimPrefix(m.Target, "content/"); t != m.Target {
			route = routeOf(t)
		}
		out = append(out, contentMount{src: src, route: route, files: m.Files})
	}
	return out
}

// mountedUnderscore reports whether a "_" folder of the content root is
// published by a mount: the folder or a folder inside it is a mount source.
// Hugo sites mount such folders to publish them (Jaeger's docs/v2/_dev).
func mountedUnderscore(rel string, mounts []contentMount) bool {
	for _, m := range mounts {
		if m.src == rel || strings.HasPrefix(m.src, rel+"/") {
			return true
		}
	}
	return false
}

// mountRoutes returns the routes a content file is published at, given its
// path relative to the content root and its key as if served from there.
// The first route is the canonical one: the content root's own mount when it
// publishes the file, else the most specific mount. ok is false when no mount
// publishes the file.
func mountRoutes(rel, key string, mounts []contentMount) (routes []string, ok bool) {
	type cand struct {
		src   string
		route string
	}
	var cands []cand
	for _, m := range mounts {
		within := rel
		prefix := ""
		if m.src != "" {
			if rel != m.src && !strings.HasPrefix(rel, m.src+"/") {
				continue
			}
			within = strings.TrimPrefix(strings.TrimPrefix(rel, m.src), "/")
			// the files of a mounted folder have keys that start with the folder's key
			prefix = routeOf(m.src)
		}
		if within != "" && !hugoFilesAllow(within, m.files) {
			continue
		}
		rest := strings.TrimPrefix(key, prefix)
		cands = append(cands, cand{m.src, RouteKey(path.Join(m.route, rest))})
	}
	// the content root's own mount first, then the most specific mount
	sort.SliceStable(cands, func(i, j int) bool {
		if (cands[i].src == "") != (cands[j].src == "") {
			return cands[i].src == ""
		}
		return len(cands[i].src) > len(cands[j].src)
	})
	seen := map[string]bool{}
	for _, c := range cands {
		if !seen[c.route] {
			seen[c.route] = true
			routes = append(routes, c.route)
		}
	}
	return routes, len(routes) > 0
}

// routeOf is the key of a folder or page file relative to the content root,
// as Hugo publishes it with no front matter.
func routeOf(rel string) string {
	if !pageExts[strings.ToLower(path.Ext(rel))] {
		rel += "/_index.md"
	}
	return localRoute(rel, parse.FrontMatter{}, "hugo")
}

// hugoFilesAllow applies a mount's files globs to a path relative to the
// mount source. A pattern matches the path or any folder above it. The file
// is excluded when an exclude pattern ("! glob") matches, and when include
// patterns exist and none matches.
func hugoFilesAllow(rel string, files []string) bool {
	var hasInclude, included bool
	for _, f := range files {
		f = strings.TrimSpace(f)
		if g, ok := strings.CutPrefix(f, "!"); ok {
			if globAny(strings.TrimSpace(g), rel) {
				return false
			}
			continue
		}
		hasInclude = true
		if globAny(f, rel) {
			included = true
		}
	}
	return !hasInclude || included
}

// globAny matches glob against rel and every folder above it, expanding one
// level of {a,b} alternatives.
func globAny(glob, rel string) bool {
	for _, g := range expandBraces(glob) {
		g = strings.TrimPrefix(g, "/")
		for p := rel; p != "." && p != ""; p = path.Dir(p) {
			if Match(g, p) {
				return true
			}
		}
	}
	return false
}

func expandBraces(g string) []string {
	i := strings.Index(g, "{")
	j := strings.Index(g, "}")
	if i < 0 || j < i {
		return []string{g}
	}
	var out []string
	for _, alt := range strings.Split(g[i+1:j], ",") {
		out = append(out, expandBraces(g[:i]+alt+g[j+1:])...)
	}
	return out
}
