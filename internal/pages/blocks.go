// Package pages addresses a Markdown page as a list of blocks, so an agent
// can read a page's outline, quote one block, and propose an edit that is
// refused if the page changed since it was read.
//
// A block is front matter, a heading, a fenced code block, an HTML comment,
// or a run of non-blank lines (a paragraph, list, table or quote). Block ids
// are positions (b1, b2, ...), so each block also carries a hash of its text:
// an edit names both, and a page that changed under the agent is caught by
// the page's revision, a hash of the whole file.
package pages

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Block is one addressable piece of a page.
type Block struct {
	ID    string `json:"id"`              // b1, b2, ... in file order
	Kind  string `json:"kind"`            // frontmatter, heading, code, html, list, table, quote, rule or paragraph
	Level int    `json:"level,omitempty"` // heading level
	Start int    `json:"start"`           // first line, counted from 1
	End   int    `json:"end"`             // last line, inclusive
	Hash  string `json:"hash"`            // 8 hex characters of the SHA-256 of the block's text
	Text  string `json:"-"`

	from, to int // byte offsets in the source: [from, to), to before the last line's line break
}

// Doc is a parsed page.
type Doc struct {
	Rev    string  // 12 hex characters of the SHA-256 of the whole file
	Src    []byte  // the file as read
	CRLF   bool    // the file uses \r\n line breaks
	Blocks []Block // in file order
}

// Rev returns a file's revision: 12 hex characters of its SHA-256.
func Rev(src []byte) string {
	sum := sha256.Sum256(src)
	return hex.EncodeToString(sum[:])[:12]
}

func hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:8]
}

// Block returns the block with id, or nil.
func (d *Doc) Block(id string) *Block {
	for i := range d.Blocks {
		if d.Blocks[i].ID == id {
			return &d.Blocks[i]
		}
	}
	return nil
}

// Summary is the block's first line, shortened for an outline.
func (b *Block) Summary() string {
	line, _, _ := strings.Cut(b.Text, "\n")
	line = strings.Join(strings.Fields(line), " ")
	if utf8.RuneCountInString(line) > 72 {
		r := []rune(line)
		line = string(r[:71]) + "…"
	}
	return line
}

// Label is the block's kind as an outline prints it: heading2, code, list.
func (b *Block) Label() string {
	if b.Kind == "heading" {
		return fmt.Sprintf("heading%d", b.Level)
	}
	return b.Kind
}

// Lines is the block's line range as an outline prints it: L4 or L4-9.
func (b *Block) Lines() string {
	if b.Start == b.End {
		return fmt.Sprintf("L%d", b.Start)
	}
	return fmt.Sprintf("L%d-%d", b.Start, b.End)
}

type line struct {
	from, to int    // byte offsets: [from, to), to before the line break
	text     string // without the line break
}

func splitLines(src []byte) []line {
	var ls []line
	for from := 0; from < len(src); {
		i := strings.IndexByte(string(src[from:]), '\n')
		to, next := len(src), len(src)
		if i >= 0 {
			to, next = from+i, from+i+1
		}
		end := to
		if end > from && src[end-1] == '\r' {
			end--
		}
		ls = append(ls, line{from: from, to: end, text: string(src[from:end])})
		from = next
	}
	return ls
}

var (
	atxRe      = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]|$)`)
	fenceRe    = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
	setextRe   = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	listRe     = regexp.MustCompile(`^\s*(?:[-*+]|\d{1,9}[.)])(?:[ \t]|$)`)
	ruleRe     = regexp.MustCompile(`^ {0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$`)
	htmlOpenRe = regexp.MustCompile(`^\s*<[A-Za-z/!]`)
)

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// interrupts reports whether a line starts a new block even without a blank
// line before it.
func interrupts(s string) bool {
	return atxRe.MatchString(s) || fenceRe.MatchString(s) || strings.HasPrefix(strings.TrimSpace(s), "<!--")
}

func kindOf(first string) string {
	t := strings.TrimSpace(first)
	switch {
	case ruleRe.MatchString(first):
		return "rule"
	case listRe.MatchString(first):
		return "list"
	case strings.HasPrefix(t, "|"):
		return "table"
	case strings.HasPrefix(t, ">"):
		return "quote"
	case htmlOpenRe.MatchString(first):
		return "html"
	}
	return "paragraph"
}

// Parse splits a Markdown page into blocks.
func Parse(src []byte) *Doc {
	d := &Doc{Rev: Rev(src), Src: src, CRLF: strings.Contains(string(src), "\r\n")}
	ls := splitLines(src)
	add := func(kind string, level, a, b int) {
		var parts []string
		for _, l := range ls[a : b+1] {
			parts = append(parts, l.text)
		}
		text := strings.Join(parts, "\n")
		d.Blocks = append(d.Blocks, Block{
			ID: fmt.Sprintf("b%d", len(d.Blocks)+1), Kind: kind, Level: level,
			Start: a + 1, End: b + 1, Hash: hash(text), Text: text,
			from: ls[a].from, to: ls[b].to,
		})
	}
	i := 0
	if len(ls) > 0 && (ls[0].text == "---" || ls[0].text == "+++") {
		for j := 1; j < len(ls); j++ {
			if ls[j].text == ls[0].text {
				add("frontmatter", 0, 0, j)
				i = j + 1
				break
			}
		}
	}
	for i < len(ls) {
		t := ls[i].text
		switch {
		case blank(t):
			i++
		case fenceRe.MatchString(t):
			open := fenceRe.FindStringSubmatch(t)[1]
			j := i + 1
			for ; j < len(ls); j++ {
				if m := fenceRe.FindStringSubmatch(ls[j].text); m != nil && m[1][0] == open[0] && len(m[1]) >= len(open) && strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(ls[j].text), m[1][:1])) == "" {
					break
				}
			}
			j = min(j, len(ls)-1) // an unclosed fence runs to the end of the file
			add("code", 0, i, j)
			i = j + 1
		case atxRe.MatchString(t):
			add("heading", len(atxRe.FindStringSubmatch(t)[1]), i, i)
			i++
		case strings.HasPrefix(strings.TrimSpace(t), "<!--"):
			j := i
			for j < len(ls)-1 && !strings.Contains(ls[j].text, "-->") {
				j++
			}
			add("html", 0, i, j)
			i = j + 1
		default:
			kind := kindOf(t)
			j := i
			for j+1 < len(ls) && !blank(ls[j+1].text) && !interrupts(ls[j+1].text) {
				if kind == "paragraph" && setextRe.MatchString(ls[j+1].text) {
					level := 2
					if strings.TrimSpace(ls[j+1].text)[0] == '=' {
						level = 1
					}
					j++
					kind = "heading"
					add(kind, level, i, j)
					break
				}
				j++
			}
			if kind != "heading" {
				add(kind, 0, i, j)
			}
			i = j + 1
		}
	}
	return d
}
