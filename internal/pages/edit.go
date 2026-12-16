package pages

import (
	"fmt"
	"sort"
	"strings"
)

// Op is one edit to a page. Every op is judged against the page as it was
// read (the revision the edit names), not against the result of earlier ops,
// so block ids and hashes from one outline stay valid for the whole edit.
type Op struct {
	Op     string `json:"op" jsonschema:"replace, insert or delete"`
	Block  string `json:"block,omitempty" jsonschema:"block id from outline, such as b4"`
	IfHash string `json:"if_hash,omitempty" jsonschema:"the block's hash from outline; required to replace or delete a block"`
	Find   string `json:"find,omitempty" jsonschema:"exact text to replace or delete, instead of a block; it must occur once on the page unless nth is given"`
	Nth    int    `json:"nth,omitempty" jsonschema:"which occurrence of find, counted from 1"`
	Side   string `json:"side,omitempty" jsonschema:"insert only: before or after the block (default after), or start or end of the page with no block"`
	Text   string `json:"text,omitempty" jsonschema:"the new Markdown; for a block, one or more whole blocks"`
}

// Refusal is an edit that was not made. Code is stable for clients; Fix says
// what to do instead.
type Refusal struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

func (r *Refusal) Error() string { return r.Code + ": " + r.Message }

func refuse(code, fix, format string, a ...any) *Refusal {
	return &Refusal{Code: code, Message: fmt.Sprintf(format, a...), Fix: fix}
}

// Refusal codes.
const (
	CodeMissingRev    = "missing_rev"
	CodeStaleRev      = "stale_rev"
	CodeBadOp         = "bad_op"
	CodeBlockNone     = "block_none"
	CodeMissingGuard  = "missing_guard"
	CodeGuardMismatch = "guard_mismatch"
	CodeFindNone      = "find_none"
	CodeFindAmbiguous = "find_ambiguous"
	CodeEmptyText     = "empty_text"
	CodeOverlap       = "overlap"
	CodeNoChange      = "no_change"
)

type edit struct {
	from, to int // byte range in the source to replace; from == to inserts
	text     string
	order    int
}

// Apply makes ops on the page read as d and returns the new content. rev
// must be the page's current revision. Nothing is written.
func Apply(d *Doc, rev string, ops []Op) ([]byte, error) {
	if rev == "" {
		return nil, refuse(CodeMissingRev, "Call outline and pass its rev.", "rev is required")
	}
	if rev != d.Rev {
		return nil, refuse(CodeStaleRev, "Call outline again and make the edit on what the page says now.", "the page changed: it is at rev %s, not %s", d.Rev, rev)
	}
	if len(ops) == 0 {
		return nil, refuse(CodeBadOp, "Send at least one op.", "no ops")
	}
	nl := "\n"
	if d.CRLF {
		nl = "\r\n"
	}
	var edits []edit
	for k, op := range ops {
		e, err := d.resolve(op, nl)
		if err != nil {
			if r, ok := err.(*Refusal); ok {
				r.Message = fmt.Sprintf("op %d: %s", k+1, r.Message)
			}
			return nil, err
		}
		e.order = k
		edits = append(edits, e)
	}
	// inserts at a position come before a replaced range starting there
	sort.SliceStable(edits, func(i, j int) bool {
		a, b := edits[i], edits[j]
		if a.from != b.from {
			return a.from < b.from
		}
		if (a.from == a.to) != (b.from == b.to) {
			return a.from == a.to
		}
		return a.order < b.order
	})
	for i := 1; i < len(edits); i++ {
		if edits[i-1].to > edits[i].from {
			return nil, refuse(CodeOverlap, "Combine them into one op, or send them in separate proposals.", "ops %d and %d change the same text", edits[i-1].order+1, edits[i].order+1)
		}
	}
	out := string(d.Src)
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		out = out[:e.from] + e.text + out[e.to:]
	}
	if out == string(d.Src) {
		return nil, refuse(CodeNoChange, "", "the ops leave the page as it is")
	}
	return []byte(out), nil
}

