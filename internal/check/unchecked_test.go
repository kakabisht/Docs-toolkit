package check

import (
	"context"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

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
`

// A link to a page the run excludes is not broken, whatever the fragment:
// the page is published, it just isn't checked. A page Hugo doesn't write
// (build.render: link) is not checked either, so its title isn't compared.
func TestUncheckedPagesAreNotReported(t *testing.T) {
	dir := writeSite(t, map[string]string{
		"hugo.yaml":                       versionedHugo,
		"content/_index.md":               "# Lumen\n\n[Intro](/docs/2.23/)\n",
		"content/docs/v2/_index.md":       "---\ntitle: v2\n---\n",
		"content/docs/v2/2.23/_index.md":  "---\ntitle: Introduction\n---\n\n[FAQ](faq/) and [ports](faq.md#ports), [the next FAQ](/docs/2.dev/faq/#ports).\n",
		"content/docs/v2/2.23/faq.md":     "---\ntitle: FAQ\n---\n## Ports\n",
		"content/docs/v2/2.23/sidebar.md": "---\ntitle: Introduction\nbuild:\n  render: link\n---\n[Broken](/nowhere/)\n",
		"content/docs/v2/_dev/_index.md":  "---\ntitle: Next\n---\n[FAQ](faq/)\n",
		"content/docs/v2/_dev/faq.md":     "---\ntitle: FAQ next\n---\n## Ports\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true, Exclude: []string{"docs/v2/2.23/faq.md", "docs/v2/_dev/**"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		t.Errorf("unexpected finding: %s:%d %s %s", f.File, f.Line, f.Rule, f.Message)
	}
}

// A page whose headings a shortcode writes (Jaeger's CLI flags page, built
// from data files by {{< cli/tools-list >}}) has ids docsbot can't see. A
// missing anchor on it is info, with the shortcode named; on a page whose
// shortcodes are known not to write headings, it is still an error.
func TestAnchorsAShortcodeMayWrite(t *testing.T) {
	dir := writeSite(t, map[string]string{
		"hugo.yaml":          "title: Lumen\n",
		"content/_index.md":  "# Lumen\n\n[Collector flags](cli/#lumen-collector), [figure](figure/#missing), [alert](alert/#missing), [example](example/#missing)\n",
		"content/cli.md":     "---\ntitle: CLI flags\n---\n\nFlags for each binary:\n\n{{< cli/tools-list >}}\n",
		"content/figure.md":  "---\ntitle: Figure\n---\n\n{{< figure src=\"/img/a.png\" >}}\n",
		"content/alert.md":   "---\ntitle: Alert\n---\n\n{{< alert >}}\nCareful.\n{{< /alert >}}\n",
		"content/example.md": "---\ntitle: Example\n---\n\n```\n{{< cli/tools-list >}}\n```\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]finding.Finding{}
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		got[f.Target] = f
	}
	if f := got["cli/#lumen-collector"]; f.Rule != "link-missing-anchor" || f.Severity != finding.Info || !strings.Contains(f.Message, "cli/tools-list") {
		t.Errorf("anchor a shortcode may write: %+v", f)
	}
	for _, k := range []string{"figure/#missing", "alert/#missing", "example/#missing"} {
		if f := got[k]; f.Rule != "link-missing-anchor" || f.Severity != finding.Error {
			t.Errorf("%s: %+v, want an error", k, f)
		}
	}
}
