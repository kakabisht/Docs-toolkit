package crawl

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A versioned Hugo site in the style of the Jaeger docs: each version folder
// under content/docs/v2 is mounted at /docs/<version>, and the _dev folder,
// which the version mount excludes, is mounted at /docs/2.dev.
const versionedHugo = `module:
  mounts:
    - source: content
      target: content
      files: ['! docs/v?']
    - source: content/docs/v2
      target: content/docs
      files: '! _*'
    - source: content/docs/v2/_dev
      target: content/docs/2.dev
    - source: assets
      target: assets
`

func loadVersioned(t *testing.T) *Site {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"hugo.yaml":                                     versionedHugo,
		"content/_index.md":                             "# Home\n",
		"content/get-in-touch.md":                       "# Get in touch\n",
		"content/download.md":                           "# Download\n",
		"content/docs/v2/_index.md":                     "---\ntitle: v2\n---\n",
		"content/docs/v2/2.23/_index.md":                "---\ntitle: Intro\n---\n[Hear from you](/get-in-touch/)\n",
		"content/docs/v2/2.23/deployment/_index.md":     "---\ntitle: Deployment\n---\n[Download](../../../download/)\n",
		"content/docs/v2/2.23/architecture/sampling.md": "---\ntitle: Sampling\naliases: [../sampling]\n---\n",
		"content/docs/v2/2.23/operator.md":              "---\ntitle: Operator\n---\n[Sampling](/docs/2.23/sampling/)\n",
		"content/docs/v2/_dev/_index.md":                "---\ntitle: Intro\naliases: [next-release-v2]\n---\n",
		"content/docs/v2/_dev/getting-started.md":       "---\ntitle: Getting started\n---\n",
		"content/docs/_includes/snippet.md":             "Shared text\n",
	})
	s, err := LoadLocal(root, LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHugoMountsPublishVersionFolders(t *testing.T) {
	s := loadVersioned(t)
	if s.Content != "content" {
		t.Fatalf("content root = %q, want content (the source of the mount at content)", s.Content)
	}
	got := map[string]string{}
	var keys []string
	for _, p := range s.Pages {
		got[p.RepoPath] = p.Key
		keys = append(keys, p.Key)
	}
	sort.Strings(keys)
	for repo, want := range map[string]string{
		"content/get-in-touch.md":                       "/get-in-touch",
		"content/docs/v2/2.23/_index.md":                "/docs/2.23",
		"content/docs/v2/2.23/deployment/_index.md":     "/docs/2.23/deployment",
		"content/docs/v2/2.23/architecture/sampling.md": "/docs/2.23/architecture/sampling",
		"content/docs/v2/_dev/_index.md":                "/docs/2.dev",
		"content/docs/v2/_dev/getting-started.md":       "/docs/2.dev/getting-started",
	} {
		if got[repo] != want {
			t.Errorf("%s: key %q, want %q (keys: %v)", repo, got[repo], want, keys)
		}
	}
	// excluded by both mounts that contain it, so Hugo never publishes it
	if k, ok := got["content/docs/v2/_index.md"]; ok {
		t.Errorf("content/docs/v2/_index.md is read as %s; no mount publishes it", k)
	}
	// a "_" folder no mount names stays a folder of partials
	if k, ok := got["content/docs/_includes/snippet.md"]; ok {
		t.Errorf("content/docs/_includes/snippet.md is read as %s; it is not mounted", k)
	}
}

func TestHugoMountedLinksResolve(t *testing.T) {
	s := loadVersioned(t)
	byRepo := map[string]int{}
	for i, p := range s.Pages {
		byRepo[p.RepoPath] = i
	}
	for _, c := range []struct{ from, href, want string }{
		{"content/docs/v2/2.23/_index.md", "/get-in-touch/", "/get-in-touch"},
		{"content/docs/v2/2.23/deployment/_index.md", "../../../download/", "/download"},
		// relative alias: ../sampling on /docs/2.23/architecture/sampling
		{"content/docs/v2/2.23/operator.md", "/docs/2.23/sampling/", "/docs/2.23/architecture/sampling"},
		// relative alias on a section: next-release-v2 on /docs/2.dev
		{"content/docs/v2/2.23/operator.md", "/docs/next-release-v2/", "/docs/2.dev"},
	} {
		i, ok := byRepo[c.from]
		if !ok {
			t.Fatalf("no page for %s", c.from)
		}
		tg := s.Resolve(s.Pages[i], c.href)
		if !tg.Exists || tg.Page == nil || tg.Page.Key != c.want {
			t.Errorf("%s -> %s: resolved to %+v, want page %s", c.from, c.href, tg, c.want)
		}
	}
}

// Sites with mounts in config/_default/module.toml (the multilingual layout
// OpenTelemetry uses in YAML) keep content/en as the content root.
func TestHugoModuleFileTOML(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"config/_default/hugo.toml": "title = 'x'\n",
		"config/_default/module.toml": `[[mounts]]
source = "content/en"
target = "content"
[[mounts]]
source = "content/fr"
target = "content"
`,
		"content/en/docs/intro.md": "# Intro\n",
		"content/fr/docs/intro.md": "# Intro\n",
	})
	s, err := LoadLocal(root, LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.Content != "content/en" {
		t.Fatalf("content root = %q, want content/en", s.Content)
	}
	if len(s.Pages) != 1 || s.Pages[0].Key != "/docs/intro" {
		t.Fatalf("pages = %d, first key %q; want one page at /docs/intro", len(s.Pages), s.Pages[0].Key)
	}
}

func TestHugoFilesAllow(t *testing.T) {
	for _, c := range []struct {
		rel   string
		files []string
		want  bool
	}{
		{"docs/v2/2.23/intro.md", []string{"! docs/v?"}, false}, // a folder above matches
		{"docs/v2x/intro.md", []string{"! docs/v?"}, true},
		{"_dev/intro.md", []string{"! _*"}, false},
		{"2.23/intro.md", []string{"! _*"}, true},
		{"README.md", []string{"! {**/,}README.md"}, false},
		{"app/README.md", []string{"! {**/,}README.md"}, false},
		{"app/intro.md", []string{"! {**/,}README.md"}, true},
		{"guide/intro.md", []string{"guide/**"}, true}, // include patterns
		{"blog/post.md", []string{"guide/**"}, false},
		{"anything.md", nil, true},
	} {
		if got := hugoFilesAllow(c.rel, c.files); got != c.want {
			t.Errorf("hugoFilesAllow(%q, %q) = %v, want %v", c.rel, c.files, got, c.want)
		}
	}
}
