package crawl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLycheeCache(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".lycheecache"), []byte("https://lumen.example/docs,200,1765604525\n\"https://lumen.example/a,b\",404,1765604525\nhttps://lumen.example/x,Excluded,1765604525\n"), 0o644)
	lc, err := loadLinkCache(dir, "")
	if err != nil || lc == nil {
		t.Fatal(lc, err)
	}
	if lc.Len() != 2 || lc.File != ".lycheecache" {
		t.Fatalf("got %d entries from %s", lc.Len(), lc.File)
	}
	e, ok := lc.Lookup("https://lumen.example/docs/")
	if !ok || !e.Passed() || e.When.Format("2006-01-02") != "2025-12-13" {
		t.Errorf("docs/: %+v %v", e, ok)
	}
	if e, ok := lc.Lookup("https://lumen.example/a,b"); !ok || e.Passed() {
		t.Errorf("a,b: %+v %v", e, ok)
	}
}

func TestStripJSONC(t *testing.T) {
	in := `{
  // a comment with "quotes", and a comma,
  "a": "// not a comment", /* block */
  "b": [1, 2,],
}`
	got := string(StripJSONC([]byte(in)))
	var v map[string]any
	if err := json.Unmarshal([]byte(got), &v); err != nil || v["a"] != "// not a comment" {
		t.Errorf("got %q: %v %v", got, v, err)
	}
}
