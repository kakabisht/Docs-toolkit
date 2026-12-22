package parse

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// The fuzz tests feed the parsers arbitrary documents. Each parser must not
// panic, must give the same page for the same input (rules, not models), and
// must report findings on lines that exist in the source (evidence over
// opinion). Run one for longer with, for example:
//
//	go test ./internal/parse -run '^$' -fuzz '^FuzzMarkdown$' -fuzztime 60s
//
// Without -fuzz, `go test` runs each one on its seed corpus only.

var fuzzSeeds = []string{
	"",
	"---\ntitle: Lumen\n---\n\n# Lumen\n\nSee [install](install.md#linux).\n",
	"+++\ntitle = \"Lumen\"\n+++\n## Configure {#cfg}\n\n[ref][r]\n\n[r]: https://docs.example.com/\n",
	"---\ntitle: never closed\n",
	"```sh\nlumen start --port 8080\n```\n",
	"{{< include \"partials/intro.md\" >}}\n{{% comment %}}# hidden{{% /comment %}}\n",
	"import Intro from './intro.mdx'\n\n<Link href=\"/docs/\">docs</Link>\n",
	"= Lumen\n\n== Install\n\nxref:setup.adoc#linux[Set up]\n\ninclude::partial.adoc[]\n",
	"<html><body><main><h1 id=\"top\">Lumen</h1><a href=\"/docs/#top\">x</a></main></body></html>",
	"\xef\xbb\xbf---\r\ntitle: crlf\r\n---\r\n# Lumen\r\n",
}

// addFuzzSeeds adds the built-in seeds and the fixture files with one of the
// extensions given, so the corpus starts from realistic documents.
func addFuzzSeeds(f *testing.F, exts ...string) {
	for _, s := range fuzzSeeds {
		f.Add([]byte(s))
	}
	root := filepath.Join("..", "..", "testdata", "fixtures")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		for _, ext := range exts {
			if strings.EqualFold(filepath.Ext(path), ext) {
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				f.Add(b)
			}
		}
		return nil
	})
	if err != nil {
		f.Fatalf("reading fixtures: %v", err)
	}
}

// checkPage fails when two parses of one input differ, or when a heading, link
// or code block is reported on a line the source doesn't have. A line of 0
// means unknown and is allowed.
func checkPage(t *testing.T, src []byte, a, b *model.Page, checkLines bool) {
	t.Helper()
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	jb, _ := json.Marshal(b)
	if !bytes.Equal(ja, jb) {
		t.Fatalf("same input gave different pages:\n%s\n%s", ja, jb)
	}
	if !checkLines {
		return
	}
	lines := bytes.Count(src, []byte("\n")) + 1
	bad := func(kind string, line int) {
		if line < 0 || line > lines {
			t.Errorf("%s on line %d, but the source has %d lines", kind, line, lines)
		}
	}
	for _, h := range a.Headings {
		bad("heading "+h.Text, h.Line)
	}
	for _, l := range a.Links {
		bad("link "+l.Href, l.Line)
	}
	for _, c := range a.CodeBlocks {
		bad("code block", c.Line)
	}
}

func FuzzMarkdown(f *testing.F) {
	addFuzzSeeds(f, ".md", ".mdx")
	opt := Options{DefinitionTermIDs: true, MDXLinkProps: []string{"href", "to"}}
	f.Fuzz(func(t *testing.T, src []byte) {
		checkPage(t, src, Markdown(src), Markdown(src), true)
		checkPage(t, src, MarkdownWith(src, opt), MarkdownWith(src, opt), true)
	})
}

func FuzzAsciiDoc(f *testing.F) {
	addFuzzSeeds(f, ".adoc", ".asciidoc")
	f.Fuzz(func(t *testing.T, src []byte) {
		checkPage(t, src, AsciiDoc(src, Options{}), AsciiDoc(src, Options{}), true)
	})
}

func FuzzHTML(f *testing.F) {
	addFuzzSeeds(f, ".html", ".htm")
	f.Fuzz(func(t *testing.T, src []byte) {
		// HTML pages carry no line numbers, so only panics and determinism
		// are checked.
		checkPage(t, src, HTML(src), HTML(src), false)
	})
}

func FuzzSplitFrontMatter(f *testing.F) {
	addFuzzSeeds(f, ".md")
	f.Fuzz(func(t *testing.T, src []byte) {
		_, body, removed := SplitFrontMatter(src)
		if removed < 0 || removed > bytes.Count(src, []byte("\n"))+1 {
			t.Fatalf("removed %d lines from a %d-line source", removed, bytes.Count(src, []byte("\n"))+1)
		}
		if len(body) > len(src) {
			t.Fatalf("body (%d bytes) is longer than the source (%d bytes)", len(body), len(src))
		}
	})
}
