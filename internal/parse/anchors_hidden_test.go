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
