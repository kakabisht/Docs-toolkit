package parse

import (
	"strings"
	"testing"
)

func TestAnchorsHidden(t *testing.T) {
	cases := []struct{ html, want string }{
		{`<script src="/assets/javascript/anchor.min.js"></script><h2>Line Breaks</h2><h2 id="x">X</h2>`, "anchor.min.js"},
		{`<script src="/js/anchorli.js?v=2"></script><h2 id="spec">Spec</h2>`, "anchorli.js"},
		{`<h2>One</h2><p>a</p><script>anchors.add('h2');</script>`, "AnchorJS"},
		{`<h2>One</h2><h2>Two</h2>`, "none of the page's headings has an id"},
		{`<h2 id="one">One</h2><h2>Two</h2><script src="/js/app.js"></script>`, ""},
		{`<h2><a id="one"></a>One</h2><h2 id="two">Two</h2>`, ""},
	}
	for _, c := range cases {
		got := HTML([]byte("<html><body>" + c.html + "</body></html>")).AnchorsHidden
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.html, got, c.want)
		}
	}
}

// TestReferenceLinkLine reports a reference-style link at the line its URL
// is written on, where it can be fixed.
func TestReferenceLinkLine(t *testing.T) {
	src := "# Lumen\n\nRead the [release notes][notes] and [the guide].\n\nAn [inline](https://lumen.example/a) link.\n\n[notes]:\n  https://lumen.example/notes\n[The Guide]: guide.md\n"
	p := Markdown([]byte(src))
	got := map[string][3]int{}
	for _, l := range p.Links {
		r := 0
		if l.Reference {
			r = 1
		}
		got[l.Href] = [3]int{l.Line, l.TextLine, r}
	}
	want := map[string][3]int{
		"https://lumen.example/notes": {8, 3, 1},
		"guide.md":                    {9, 3, 1},
		"https://lumen.example/a":     {5, 0, 0},
	}
	for h, w := range want {
		if got[h] != w {
			t.Errorf("%s: got line, text line, reference %v, want %v", h, got[h], w)
		}
	}
}

// A page that moved its sections forwards old anchors with a script: the
// anchors in its map lead somewhere, the others land on its fallback page.
func TestForwardedAnchors(t *testing.T) {
	src := `<html><body><h1 id="docs">Docs</h1><script>(function(){var o={"#quickstart":"getting-started/quickstart","#security_authz":"security/authorization"},n=window.location.hash;if(n&&o[n])window.location.replace("/44/"+o[n]);else window.location.replace("/44/getting-started/introduction")})()</script></body></html>`
	p := HTML([]byte(src))
	if p.AnchorRedirects["security_authz"] != "security/authorization" || p.AnchorRedirects["quickstart"] == "" || len(p.AnchorRedirects) != 2 {
		t.Errorf("forwarded anchors: %v", p.AnchorRedirects)
	}
	if !strings.Contains(p.AnchorsHidden, "forwards old anchors with a script") {
		t.Errorf("AnchorsHidden = %q", p.AnchorsHidden)
	}
	// a script that reads the hash for something else is not a forwarder
	q := HTML([]byte(`<html><body><h2 id="a">A</h2><script>var tab = location.hash; show(tab);</script></body></html>`))
	if q.AnchorsHidden != "" || len(q.AnchorRedirects) != 0 {
		t.Errorf("a script that only reads the hash: %q %v", q.AnchorsHidden, q.AnchorRedirects)
	}
}

// Robots meta tags: a page that asks search engines not to index it.
func TestNoIndex(t *testing.T) {
	for src, want := range map[string]bool{
		`<meta name="robots" content="noindex, nofollow">`: true,
		`<meta name="ROBOTS" content="NOINDEX">`:           true,
		`<meta name="googlebot" content="noindex">`:        true,
		`<meta name="robots" content="index, follow">`:     false,
		`<meta name="description" content="noindex">`:      false,
	} {
		if got := HTML([]byte("<html><head>" + src + "</head><body><h1>T</h1></body></html>")).NoIndex; got != want {
			t.Errorf("%s: NoIndex = %v, want %v", src, got, want)
		}
	}
}

// Docsy writes a card with an H5 for each child page on a section page. The
// theme writes those headings, so they are not part of the page's outline,
// but their links and ids still count.
func TestDocsySectionCardsAreNotHeadings(t *testing.T) {
	src := `<html><body><main><h1>Architecture</h1><h2 id="roles">Roles</h2><div class=section-index><hr class=panel-line><div class=entry><h5><a href=/docs/apis/>APIs</a></h5><p>The APIs.</p></div></div></main></body></html>`
	p := HTML([]byte(src))
	for _, h := range p.Headings {
		if h.Text == "APIs" {
			t.Errorf("the section card's H5 is a heading: %+v", p.Headings)
		}
	}
	if len(p.Headings) != 2 {
		t.Errorf("headings: %+v", p.Headings)
	}
	found := false
	for _, l := range p.Links {
		found = found || l.Href == "/docs/apis/"
	}
	if !found {
		t.Error("the card's link is not read")
	}
}
