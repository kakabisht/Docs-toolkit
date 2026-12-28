package parse

import (
	"strings"
	"testing"
)

func TestNeedsScript(t *testing.T) {
	const js = `<script src="/app.js"></script>`
	text := strings.Repeat("Send an audio file to lumen. ", 10)
	for name, c := range map[string]struct {
		body string
		want bool
	}{
		"empty main":                {`<header><a href="/">lumen</a></header><main></main>` + js, true},
		"empty root, no main":       {`<div id="root"></div>` + js, true},
		"header, no main":           {`<header>lumen docs</header><div id="app"></div><footer>Terms</footer>` + js, true},
		"loading message":           {`<main><p>Loading page…</p></main>` + js, true},
		"noscript message":          {`<noscript>Turn on JavaScript.</noscript><div id="root"></div>` + js, true},
		"text":                      {`<main><p>Install lumen.</p></main>` + js, false},
		"text about loading":        {`<main><p>Loading a model takes a minute the first time.</p></main>` + js, false},
		"empty, but no script":      {`<main></main>`, false},
		"only data in a script tag": {`<main></main><script type="application/ld+json">{}</script>`, false},
		"image":                     {`<main><img src="/map.png" alt="Map"></main>` + js, false},
		"video":                     {`<main><video src="/a.mp4"></video></main>` + js, false},
		"embedded page":             {`<main><iframe src="/api.html"></iframe></main>` + js, false},
		"code only":                 {`<main><pre>lumen --help</pre></main>` + js, false},
		"text streamed after main":  {`<main></main><div hidden id="S:0"><p>` + text + `</p></div>` + js, false},
		"long menu beside main":     {`<nav>` + text + `</nav><main></main>` + js, true},
	} {
		if got := HTML([]byte(`<!doctype html><html><head><title>lumen</title></head><body>` + c.body + `</body></html>`)).NeedsScript; got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if HTML([]byte(`<html><head><meta http-equiv="refresh" content="0; url=/guide"></head><body>` + js + `</body></html>`)).NeedsScript {
		t.Error("a page that only forwards readers needs no JavaScript")
	}
}
