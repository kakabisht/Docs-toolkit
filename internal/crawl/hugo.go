package crawl

import (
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
}

// hugoConfig is the part of a Hugo site's configuration that decides where
// content files are published.
type hugoConfig struct {
	ContentDir string
	Mounts     []hugoMount
}

// readHugoConfig reads contentDir and module mounts from the site config.
// Mounts may live in hugo.* or config.* under module.mounts, or at the top
// level of config/_default/module.*. Files that fail to parse are skipped.
func readHugoConfig(root string) hugoConfig {
	var hc hugoConfig
	for _, base := range []string{"hugo", "config", "config/_default/hugo", "config/_default/config"} {
		for _, ext := range []string{".toml", ".yaml", ".yml", ".json"} {
			m := readConfigMap(filepath.Join(root, base+ext))
			if m == nil {
				continue
			}
			if hc.ContentDir == "" {
				hc.ContentDir, _ = m["contentDir"].(string)
			}
			if mod, ok := m["module"].(map[string]any); ok {
				hc.Mounts = append(hc.Mounts, parseMounts(mod["mounts"])...)
			}
		}
	}
	for _, ext := range []string{".toml", ".yaml", ".yml", ".json"} {
		if m := readConfigMap(filepath.Join(root, "config/_default/module"+ext)); m != nil {
			hc.Mounts = append(hc.Mounts, parseMounts(m["mounts"])...)
		}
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
		if m.Target == "content" && hasPages(filepath.Join(root, m.Source)) {
			return m.Source
		}
	}
	if hc.ContentDir != "" && hasPages(filepath.Join(root, hc.ContentDir)) {
		return cleanRel(hc.ContentDir)
	}
	return ""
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
