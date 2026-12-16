package parse

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// blankComments replaces what Hugo's comment shortcode wraps with spaces,
// keeping line breaks so line numbers stay right. The text is never
// rendered, so its markers, links and includes are not the page's.
func blankComments(body []byte) []byte {
	locs := commentShort.FindAllIndex(body, -1)
	if len(locs) == 0 {
		return body
	}
	out := append([]byte(nil), body...)
	for _, l := range locs {
		for i := l[0]; i < l[1]; i++ {
			if out[i] != '\n' && out[i] != '\r' {
				out[i] = ' '
			}
		}
	}
	return out
}

// lintRules maps markdownlint rule names and aliases to the docsbot rules
// that check the same thing, so a comment that turns one off turns off both.
var lintRules = map[string][]string{
	"md001": {"heading-skipped-level"}, "heading-increment": {"heading-skipped-level"}, "header-increment": {"heading-skipped-level"},
	"md025": {"heading-multiple-h1"}, "single-title": {"heading-multiple-h1"}, "single-h1": {"heading-multiple-h1"},
	"md040": {"code-missing-language"}, "fenced-code-language": {"code-missing-language"},
	"md042": {"link-empty"}, "no-empty-links": {"link-empty"},
	"md045": {"image-missing-alt"}, "no-alt-text": {"image-missing-alt"},
	"md051": {"link-missing-anchor"}, "link-fragments": {"link-missing-anchor"},
}

// allLintRules is every docsbot rule a markdownlint comment can turn off.
var allLintRules = []string{"code-missing-language", "heading-multiple-h1", "heading-skipped-level", "image-missing-alt", "link-empty", "link-missing-anchor"}

var lintComment = regexp.MustCompile(`<!--\s*markdownlint-(disable-next-line|disable-line|disable-file|enable-file|disable|enable|capture|restore|configure-file)\b(.*?)-->`)

func lintTargets(args string) []string {
	names := strings.Fields(args)
	if len(names) == 0 {
		return allLintRules
	}
	var out []string
	for _, n := range names {
		out = append(out, lintRules[strings.ToLower(n)]...)
	}
	return out
}

// lintSuppressions reads markdownlint's inline configuration comments and
// returns the line ranges where the matching docsbot rules are off. offset is
// the number of lines before body (front matter).
func lintSuppressions(body []byte, offset int) []model.Suppression {
	if !bytes.Contains(body, []byte("markdownlint-")) {
		return nil
	}
	var out []model.Suppression
	open := map[string]int{} // rule -> first line of the range it is off in
	var saved map[string]bool
	for i, ln := range bytes.Split(body, []byte("\n")) {
		line := offset + i + 1
		for _, m := range lintComment.FindAllSubmatch(ln, -1) {
			args := string(m[2])
			switch string(m[1]) {
			case "disable":
				for _, r := range lintTargets(args) {
					if _, ok := open[r]; !ok {
						open[r] = line
					}
				}
			case "enable":
				for _, r := range lintTargets(args) {
					if from, ok := open[r]; ok {
						out = append(out, model.Suppression{Rule: r, From: from, To: line})
						delete(open, r)
					}
				}
			case "disable-line":
				for _, r := range lintTargets(args) {
					out = append(out, model.Suppression{Rule: r, From: line, To: line})
				}
			case "disable-next-line":
				for _, r := range lintTargets(args) {
					out = append(out, model.Suppression{Rule: r, From: line + 1, To: line + 1})
				}
			case "disable-file":
				for _, r := range lintTargets(args) {
					out = append(out, model.Suppression{Rule: r, From: 1})
				}
			case "configure-file":
				// {"MD001": false, "no-alt-text": false}: rules set to false are off for the file
				var conf map[string]any
				if json.Unmarshal(bytes.TrimSpace(m[2]), &conf) == nil {
					for name, v := range conf {
						if b, ok := v.(bool); ok && !b {
							for _, r := range lintRules[strings.ToLower(name)] {
								out = append(out, model.Suppression{Rule: r, From: 1})
							}
						}
					}
				}
			case "capture":
				saved = map[string]bool{}
				for r := range open {
					saved[r] = true
				}
			case "restore":
				if saved == nil {
					continue
				}
				for r, from := range open {
					if !saved[r] {
						out = append(out, model.Suppression{Rule: r, From: from, To: line})
						delete(open, r)
					}
				}
				for r := range saved {
					if _, ok := open[r]; !ok {
						open[r] = line
					}
				}
			}
		}
	}
	for r, from := range open {
		out = append(out, model.Suppression{Rule: r, From: from})
	}
	return out
}
