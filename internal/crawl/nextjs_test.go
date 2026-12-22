package crawl

import (
	"path/filepath"
	"strings"
	"testing"
)

// A Next.js site in the style of prometheus.io: Markdown under docs/ served
// at /docs/, blog posts named by date, page components under src/app, and
// another repository's docs folder served at a route.
func loadNext(t *testing.T, opt LocalOptions) *Site {
	t.Helper()
	tmp := t.TempDir()
	repo, ext := filepath.Join(tmp, "site"), filepath.Join(tmp, "agent")
	writeTree(t, repo, map[string]string{
		"next.config.ts":                              "export default {}\n",
		"README.md":                                   "# Lumen website\n",
		"CONTRIBUTING.md":                             "# Contributing\n",
		"markdown-guide.md":                           "# How to write pages\n",
		"docs/introduction/overview.md":               "# Overview\n\n[Install](../guides/install.md) [Community](/community/) [Download](/download/) [Hello](/blog/2020/01/02/hello/) [Editor](/webtools/editor/)\n",
		"docs/guides/install.md":                      "# Install\n",
		"blog/README.md":                              "# How to write a post\n",
		"blog/posts/2020-01-02-hello.md":              "---\ntitle: Hello\n---\n# Hello\n",
		"src/app/page.tsx":                            "export default function Home() {}\n",
		"src/app/community/page.tsx":                  "export default function Community() {}\n",
		"src/app/community/community.md":              "# Community\n",
		"src/app/(marketing)/download/page.tsx":       "export default function Download() {}\n",
		"src/app/docs/[...slug]/page.tsx":             "export default function Doc() {}\n",
		"src/app/blog/[year]/[month]/[slug]/page.tsx": "export default function Post() {}\n",
		"src/app/_lib/hidden/page.tsx":                "export default function Hidden() {}\n",
		"public/_redirects":                           "/docs/ /docs/introduction/overview/ 302\n",
	})
	writeTree(t, ext, map[string]string{
		"docs/index.md":        "# Agent docs\n",
		"docs/config.md":       "# Configuration\n\n[main](/cmd/main.go) [other](other.md) [diagram](images/flow.png) [install](/docs/guides/install/)\n",
		"docs/other.md":        "# Other\n",
		"docs/images/flow.png": "",
	})
	opt.NoGit = true
	opt.Routes = map[string]string{"blog/posts/:year-:month-:day-:slug.md": "/blog/:year/:month/:day/:slug/"}
	opt.Mounts = append(opt.Mounts, Mount{Source: "../agent/docs", Route: "/docs/agent/latest/", Skip: []string{"index.md"},
		RootLinks: "https://github.com/lumen/agent/blob/main/"})
	s, err := LoadLocal(repo, opt)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNextJS(t *testing.T) {
	s := loadNext(t, LocalOptions{KnownRoutes: []string{"/webtools/**"}})
	if s.Generator != "nextjs" || s.Content != "." {
		t.Fatalf("generator %q, content %q", s.Generator, s.Content)
	}
	got := map[string]bool{}
	for _, p := range s.Pages {
		got[p.Key] = true
	}
	for _, k := range []string{"/docs/introduction/overview", "/docs/guides/install", "/blog/2020/01/02/hello", "/docs/agent/latest/config", "/docs/agent/latest/other"} {
		if !got[k] {
			t.Errorf("no page at %s; pages: %v", k, got)
		}
	}
	for _, k := range []string{"/readme", "/contributing", "/markdown-guide", "/blog", "/docs/agent/latest", "/src/app/community/community", "/blog/posts/2020-01-02-hello"} {
		if got[k] {
			t.Errorf("%s is read as a page", k)
		}
	}
	overview := s.Page("/docs/introduction/overview")
	for href, exists := range map[string]bool{
		"../guides/install.md":      true,
		"/community/":               true,
		"/download/":                true,
		"/":                         true,
		"/blog/2020/01/02/hello/":   true,
		"/webtools/editor/":         true,
		"/docs/nope/":               false,
		"/blog/2020/01/hello/":      false,
		"/_lib/hidden/":             false,
		"/docs/agent/latest/other/": true,
	} {
		if tg := s.Resolve(overview, href); tg.Exists != exists {
			t.Errorf("%s: %+v, want exists=%v", href, tg, exists)
		}
	}
	cfg := s.Page("/docs/agent/latest/config")
	if tg := s.Resolve(cfg, "/cmd/main.go"); tg.Kind != KindExternal || tg.URL != "https://github.com/lumen/agent/blob/main/cmd/main.go" {
		t.Errorf("/cmd/main.go in a mounted page: %+v, want the file on GitHub", tg)
	}
	if tg := s.Resolve(overview, "/cmd/main.go"); tg.Kind == KindExternal {
		t.Errorf("root_links applies outside its mount: %+v", tg)
	}
	for _, href := range []string{"other.md", "images/flow.png"} {
		if tg := s.Resolve(cfg, href); !tg.Exists {
			t.Errorf("%s in a mounted page: %+v", href, tg)
		}
	}
	if cfg.RepoPath != "../agent/docs/config.md" {
		t.Errorf("mounted page's path: %s", cfg.RepoPath)
	}
}

// A mount whose folder isn't there (not cloned yet) is noted, and links
// into its route are not checked.
func TestMissingMount(t *testing.T) {
	s := loadNext(t, LocalOptions{Mounts: []Mount{{Source: "../alerts/docs", Route: "/docs/alerting/latest/"}}})
	overview := s.Page("/docs/introduction/overview")
	if tg := s.Resolve(overview, "/docs/alerting/latest/clients/"); tg.Kind != KindOther {
		t.Errorf("link into a missing mount: %+v, want not checked", tg)
	}
	found := false
	for _, n := range s.Notes {
		found = found || strings.Contains(n, "../alerts/docs")
	}
	if !found {
		t.Errorf("no note about the missing mount: %v", s.Notes)
	}
}

// A folder fetched into docsbot's cache is read from there and named by its
// label, so findings say which repository and ref a file is from.
func TestLabelledMount(t *testing.T) {
	cache := t.TempDir()
	writeTree(t, cache, map[string]string{
		"docs/config.md":       "# Configuration\n\n[diagram](images/flow.png)\n",
		"docs/images/flow.png": "",
	})
	s := loadNext(t, LocalOptions{Mounts: []Mount{{Source: filepath.Join(cache, "docs"), Route: "/docs/alerting/latest/",
		Label: "github.com/lumen/alerts@v0.35.1/docs"}}})
	p := s.Page("/docs/alerting/latest/config")
	if p == nil {
		t.Fatal("the labelled mount's page isn't read")
	}
	if p.RepoPath != "github.com/lumen/alerts@v0.35.1/docs/config.md" {
		t.Errorf("path %s", p.RepoPath)
	}
	if tg := s.Resolve(p, "images/flow.png"); !tg.Exists {
		t.Errorf("image in the labelled mount: %+v", tg)
	}
}
