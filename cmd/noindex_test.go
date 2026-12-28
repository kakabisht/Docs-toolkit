package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// audit measures the pages readers are sent to: one marked noindex is left
// out of the score, and the notes say so (D23).
func TestAuditLeavesOutNoIndex(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		page := func(head, main string) {
			fmt.Fprintf(w, `<html><head>%s</head><body><main>%s</main></body></html>`, head, main)
		}
		switch r.URL.Path {
		case "/":
			page(`<title>lumen</title>`, `<h1>lumen</h1><p>Read the <a href="/guide">guide</a> or the <a href="/draft">draft</a>.</p>`)
		case "/guide":
			page(`<title>Guide</title>`, `<h1>Guide</h1><p>Send an audio file to lumen.</p>`)
		case "/draft":
			page(`<title>Draft</title><meta name="robots" content="noindex">`, `<h1>Draft</h1><p>Not ready.</p>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	code, out := run(t, "audit", srv.URL+"/", "-f", "json")
	var au struct {
		Pages int      `json:"pages"`
		Notes []string `json:"notes"`
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &au) != nil {
		t.Fatalf("audit: %d %s", code, out)
	}
	if au.Pages != 2 || !strings.Contains(strings.Join(au.Notes, "\n"), "Left out 1 page marked noindex") {
		t.Errorf("audit: %d pages, notes %q", au.Pages, au.Notes)
	}
}
