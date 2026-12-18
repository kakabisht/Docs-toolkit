package crawl

import "testing"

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
