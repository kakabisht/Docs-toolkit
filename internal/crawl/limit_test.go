package crawl

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
)

// A crawl that stops at the page limit reads the same pages every time,
// whichever responses come back first: level by level, in link order.
func TestLimitedCrawlIsRepeatable(t *testing.T) {
	run := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		var links strings.Builder
		switch p := strings.Trim(r.URL.Path, "/"); {
		case p == "":
			for i := range 10 {
				fmt.Fprintf(&links, `<a href="/p%d">page</a> `, i)
			}
		case !strings.HasPrefix(p, "p"):
			http.NotFound(w, r)
			return
		case len(p) == 2:
			// a different page answers first in each run
			n, _ := strconv.Atoi(p[1:])
			time.Sleep(time.Duration((n*7+run*3)%10) * 3 * time.Millisecond)
			for i := range 5 {
				fmt.Fprintf(&links, `<a href="/%s/%d">page</a> `, p, i)
			}
		}
		fmt.Fprintf(w, `<html><body><main><h1>lumen %s</h1><p>%s</p></main></body></html>`, r.URL.Path, links.String())
	}))
	defer srv.Close()

	want := "/ "
	for i := range 10 {
		want += fmt.Sprintf("/p%d ", i)
		if i < 4 { // the limit leaves room for 19 pages of the third level
			for j := range 5 {
				if i*5+j < 19 {
					want += fmt.Sprintf("/p%d/%d ", i, j)
				}
			}
		}
	}
	for run = range 4 {
		s, err := LoadLive(context.Background(), fetch.New(fetch.Options{PerHost: 8}), srv.URL+"/", LiveOptions{Follow: true, MaxPages: 30})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, p := range s.Pages {
			got += strings.TrimPrefix(p.URL, srv.URL) + " "
		}
		if got != want {
			t.Errorf("run %d read\n%s\nwant\n%s", run, got, want)
		}
		if s.Truncated != 30 {
			t.Errorf("run %d: truncated at %d, want 30", run, s.Truncated)
		}
	}
	s, err := LoadLive(context.Background(), fetch.New(fetch.Options{PerHost: 8}), srv.URL+"/", LiveOptions{Follow: true, MaxPages: 61})
	if err != nil || len(s.Pages) != 61 || s.Truncated != 0 {
		t.Errorf("a site of exactly the limit: %v, %d pages, truncated at %d", err, len(s.Pages), s.Truncated)
	}
}

func TestLocalLimit(t *testing.T) {
	root := t.TempDir()
	for i := range 3 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("p%d.md", i)), []byte("# Page\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for limit, want := range map[int]int{2: 2, 3: 0, 0: 0} {
		s, err := LoadLocal(root, LocalOptions{NoGit: true, MaxPages: limit})
		if err != nil {
			t.Fatal(err)
		}
		if s.Truncated != want {
			t.Errorf("limit %d: truncated at %d, want %d", limit, s.Truncated, want)
		}
	}
}
