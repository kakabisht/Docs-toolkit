package check

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

const maxExcerpt = 200 // runes

// excerpts sets each finding's Excerpt to the source line it is on (local
// mode), so a reader sees what it is about without opening the file.
func excerpts(fs []finding.Finding, s *crawl.Site) {
	if s.Mode != crawl.Local || s.Root == "" {
		return
	}
	files := map[string][]string{}
	for i := range fs {
		f := &fs[i]
		if f.Line <= 0 || f.File == "" || strings.Contains(f.File, "://") {
			continue
		}
		lines, ok := files[f.File]
		if !ok {
			if b, err := os.ReadFile(filepath.Join(s.Root, filepath.FromSlash(f.File))); err == nil {
				lines = strings.Split(string(b), "\n")
			}
			files[f.File] = lines
		}
		if f.Line > len(lines) {
			continue
		}
		l := strings.TrimSpace(strings.TrimSuffix(lines[f.Line-1], "\r"))
		if r := []rune(l); len(r) > maxExcerpt {
			l = string(r[:maxExcerpt]) + "…"
		}
		f.Excerpt = l
	}
}
