package parse

import (
	"bytes"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// anchorScript matches scripts that add element ids in the browser:
// AnchorJS (anchor.min.js) and anchorli.js (semver.org's list items).
var anchorScript = regexp.MustCompile(`(?i)(^|/)anchor(s|li|js)?([._-][\w.-]*)?\.js(\?|$)`)

// ShortTextWords is the most words a page can have for HTML to keep its text
// in Page.Text. A sign-in wall is short; a long page's text isn't kept.
const ShortTextWords = 200

// HTML parses an HTML page. Links are taken from the main content region
// (<main>, <article> or [role=main]) when one exists, so site-wide navigation
// does not drown out the real link structure. Anchors come from the whole page.
// Chars counts the text of that region, not the page's bytes: scripts,
// styles and markup are not what a reader or an agent reads.
func HTML(src []byte) *model.Page {
	p := &model.Page{Format: "html", Anchors: map[string]bool{}}
	doc, err := html.Parse(bytes.NewReader(src))
	if err != nil {
		p.Err = err.Error()
		return p
	}
	var title, h1 string
	var mainNode, pagefind *html.Node
	var walkAll func(*html.Node)
	walkAll = func(n *html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == atom.Script && p.AnchorsHidden == "" {
			if src := attr(n, "src"); anchorScript.MatchString(src) {
				p.AnchorsHidden = "the page loads " + path.Base(strings.SplitN(src, "?", 2)[0]) + ", which adds ids in the browser"
			} else if src == "" && n.FirstChild != nil && strings.Contains(n.FirstChild.Data, "anchors.add(") {
				p.AnchorsHidden = "the page adds heading ids in the browser (AnchorJS)"
			} else if src == "" && n.FirstChild != nil && forwardsAnchors(n.FirstChild.Data) {
				p.AnchorsHidden = "the page forwards old anchors with a script"
				p.AnchorRedirects = anchorMap(n.FirstChild.Data)
			}
		}
		if n.Type == html.ElementNode {
			if id := attr(n, "id"); id != "" {
				p.Anchors[id] = true
			}
			if n.DataAtom == atom.A {
				if name := attr(n, "name"); name != "" {
					p.Anchors[name] = true
				}
			}
			switch n.DataAtom {
			case atom.Input:
				if strings.EqualFold(attr(n, "type"), "password") {
					p.PasswordField = true
				}
			case atom.Title:
				if title == "" {
					title = strings.TrimSpace(textOf(n))
				}
			case atom.Meta:
				if strings.EqualFold(attr(n, "name"), "description") && p.Description == "" {
					p.Description = attr(n, "content")
				}
				if name := strings.ToLower(attr(n, "name")); (name == "robots" || name == "googlebot") && strings.Contains(strings.ToLower(attr(n, "content")), "noindex") {
					p.NoIndex = true
				}
			case atom.Link:
				if p.Canonical == "" && strings.EqualFold(strings.TrimSpace(attr(n, "rel")), "canonical") {
					p.Canonical = strings.TrimSpace(attr(n, "href"))
				}
			case atom.Main:
				if mainNode == nil {
					mainNode = n
				}
			case atom.Article:
				if mainNode == nil {
					mainNode = n
				}
			}
			if mainNode == nil && strings.EqualFold(attr(n, "role"), "main") {
				mainNode = n
			}
			if _, ok := attrOK(n, "data-pagefind-body"); ok && pagefind == nil {
				// Pagefind's mark for the text to index: the page's content
				pagefind = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walkAll(c)
		}
	}
	walkAll(doc)
	if pagefind != nil {
		mainNode = pagefind
	}

	root := mainNode
	if root == nil {
		root = findAtom(doc, atom.Body)
		if root == nil {
			root = doc
		}
	}
	slugs := newSlugger(StyleGitHub)
	section := ""
	headingIDs := 0
	cards := 0 // inside Docsy's section cards
	var words, chars int
	var text []string // the words, while the page is short enough to keep them
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			f := strings.Fields(n.Data)
			words += len(f)
			if words <= ShortTextWords {
				text = append(text, f...)
			}
			for _, w := range f {
				chars += utf8.RuneCountInString(w) + 1
			}
		case html.ElementNode:
			switch n.DataAtom {
			case atom.Script, atom.Style, atom.Noscript, atom.Template:
				return
			case atom.Nav, atom.Aside:
				// menus and side panels inside the content region
				collectNav(n, nil, p)
				return
			case atom.Div:
				if hasClass(n, "section-index") {
					// Docsy's cards for a section's child pages: the theme writes
					// their headings, so they are not part of the page's outline
					cards++
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						walk(c)
					}
					cards--
					return
				}
			case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				if cards > 0 {
					if id := attr(n, "id"); id != "" {
						p.Anchors[id] = true
					}
					break // its links are still read below
				}
				lvl := int(n.Data[1] - '0')
				txt := strings.Join(strings.Fields(textOf(n)), " ")
				txt = strings.TrimSuffix(strings.TrimSuffix(txt, "#"), "¶")
				txt = strings.TrimSpace(txt)
				anchor := attr(n, "id")
				if anchor == "" {
					// heading anchors are often on a child <a id> or parent <section id>
					anchor = findAttrDesc(n, "id")
				}
				if anchor != "" {
					headingIDs++
				} else {
					anchor = slugs.slug(txt)
				}
				p.Anchors[anchor] = true
				section = anchor
				p.Headings = append(p.Headings, model.Heading{Level: lvl, Text: txt, Anchor: anchor})
				if lvl == 1 && h1 == "" {
					h1 = txt
				}
			case atom.A:
				if href, ok := attrOK(n, "href"); ok {
					p.Links = append(p.Links, model.Link{Href: strings.TrimSpace(href), Text: strings.Join(strings.Fields(textOf(n)), " "), Section: section})
				}
			case atom.Img:
				if src := attr(n, "src"); src != "" {
					alt, hasAlt := attrOK(n, "alt")
					p.Links = append(p.Links, model.Link{Href: src, Text: alt, Section: section, Image: true,
						Decorative: hasAlt && strings.TrimSpace(alt) == ""})
				}
			case atom.Pre:
				lang := ""
				for _, cls := range strings.Fields(attr(n, "class") + " " + codeClass(n)) {
					if l, ok := strings.CutPrefix(cls, "language-"); ok {
						lang = l
						break
					}
					if l, ok := strings.CutPrefix(cls, "lang-"); ok {
						lang = l
						break
					}
				}
				if lang == "" {
					lang = firstNonEmpty(attr(n, "data-lang"), attr(n, "data-language"))
				}
				code := textOf(n)
				chars += utf8.RuneCountInString(code)
				// a <pre> can always declare a language (class or data attribute), like a fenced block
				p.CodeBlocks = append(p.CodeBlocks, model.CodeBlock{Lang: lang, Lines: strings.Count(strings.TrimRight(code, "\n"), "\n") + 1, Content: code, Fenced: true})
				return
			case atom.P:
				if t := strings.Join(strings.Fields(textOf(n)), " "); t != "" {
					p.Paragraphs = append(p.Paragraphs, model.Paragraph{Text: t, Section: section})
				}
			case atom.Ol, atom.Ul:
				items := 0
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.DataAtom == atom.Li {
						items++
					}
				}
				p.Lists = append(p.Lists, model.List{Ordered: n.DataAtom == atom.Ol, Items: items})
			case atom.Table:
				p.Tables++
			case atom.Dt:
				if t := strings.Join(strings.Fields(textOf(n)), " "); t != "" {
					p.DefTerms = append(p.DefTerms, model.Span{Text: t})
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	if p.AnchorsHidden == "" && len(p.Headings) > 1 && headingIDs == 0 {
		// the ids are given in the browser, likely not as GitHub-style slugs
		p.AnchorsHidden = "none of the page's headings has an id in its HTML"
	}
	if mainNode != nil {
		if body := findAtom(doc, atom.Body); body != nil {
			collectNav(body, mainNode, p)
		}
	}
	p.Words = words
	p.Chars = chars
	p.NeedsScript = len(p.CodeBlocks) == 0 && needsScript(doc, mainNode)
	if words <= ShortTextWords {
		p.Text = strings.Join(text, " ")
	}
	p.HTMLTitle = title
	p.Title = h1
	if p.Title == "" {
		p.Title = title
	}
	return p
}

// collectNav records links outside the main content region as navigation links.
func collectNav(n, skip *html.Node, p *model.Page) {
	if n == skip {
		return
	}
	if n.Type == html.ElementNode && n.DataAtom == atom.A {
		if href, ok := attrOK(n, "href"); ok {
			p.Links = append(p.Links, model.Link{Href: strings.TrimSpace(href), Text: strings.Join(strings.Fields(textOf(n)), " "), Nav: true})
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectNav(c, skip, p)
	}
}

func codeClass(pre *html.Node) string {
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.DataAtom == atom.Code {
			return attr(c, "class") + " " + langClass(attr(c, "data-lang")) + " " + langClass(attr(c, "data-language"))
		}
	}
	// the class is sometimes on a wrapping div (highlight-go, language-go)
	if pre.Parent != nil {
		return attr(pre.Parent, "class")
	}
	return ""
}

// langClass turns a bare language name into a class codeClass's caller reads.
func langClass(l string) string {
	if l = strings.TrimSpace(l); l == "" {
		return ""
	}
	return "language-" + l
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}

func attr(n *html.Node, key string) string {
	v, _ := attrOK(n, key)
	return v
}

func attrOK(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func findAttrDesc(n *html.Node, key string) string {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			if v := attr(c, key); v != "" {
				return v
			}
			if v := findAttrDesc(c, key); v != "" {
				return v
			}
		}
	}
	return ""
}

func findAtom(n *html.Node, a atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == a {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := findAtom(c, a); f != nil {
			return f
		}
	}
	return nil
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && (n.DataAtom == atom.Script || n.DataAtom == atom.Style) {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// hashRead and hashGo match a script that reads the URL's #fragment and
// sends the reader to another address.
var (
	hashRead = regexp.MustCompile(`location\.hash`)
	hashGo   = regexp.MustCompile(`location\.(replace|assign)\(|location\.href\s*=[^=]|location\s*=[^=]`)
	hashPair = regexp.MustCompile(`["']#([\w.:-]+)["']\s*:\s*["']([^"']*)["']`)
)

// forwardsAnchors reports whether an inline script sends the reader on
// according to the URL's #fragment: a page whose sections moved elsewhere.
func forwardsAnchors(js string) bool {
	return hashRead.MatchString(js) && hashGo.MatchString(js)
}

// anchorMap reads the old anchors a forwarding script lists ("#old": "new"),
// or nil when it lists none that can be read.
func anchorMap(js string) map[string]string {
	var m map[string]string
	for _, g := range hashPair.FindAllStringSubmatch(js, -1) {
		if m == nil {
			m = map[string]string{}
		}
		m[g[1]] = g[2]
	}
	return m
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}
