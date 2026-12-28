package parse

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// loadingText is what a page shows while a script draws it: "Loading…".
var loadingText = regexp.MustCompile(`(?i)^(loading|please wait)( \w+)?\s*(…|\.{1,3})?$`)

// maxShellWords is how many words the body of a page drawn in the browser
// can have outside its header, footer and menus: a cookie notice, a button.
// More than that is text a reader without JavaScript gets.
const maxShellWords = 20

// needsScript reports whether an HTML page has no content until a script
// runs: its content region (main, nil when there is none) is empty or says
// it is loading, no text is elsewhere in the body, as when a site streams
// it, and the page has a script that could draw it.
func needsScript(doc, main *html.Node) bool {
	var script, forwards bool
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Script:
				t := strings.ToLower(strings.TrimSpace(attr(n, "type")))
				if t == "" || t == "module" || strings.Contains(t, "javascript") {
					script = true
				}
			case atom.Meta:
				if strings.EqualFold(attr(n, "http-equiv"), "refresh") {
					forwards = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	body := findAtom(doc, atom.Body)
	if !script || forwards || body == nil {
		return false
	}
	empty := func(root *html.Node) bool {
		words, media := shellContent(root)
		return !media && (len(words) == 0 || loadingText.MatchString(strings.Join(words, " ")))
	}
	if main == nil {
		return empty(body)
	}
	words, media := shellContent(body)
	return empty(main) && !media && len(words) <= maxShellWords
}

// shellContent is the text under root that isn't in a header, footer or
// menu, and whether there is an image, a video or an embedded page.
func shellContent(root *html.Node) (words []string, media bool) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			words = append(words, strings.Fields(n.Data)...)
		}
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Header, atom.Footer, atom.Nav, atom.Aside:
				return
			case atom.Img, atom.Video, atom.Audio, atom.Iframe, atom.Object, atom.Embed:
				media = true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return words, media
}
