package finding

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Report is what a reporter prints: the findings, and how the run that found
// them was made.
type Report struct {
	Findings []Finding
	Known    []Finding  // findings in the baseline: only JSON lists them
	Run      *Run       // nil: no run summary
	Issue    *IssueForm // the repository's issue form, for -f issue
}

// Run says what a run checked and how, so a reader can reproduce any number
// in a report and tell why a URL was or wasn't checked.
type Run struct {
	Tool    string `json:"tool"`
	Version string `json:"version"`
	Command string `json:"command"`          // as run
	Source  string `json:"source"`           // directory or URL checked
	Commit  string `json:"commit,omitempty"` // the repository's HEAD (local)
	Dirty   bool   `json:"dirty,omitempty"`  // the working tree has changes the commit doesn't
	Pages   int    `json:"pages"`
	// PolicyPages are pages whose link findings are info by the project's
	// link-check policy, read from Policy.
	PolicyPages int      `json:"pages_info_by_policy,omitempty"`
	Policy      []string `json:"policy,omitempty"`
	// External URLs the pages link to: how many were fetched live, how many
	// came from docsbot's cache, and why the rest were not fetched.
	External   int            `json:"external_urls"`
	Live       int            `json:"fetched_live"`
	Cached     int            `json:"from_cache"`
	NotFetched map[string]int `json:"not_fetched,omitempty"`
	// LinkCache is the project's link checker cache the live results were
	// compared with (link-cache-stale).
	LinkCache      string         `json:"link_cache,omitempty"`
	Examples       *ExampleCounts `json:"examples,omitempty"`
	MarkdownCopies *CopyCounts    `json:"markdown_copies,omitempty"`
	URLs           []URLCheck     `json:"urls,omitempty"` // every external URL (JSON only)
	// Fetched is what the run read from elsewhere because the configuration
	// asks for it: a mount's folder of another repository at a commit, or
	// the versions a sitemap lists.
	Fetched []Fetched `json:"fetched,omitempty"`
	// Baseline says how many findings are in the baseline, when there is one.
	Baseline *BaselineCounts `json:"baseline,omitempty"`
	// Truncated is the page limit (max_pages), when the run stopped at it
	// with pages left to read.
	Truncated int `json:"truncated_at,omitempty"`
	// Gated are the pages that need sign-in: the site served a sign-in page
	// in their place, so they weren't checked (live sites).
	Gated []Gated `json:"need_sign_in,omitempty"`
	// SoftNotFound are the URLs that answered 200 with a not-found page, so
	// they weren't checked as pages (live sites).
	SoftNotFound []string `json:"soft_not_found,omitempty"`
	// Scripted are the pages that have no content without JavaScript, so
	// they weren't checked (live sites).
	Scripted []string `json:"needs_javascript,omitempty"`
}

// BaselineCounts compare a run with its baseline.
type BaselineCounts struct {
	File    string `json:"file"`
	Known   int    `json:"known"`             // findings that are in it
	Missing int    `json:"missing,omitempty"` // entries that match no finding (full runs only)
}

// Lines are the comparison in a sentence or two.
func (b *BaselineCounts) Lines() []string {
	are := "findings are"
	if b.Known == 1 {
		are = "finding is"
	}
	out := []string{fmt.Sprintf("%d %s in the baseline (%s) and not listed; -f json lists them", b.Known, are, b.File)}
	if b.Missing > 0 {
		were, they := "entries weren't", "they are fixed, write the baseline again to drop them"
		if b.Missing == 1 {
			were, they = "entry wasn't", "it is fixed, write the baseline again to drop it"
		}
		out = append(out, fmt.Sprintf("%d baseline %s found in this run: if %s", b.Missing, were, they))
	}
	return out
}

// Gated is a page behind a sign-in wall, and what shows it is one.
type Gated struct {
	URL string `json:"url"`
	Why string `json:"why"`
}

// LimitNote is the line that says a run stopped at the page limit, or "".
func LimitNote(limit int) string {
	if limit == 0 {
		return ""
	}
	return fmt.Sprintf("Stopped at the page limit (%d): there are more pages, so these results cover part of the docs. Raise --max-pages to read more.", limit)
}

// GatedNote is the line that says how many pages need sign-in, with the
// first few.
func GatedNote(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	return fmt.Sprintf("%s need sign-in; not scored: %s", count(len(urls), "page"), firstFew(urls))
}

// SoftNotFoundNote is the line that says how many URLs answered 200 with a
// not-found page, with the first few.
func SoftNotFoundNote(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	return fmt.Sprintf("%s answered 200 with a not-found page; not scored: %s", count(len(urls), "URL"), firstFew(urls))
}

// ScriptedNote is the line that says how many pages have no content without
// JavaScript, with the first few.
func ScriptedNote(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	have := "have"
	if len(urls) == 1 {
		have = "has"
	}
	return fmt.Sprintf("%s %s no content without JavaScript; not scored: %s", count(len(urls), "page"), have, firstFew(urls))
}

