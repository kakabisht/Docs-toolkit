package parse

import "testing"

func TestMarkdownlintComments(t *testing.T) {
	src := []byte(`---
title: T
---
<!-- markdownlint-disable-next-line MD001 -->
### a
### b
<!-- markdownlint-disable no-alt-text fenced-code-language -->
![](x.png)
<!-- markdownlint-enable no-alt-text -->
![](y.png)
<!-- markdownlint-capture -->
<!-- markdownlint-disable -->
## c
<!-- markdownlint-restore -->
## d <!-- markdownlint-disable-line MD025 -->
<!-- markdownlint-configure-file { "single-h1": false } -->
`)
	p := MarkdownWith(src, Options{})
	for _, c := range []struct {
		rule string
		line int
		want bool
	}{
		{"heading-skipped-level", 5, true}, // next line after the comment on line 4
		{"heading-skipped-level", 6, false},
		{"image-missing-alt", 8, true},
		{"image-missing-alt", 10, false}, // enabled again on line 9
		{"code-missing-language", 10, true},
		{"heading-skipped-level", 13, true}, // disable with no rules turns off all of them
		{"heading-skipped-level", 15, false},
		{"link-missing-anchor", 15, false},  // restored to the captured state
		{"code-missing-language", 15, true}, // ... which had it off
		{"heading-multiple-h1", 15, true},   // disable-line, and configure-file for the whole file
		{"heading-multiple-h1", 2, true},
		{"link-missing-file", 13, false}, // no markdownlint rule checks files
	} {
		if got := p.Suppressed(c.rule, c.line); got != c.want {
			t.Errorf("%s at line %d: suppressed %v, want %v (%+v)", c.rule, c.line, got, c.want, p.Suppress)
		}
	}
}

func TestCommentShortcodeIsNotContent(t *testing.T) {
	p := Markdown([]byte("Before.\n\n{{< comment >}}\nTODO: [draft](gone.md)\n{{% include \"x.md\" %}}\n{{< /comment >}}\n\nAfter.\n"))
	for _, para := range p.Paragraphs {
		if para.Text != "Before." && para.Text != "After." {
			t.Errorf("paragraph from inside the comment: %q", para.Text)
		}
	}
	if len(p.Links) != 0 || len(p.Includes) != 0 {
		t.Errorf("links %v and includes %v from inside the comment", p.Links, p.Includes)
	}
	if p.Paragraphs[1].Line != 8 {
		t.Errorf("line numbers moved: After. is on line %d, want 8", p.Paragraphs[1].Line)
	}
}

func TestIncludesAndDecorativeImages(t *testing.T) {
	p := Markdown([]byte("{{% include intro.md %}}\n\n{{% include \"exporters/jaeger.md\" %}}\n\n<img src=\"a.svg\" alt=\"\"> <img src=\"b.svg\">\n"))
	if len(p.Includes) != 2 || p.Includes[0].Target != "intro.md" || p.Includes[1].Target != "exporters/jaeger.md" {
		t.Errorf("includes %+v, want the bare and the quoted path", p.Includes)
	}
	var dec []bool
	for _, l := range p.Links {
		if l.Image {
			dec = append(dec, l.Decorative)
		}
	}
	if len(dec) != 2 || !dec[0] || dec[1] {
		t.Errorf("decorative %v, want [true false]: alt=\"\" is decorative, no alt attribute is not", dec)
	}
	h := HTML([]byte(`<main><img src="a.svg" alt=""><img src="b.svg"></main>`))
	if len(h.Links) != 2 || !h.Links[0].Decorative || h.Links[1].Decorative {
		t.Errorf("HTML images %+v", h.Links)
	}
}

// Hugo runs shortcodes inside code too; elsewhere an include shortcode in
// inline code or a code block is an example, not an include.
func TestIncludeShortcodesInCode(t *testing.T) {
	src := []byte("---\ntitle: T\n---\n\nUse `{{% include \"shared.md\" %}}` to reuse text.\n\n```md\n{{% include \"other.md\" %}}\n```\n\n{{% include real.md %}}\n")
	targets := func(opt Options) []string {
		var out []string
		for _, inc := range MarkdownWith(src, opt).Includes {
			out = append(out, inc.Target)
		}
		return out
	}
	if got := targets(Options{}); len(got) != 1 || got[0] != "real.md" {
		t.Errorf("outside Hugo: includes %v, want only real.md", got)
	}
	if got := targets(Options{ShortcodesInCode: true}); len(got) != 3 {
		t.Errorf("Hugo: includes %v, want all three", got)
	}
}
