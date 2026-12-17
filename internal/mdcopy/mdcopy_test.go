package mdcopy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
)

func TestCheck(t *testing.T) {
	files := map[string]string{
		"/llms.txt": "# Lumen\n\n- [A](/docs/a/index.md)\n- [B](/docs/b/index.md)\n- [Gone](/docs/missing.md)\n- [Elsewhere](https://other.example/x.md)\n- [Page](/docs/a/)\n",
		"/docs/a/index.md": "# A\n\n" +
			"- [B](../b/index.md)\n" + // 3: a published copy
			"- [Overview](overview.md)\n" + // 4: a source file link: 404
			"- [Page](/docs/b/)\n" + // 5: a published page
			"- [Extra](/docs/extra/)\n" + // 6: not listed, but it loads
			"- [Elsewhere](https://other.example/y) [top](#top) ![logo](logo.png)\n" + // not counted
			"- Read [the B source][src].\n\n" + // 8: reference-style
			"[src]: ../b.md\n", // 10: 404
		"/docs/b/index.md": "# B\n",
		"/docs/a/":         "<html><h1>A</h1></html>",
		"/docs/b/":         "<html><h1>B</h1></html>",
		"/docs/extra/":     "<html><h1>Extra</h1></html>",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".md") || strings.HasSuffix(r.URL.Path, ".txt") {
			w.Header().Set("Content-Type", "text/markdown")
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()

	llms := []string{"/docs/a/index.md", "/docs/b/index.md", "/docs/missing.md", "https://other.example/x.md", "/docs/a/"}
	copies := Copies(srv.URL+"/llms.txt", llms)
	if len(copies) != 3 {
		t.Fatalf("copies: %v", copies)
	}
	routes := Routes{}
	routes.Add(srv.URL+"/docs/a/", srv.URL+"/docs/b/")
	routes.Add(copies...)
	client := fetch.New(fetch.Options{Timeout: time.Second, Retries: 1, Backoff: 10 * time.Millisecond})
	res := Check(context.Background(), client, copies, routes)

	got := fmt.Sprintf("copies %d failed %d inline %d reference %d md %d+%d fetched %d", res.Copies, len(res.Failed), res.Inline, res.Reference, res.MDInline, res.MDReference, res.Fetched)
	if want := "copies 2 failed 1 inline 4 reference 1 md 2+1 fetched 3"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	var broken []string
	for _, l := range res.Broken {
		broken = append(broken, fmt.Sprintf("%d %s %d %v", l.Line, l.Href, l.Status, l.Reference))
	}
	if want := "4 overview.md 404 false|10 ../b.md 404 true"; strings.Join(broken, "|") != want {
		t.Errorf("broken: got %q, want %q", strings.Join(broken, "|"), want)
	}
	if i, r := res.BrokenBy(); i != 1 || r != 1 {
		t.Errorf("BrokenBy: %d, %d", i, r)
	}
}