func firstFew(urls []string) string {
	more := ""
	if len(urls) > 3 {
		more = fmt.Sprintf(" and %d more", len(urls)-3)
	}
	return strings.Join(urls[:min(len(urls), 3)], ", ") + more
}

// Fetched is one thing a run read from elsewhere.
type Fetched struct {
	For    string    `json:"for"`
	Source string    `json:"source"`
	Commit string    `json:"commit,omitempty"`
	Cached bool      `json:"cached"`
	At     time.Time `json:"at"`
}

// ExampleCounts counts the code examples validators ran on.
type ExampleCounts struct {
	Validated   int `json:"validated"`
	Unvalidated int `json:"not_validated"` // fragments a validator could not take
}

// CopyCounts counts the links checked in Markdown copies.
type CopyCounts struct {
	Copies          int `json:"copies"`
	Failed          int `json:"failed,omitempty"`
	Inline          int `json:"inline"`
	Reference       int `json:"reference"`
	MDInline        int `json:"md_inline"`
	MDReference     int `json:"md_reference"`
	BrokenInline    int `json:"broken_inline"`
	BrokenReference int `json:"broken_reference"`
}

// URLCheck is how one external URL was checked.
type URLCheck struct {
	URL       string     `json:"url"`
	How       string     `json:"how"`              // live, cache or not fetched
	Reason    string     `json:"reason,omitempty"` // why it was not fetched
	Status    int        `json:"status,omitempty"`
	FetchedAt *time.Time `json:"fetched_at,omitempty"`
}

// Lines are the run summary in a few sentences, for text reports.
func (r *Run) Lines() []string {
	if r == nil {
		return nil
	}
	head := r.Tool + " " + r.Version
	if r.Commit != "" {
		head += " at " + shortSHA(r.Commit)
		if r.Dirty {
			head += " (with uncommitted changes)"
		}
	}
	if r.Command != "" {
		head += ": " + r.Command
	}
	out := []string{head}
	pages := fmt.Sprintf("%s read", count(r.Pages, "page"))
	if r.PolicyPages > 0 {
		pages += fmt.Sprintf("; link findings on %d are info by the project's policy (%s)", r.PolicyPages, strings.Join(r.Policy, ", "))
	}
	out = append(out, pages)
	if r.Baseline != nil {
		out = append(out, r.Baseline.Lines()...)
	}
	if n := LimitNote(r.Truncated); n != "" {
		out = append(out, n)
	}
	if len(r.Gated) > 0 {
		var urls []string
		for _, g := range r.Gated {
			urls = append(urls, g.URL)
		}
		out = append(out, GatedNote(urls))
	}
	for _, n := range []string{SoftNotFoundNote(r.SoftNotFound), ScriptedNote(r.Scripted)} {
		if n != "" {
			out = append(out, n)
		}
	}
	if r.External > 0 {
		var parts []string
		if r.Live > 0 {
			parts = append(parts, fmt.Sprintf("%d fetched live", r.Live))
		}
		if r.Cached > 0 {
			parts = append(parts, fmt.Sprintf("%d from docsbot's cache (--no-cache fetches them again)", r.Cached))
		}
		if n := sum(r.NotFetched); n > 0 {
			var why []string
			for _, k := range sortedKeys(r.NotFetched) {
				why = append(why, fmt.Sprintf("%d %s", r.NotFetched[k], k))
			}
			parts = append(parts, fmt.Sprintf("%d not fetched (%s)", n, strings.Join(why, ", ")))
		}
		line := fmt.Sprintf("%s: %s", count(r.External, "external URL"), strings.Join(parts, ", "))
		if r.LinkCache != "" {
			line += "; live results compared with " + r.LinkCache
		}
		out = append(out, line)
	}
	if e := r.Examples; e != nil {
		out = append(out, fmt.Sprintf("%s validated, %d left out as fragments", count(e.Validated, "code example"), e.Unvalidated))
	}
	for _, f := range r.Fetched {
		how := "fetched now"
		if f.Cached {
			how = "from docsbot's cache, fetched " + f.At.Format("2006-01-02 15:04") + " (--no-cache fetches it again)"
		}
		line := f.For + ": " + f.Source
		if f.Commit != "" {
			line += " at " + shortSHA(f.Commit)
		}
		out = append(out, line+", "+how)
	}
	if m := r.MarkdownCopies; m != nil {
		out = append(out, fmt.Sprintf("%s read: %d links (%d inline, %d reference-style), %d of them to .md files (%d inline, %d reference-style); %d return 404 (%d inline, %d reference-style)",
			count(m.Copies, "Markdown copy"), m.Inline+m.Reference, m.Inline, m.Reference, m.MDInline+m.MDReference, m.MDInline, m.MDReference,
			m.BrokenInline+m.BrokenReference, m.BrokenInline, m.BrokenReference))
	}
	return out
}

func writeRunText(w io.Writer, r *Run) {
	lines := r.Lines()
	if len(lines) == 0 {
		return
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run: "+lines[0])
	for _, l := range lines[1:] {
		fmt.Fprintln(w, "  "+l)
	}
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if strings.HasSuffix(word, "y") && !strings.HasSuffix(word, "ey") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(word, "y"))
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func sum(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}
