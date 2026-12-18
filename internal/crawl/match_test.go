package crawl

import "testing"

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		glob, rel string
		want      bool
	}{
		// a literal folder and everything below it
		{"docs/v2/**", "docs/v2", true},
		{"docs/v2/**", "docs/v2/2.0/index.md", true},
		{"docs/v2/**", "docs/v20/index.md", false},
		// a wildcard before /** still reaches every level below (Jaeger's
		// version folders: docs/v2/2.0 ... docs/v2/2.22)
		{"docs/v2/2.*/**", "docs/v2/2.0/_index.md", true},
		{"docs/v2/2.*/**", "docs/v2/2.22/storage/kafka.md", true},
		{"docs/v2/2.*/**", "docs/v2/2.22/a/b/c.md", true},
		{"docs/v2/2.*/**", "docs/v2/_dev/storage/kafka.md", false},
		{"docs/*/**", "docs/v1/1.76/deployment/cli.md", true},
		// ** in the middle matches any number of folders, none included
		{"docs/**/index.md", "docs/index.md", true},
		{"docs/**/index.md", "docs/a/b/index.md", true},
		{"docs/**/index.md", "docs/a/b/other.md", false},
		// **/ at the start
		{"**/README.md", "README.md", true},
		{"**/README.md", "a/b/README.md", true},
		// one * stays within one folder
		{"docs/*.md", "docs/a.md", true},
		{"docs/*.md", "docs/a/b.md", false},
		{"docs/v2/2.*/*", "docs/v2/2.0/index.md", true},
		{"docs/v2/2.*/*", "docs/v2/2.0/a/index.md", false},
		// a segment that only contains ** with other characters is a normal glob
		{"docs/**.md", "docs/a.md", true},
		{"blog/**", "blog", true},
		{"blog", "blog", true},
		{"blog", "blog/a.md", false},
	} {
		if got := Match(c.glob, c.rel); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.glob, c.rel, got, c.want)
		}
	}
}
