package crawl

import (
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
)

func TestSoftNotFound(t *testing.T) {
	const (
		noindex = `<meta name="robots" content="noindex">`
		digest  = `<script>self.__next_f.push([1,"9:E{\"digest\":\"NEXT_HTTP_ERROR_FALLBACK;404\"}\n"])</script>`
	)
	page := func(head, main string) string {
		return `<!doctype html><html><head>` + head + `</head><body><main>` + main + `</main></body></html>`
	}
	for name, c := range map[string]struct {
		status int
		body   string
		want   bool
	}{
		"Next.js not found":         {200, page(noindex+digest, ""), true},
		"with a message":            {200, page(noindex+digest, "<h1>404</h1><p>This page could not be found.</p>"), true},
		"before Next.js 15":         {200, page(noindex+`<script>self.__next_f.push([1,"9:E{\"digest\":\"NEXT_NOT_FOUND\"}\n"])</script>`, ""), true},
		"a real 404":                {404, page(noindex+digest, ""), false},
		"403 fallback":              {200, page(noindex+strings.Replace(digest, "404", "403", 1), ""), false},
		"quotes the digest":         {200, page(digest, "<h1>Errors</h1>"), false},
		"empty app shell":           {200, page("", ""), false},
		"noindex page":              {200, page(noindex, "<h1>Draft</h1>"), false},
		"content with a lost panel": {200, page(noindex+digest, strings.Repeat("Send an audio file to lumen. ", 60)), false},
	} {
		r := &fetch.Response{Status: c.status, ContentType: "text/html", Body: []byte(c.body)}
		if got := softNotFound(r) != nil; got != c.want {
			t.Errorf("%s: soft 404 %v, want %v", name, got, c.want)
		}
	}
}
