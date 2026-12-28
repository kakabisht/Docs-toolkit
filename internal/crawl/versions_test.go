package crawl

import (
	"net/url"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

func TestVersionOf(t *testing.T) {
	v := NewVersions([]string{"docs/v1/*", "docs/v2/*"}, []string{"_dev", "2.23"})
	for _, c := range []struct {
		rel             string
		name, within    string
		versioned, curr bool
	}{
		{"docs/v2/2.23/storage/kafka.md", "2.23", "storage/kafka.md", true, true},
		{"docs/v2/_dev/storage/kafka.md", "_dev", "storage/kafka.md", true, true},
		{"docs/v2/2.10/_index.md", "2.10", "_index.md", true, false},
		{"docs/v1/1.76/deployment/cli.md", "1.76", "deployment/cli.md", true, false},
		// the page above the version folders belongs to no version
		{"docs/v2/_index.md", "", "", false, false},
		{"download.md", "", "", false, false},
	} {
		got, ok := v.Of(c.rel)
		if ok != c.versioned || got.Name != c.name || got.Within != c.within || got.Current != c.curr {
			t.Errorf("Of(%q) = %+v %v, want %q %q versioned %v current %v", c.rel, got, ok, c.name, c.within, c.versioned, c.curr)
		}
	}
	// no current versions named: every version is current
	all := NewVersions([]string{"docs/*"}, nil)
	if got, _ := all.Of("docs/1.0/a.md"); !got.Current {
		t.Error("with no current versions, a version is not current")
	}
}

// The audit and the graph measure the versions readers use: pages of the
// other versions are left out of the published view.
func TestPublishedLeavesOutOldVersions(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"hugo.yaml":                      versionedHugo,
		"content/_index.md":              "# Home\n",
		"content/docs/v2/_index.md":      "---\ntitle: v2\n---\n",
		"content/docs/v2/2.22/_index.md": "---\ntitle: Intro\n---\n",
		"content/docs/v2/2.23/_index.md": "---\ntitle: Intro\n---\n[Old](/docs/2.22/)\n",
		"content/docs/v2/_dev/_index.md": "---\ntitle: Intro\n---\n",
	})
	s, err := LoadLocal(root, LocalOptions{NoGit: true, Versions: NewVersions([]string{"docs/v2/*"}, []string{"_dev", "2.23"})})
	if err != nil {
		t.Fatal(err)
	}
	pub := s.Published()
	for _, p := range pub.Pages {
		if p.RepoPath == "content/docs/v2/2.22/_index.md" {
			t.Error("a page of an old version is in the published view")
		}
	}
	if len(pub.Pages) != len(s.Pages)-1 {
		t.Errorf("published %d of %d pages, want all but the old version's", len(pub.Pages), len(s.Pages))
	}
	// links still resolve to the old version
	if tg := pub.Resolve(pageAt(t, s, "content/docs/v2/2.23/_index.md"), "/docs/2.22/"); !tg.Exists {
		t.Error("a link to an old version no longer resolves")
	}
}

// On a live site a page's version is read from its URL path, and the routes
// of versions.published can stand for version folders.
func TestLiveVersionOf(t *testing.T) {
	s := &Site{Mode: Live}
	s.Base, _ = url.Parse("https://lumen.example.com/")
	s.Versions = LiveVersions(nil, []string{"latest"}, []PublishedVersions{{Route: "/docs/agent/:version/"}})
	for u, want := range map[string]string{
		"https://lumen.example.com/docs/agent/latest/install/": "latest",
		"https://lumen.example.com/docs/agent/3.17/install/":   "3.17",
		"https://lumen.example.com/docs/guides/install/":       "",
	} {
		v, ok := s.VersionOf(&model.Page{URL: u, FinalURL: u})
		if v.Name != want || ok != (want != "") {
			t.Errorf("%s: %+v %v, want %q", u, v, ok, want)
		}
		if ok && v.Within != "install" {
			t.Errorf("%s: within %q", u, v.Within)
		}
		if ok && v.Current != (want == "latest") {
			t.Errorf("%s: current %v", u, v.Current)
		}
	}
}

// Pages marked noindex are left out of the published view (D23), but not when
// every page is: a staging site hides itself, and says nothing about a page.
func TestPublishedNoIndex(t *testing.T) {
	page := func(k string, noindex bool) *model.Page {
		return &model.Page{Key: k, URL: "https://" + k, NoIndex: noindex}
	}
	s := &Site{Mode: Live, Pages: []*model.Page{page("lumen.example.com/a", false), page("lumen.example.com/b", true)}}
	s.Base, _ = url.Parse("https://lumen.example.com/")
	s.index()
	pub := s.Published()
	if len(pub.Pages) != 1 || pub.Pages[0].Key != "lumen.example.com/a" || pub.HiddenPages() != 0 || s.HiddenPages() != 1 {
		t.Errorf("published %d pages, %d hidden before, %d after", len(pub.Pages), s.HiddenPages(), pub.HiddenPages())
	}
	if tg := pub.Resolve(pub.Pages[0], "/b"); !tg.Exists {
		t.Error("a link to a noindex page no longer resolves")
	}
	// a page that couldn't be read stays, so what reports it still can
	failed := page("lumen.example.com/c", true)
	failed.Err = "HTTP 404"
	s.Pages = append(s.Pages, failed)
	if pub := s.Published(); len(pub.Pages) != 2 || s.HiddenPages() != 1 {
		t.Errorf("with a failed page: %d pages, %d hidden", len(pub.Pages), s.HiddenPages())
	}
	staging := &Site{Mode: Live, Pages: []*model.Page{page("lumen.example.com/a", true), page("lumen.example.com/b", true)}}
	if pub := staging.Published(); len(pub.Pages) != 2 || staging.HiddenPages() != 0 {
		t.Errorf("a site that is all noindex: %d pages left, %d hidden", len(pub.Pages), staging.HiddenPages())
	}
}
