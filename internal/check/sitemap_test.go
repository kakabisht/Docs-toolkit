package check

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// A sitemap asks search engines to index the pages it lists; a page marked
// noindex asks them not to. Lumen, like Jaeger, marks its old versions
// noindex but still lists them.
func TestSitemapNoIndex(t *testing.T) {
	s := &crawl.Site{Mode: crawl.Live, SitemapFrom: map[string]string{}}
	add := func(u string, noindex bool) {
		s.Pages = append(s.Pages, &model.Page{Key: strings.TrimPrefix(u, "https://"), URL: u, Source: "sitemap", Status: 200, NoIndex: noindex, Title: u})
		s.Sitemap = append(s.Sitemap, u)
		s.SitemapFrom[u] = "https://docs.example.test/sitemap.xml"
	}
	add("https://docs.example.test/", false)
	for _, v := range []string{"1.0", "1.1"} {
		for i := 0; i < 3; i++ {
			add(fmt.Sprintf("https://docs.example.test/docs/%s/p%d/", v, i), true)
		}
	}
	add("https://docs.example.test/docs/2.0/p0/", false)
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		if f.Rule == "sitemap-noindex" {
			got = append(got, f.File+" | "+f.Message)
		}
	}
	if len(got) != 1 {
		t.Fatalf("sitemap-noindex findings: %v", got)
	}
	for _, want := range []string{"https://docs.example.test/sitemap.xml |", "6 of the 8 URLs", "/docs/1.0/ (3)", "/docs/1.1/ (3)"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("%q doesn't say %q", got[0], want)
		}
	}
}