func (d *Doc) resolve(op Op, nl string) (edit, error) {
	kind := strings.ToLower(strings.TrimSpace(op.Op))
	text := strings.ReplaceAll(op.Text, "\r\n", "\n")
	if nl != "\n" {
		text = strings.ReplaceAll(text, "\n", nl)
	}
	switch kind {
	case "replace", "delete", "insert":
	default:
		return edit{}, refuse(CodeBadOp, "Use replace, insert or delete.", "unknown op %q", op.Op)
	}
	if op.Block != "" && op.Find != "" {
		return edit{}, refuse(CodeBadOp, "Give block or find, not both.", "both block and find are set")
	}
	if op.Find != "" {
		if kind == "insert" {
			return edit{}, refuse(CodeBadOp, "Insert before or after a block, or replace the quoted words with themselves plus the new text.", "insert takes a block, not find")
		}
		if kind == "replace" && op.Text == "" {
			return edit{}, refuse(CodeEmptyText, "Use delete to remove text.", "replace needs text")
		}
		from, err := d.find(op.Find, op.Nth)
		if err != nil {
			return edit{}, err
		}
		if kind == "delete" {
			text = ""
		}
		return edit{from: from, to: from + len(op.Find), text: text}, nil
	}
	body := strings.Trim(text, "\r\n")
	if kind != "delete" && strings.TrimSpace(body) == "" {
		return edit{}, refuse(CodeEmptyText, "Use delete to remove a block.", "%s needs text", kind)
	}
	if op.Block == "" {
		if kind != "insert" {
			return edit{}, refuse(CodeBadOp, "Name a block from outline, or quote the words with find.", "%s needs block or find", kind)
		}
		return d.insertAtEdge(op.Side, body, nl)
	}
	i := d.index(op.Block)
	if i < 0 {
		return edit{}, refuse(CodeBlockNone, "Call outline: it lists every block id.", "no block %q (the page has b1 to b%d)", op.Block, len(d.Blocks))
	}
	b := d.Blocks[i]
	if kind == "insert" {
		switch strings.ToLower(op.Side) {
		case "", "after":
			pre := nl + nl
			post := ""
			if i+1 < len(d.Blocks) && d.Blocks[i+1].Start == b.End+1 {
				post = nl // the next block follows on the next line: keep the new text apart from it
			}
			return edit{from: b.to, to: b.to, text: pre + body + post}, nil
		case "before":
			pre := ""
			if i > 0 && d.Blocks[i-1].End == b.Start-1 {
				pre = nl
			}
			return edit{from: b.from, to: b.from, text: pre + body + nl + nl}, nil
		default:
			return edit{}, refuse(CodeBadOp, "Use before or after with a block.", "unknown side %q", op.Side)
		}
	}
	if op.IfHash == "" {
		return edit{}, refuse(CodeMissingGuard, "Pass the block's hash from outline as if_hash.", "%s of %s needs if_hash", kind, b.ID)
	}
	if op.IfHash != b.Hash {
		return edit{}, refuse(CodeGuardMismatch, "Call outline again: block ids are positions, so the id may now name another block.", "%s has hash %s, not %s; it reads: %s", b.ID, b.Hash, op.IfHash, b.Summary())
	}
	if kind == "replace" {
		return edit{from: b.from, to: b.to, text: body}, nil
	}
	// delete the block and the blank lines that set it apart
	switch {
	case i+1 < len(d.Blocks):
		return edit{from: b.from, to: d.Blocks[i+1].from}, nil
	case i > 0:
		return edit{from: d.Blocks[i-1].to, to: b.to}, nil
	}
	return edit{from: b.from, to: b.to}, nil
}

func (d *Doc) insertAtEdge(side, body, nl string) (edit, error) {
	switch strings.ToLower(side) {
	case "end":
		if len(d.Blocks) == 0 {
			return edit{from: 0, to: len(d.Src), text: body + nl}, nil
		}
		last := d.Blocks[len(d.Blocks)-1]
		return edit{from: last.to, to: last.to, text: nl + nl + body}, nil
	case "start":
		if len(d.Blocks) > 0 && d.Blocks[0].Kind == "frontmatter" {
			fm := d.Blocks[0]
			post := ""
			if len(d.Blocks) > 1 && d.Blocks[1].Start == fm.End+1 {
				post = nl
			}
			return edit{from: fm.to, to: fm.to, text: nl + nl + body + post}, nil
		}
		if len(d.Blocks) == 0 {
			return edit{from: 0, to: len(d.Src), text: body + nl}, nil
		}
		return edit{from: 0, to: 0, text: body + nl + nl}, nil
	}
	return edit{}, refuse(CodeBadOp, "Give a block, or side start or end.", "insert needs a block, or side start or end")
}

func (d *Doc) index(id string) int {
	for i := range d.Blocks {
		if d.Blocks[i].ID == id {
			return i
		}
	}
	return -1
}

// find returns the byte offset of the nth (from 1) occurrence of s, or of its
// only occurrence when nth is 0.
func (d *Doc) find(s string, nth int) (int, error) {
	src := string(d.Src)
	var at []int
	for from := 0; ; {
		i := strings.Index(src[from:], s)
		if i < 0 {
			break
		}
		at = append(at, from+i)
		from += i + len(s)
	}
	switch {
	case len(at) == 0:
		return 0, refuse(CodeFindNone, "Quote the words exactly as read_block shows them.", "%q is not on the page", short(s))
	case nth > 0 && nth > len(at):
		return 0, refuse(CodeFindNone, "Use an nth up to the number of occurrences.", "%q occurs %d times, not %d", short(s), len(at), nth)
	case nth > 0:
		return at[nth-1], nil
	case len(at) > 1:
		return 0, refuse(CodeFindAmbiguous, "Quote more of the surrounding words, or give nth.", "%q occurs %d times", short(s), len(at))
	}
	return at[0], nil
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return s
}
