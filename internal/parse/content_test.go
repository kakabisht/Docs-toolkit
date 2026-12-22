package parse

import "testing"

// The content of a page is its data-pagefind-body region when it has one,
// else <main> or <article>; a <nav> or <aside> inside it is still menus.
func TestContentRegion(t *testing.T) {
	src := `<html><body><header><a href="/">Home</a></header>
<main>
  <nav><a href="#required-for-focus">Menu</a><a href="/docs/a/">A</a></nav>
  <div data-pagefind-body="true">
    <h1>Basics</h1>
    <p>See <a href="/docs/b/">B</a>.</p>
    <aside><a href="/docs/related/">Related</a></aside>
  </div>
  <div class="pager"><a href="/docs/next/">Next</a></div>
</main></body></html>`
	p := HTML([]byte(src))
	content := map[string]bool{}
	nav := map[string]bool{}
	for _, l := range p.Links {
		if l.Nav {
			nav[l.Href] = true
		} else {
			content[l.Href] = true
		}
	}
	if len(content) != 1 || !content["/docs/b/"] {
		t.Errorf("content links: %v", content)
	}
	for _, h := range []string{"/", "#required-for-focus", "/docs/a/", "/docs/related/", "/docs/next/"} {
		if !nav[h] {
			t.Errorf("%s is not a navigation link; nav: %v", h, nav)
		}
	}
	if p.Title != "Basics" || len(p.Headings) != 1 {
		t.Errorf("title %q, headings %v", p.Title, p.Headings)
	}
}
