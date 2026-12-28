// Package model holds the types shared by the crawler, graph, link checker and audit.
package model

import "time"

// Heading is a section heading inside a page.
type Heading struct {
	Level  int    `json:"level"`
	Text   string `json:"text"`
	Anchor string `json:"anchor"`
	Line   int    `json:"line,omitempty"`
}

// Link is a hyperlink (or image reference) found in a page.
type Link struct {
	Href    string `json:"href"`
	Text    string `json:"text,omitempty"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	From    string `json:"from,omitempty"`    // file the link was written in, when it came from an include
	Section string `json:"section,omitempty"` // anchor of the heading the link sits under
	Image   bool   `json:"image,omitempty"`
	Nav     bool   `json:"nav,omitempty"` // site navigation (header, sidebar, footer), not page content
	// Reference is set for a reference-style link ([text][label]). Its Line
	// and Column are where the definition's URL is written ([label]: url),
	// and TextLine is the line of the link text.
	Reference bool `json:"reference,omitempty"`
	TextLine  int  `json:"text_line,omitempty"`
	// Decorative is set for an image whose alt attribute is present and
	// empty (alt=""): WCAG's way to mark an image that carries no meaning.
	Decorative bool `json:"decorative,omitempty"`
	// Generated is set for a link the site generator writes into the page,
	// such as the list of child pages on a Docsy section index. It is always
	// valid, so it is not checked, but it counts for orphans, dead ends and
	// click depth.
	Generated bool `json:"generated,omitempty"`
	// Conditional is set for a link written inside a template {{ if }} or
	// {{ with }} block of an included file (Hugo include partials take
	// parameters): whether it renders depends on the including page.
	Conditional bool `json:"conditional,omitempty"`
	// FromModule is set for MDX imports, whose relative links resolve from the
	// partial's own folder; inlined includes resolve from the including page.
	FromModule bool `json:"-"`
}

// Suppression turns a rule off for a range of lines, from a comment in the
// page such as <!-- markdownlint-disable MD001 -->.
type Suppression struct {
	Rule string // docsbot rule ID
	From int    // first line
	To   int    // last line; 0 means the end of the file
}

// CodeBlock is a fenced or <pre> code block.
type CodeBlock struct {
	Lang    string `json:"lang"`
	Lines   int    `json:"lines"`
	Line    int    `json:"line,omitempty"`
	Content string `json:"-"`
	Fenced  bool   `json:"fenced,omitempty"` // fenced, delimited or <pre>, so a language can be declared
	From    string `json:"from,omitempty"`   // file the block was written in, when it came from an include
}

// Taggable reports whether the block can declare a language. Indented
// Markdown code can't; check, audit and agent-ready count only blocks that can.
func (c CodeBlock) Taggable() bool { return c.Fenced }

// LineOf is the file line of the block's content line i (1-based), or 0 when
// the block's position is unknown (HTML pages). A fenced block's Line is its
// opening fence; an indented block's is its first content line.
func (c CodeBlock) LineOf(i int) int {
	if c.Line <= 0 || i <= 0 {
		return 0
	}
	if c.Fenced {
		return c.Line + i
	}
	return c.Line + i - 1
}

// Include is a file pulled into a page (include shortcode, MDX import, AsciiDoc include::).
type Include struct {
	Target string `json:"target"`
	Line   int    `json:"line,omitempty"`
	Kind   string `json:"kind"`           // shortcode | import | include
	Path   string `json:"path,omitempty"` // resolved path relative to the repository root, when found
}

// Span is a piece of inline text with its location (inline code, table cells).
type Span struct {
	Text string `json:"text"`
	Line int    `json:"line,omitempty"`
	From string `json:"from,omitempty"` // file the span was written in, when it came from an include
	// Before and After are a little of the source text around an inline
	// code span, within its paragraph, so a check can read what the prose
	// says the code is: "the `otlp` exporter".
	Before string `json:"-"`
	After  string `json:"-"`
}

// Paragraph is a block of prose under a heading.
// Gated is a page behind a sign-in wall: the site served a sign-in page in
// its place, so it isn't read or scored.
type Gated struct {
	URL string `json:"url"`
	Why string `json:"why"` // what shows it is a wall
}

type Paragraph struct {
	Text    string `json:"text"`
	Line    int    `json:"line,omitempty"`
	Section string `json:"section,omitempty"`
	From    string `json:"from,omitempty"` // file the paragraph was written in, when it came from an include
}

// Page is one parsed docs page, from a live site or a local repo.
type Page struct {
	Key         string          `json:"key"`            // canonical id used for graph nodes and link matching
	URL         string          `json:"url,omitempty"`  // absolute URL, when known
	Path        string          `json:"path,omitempty"` // file path relative to the content root (local mode)
	Title       string          `json:"title"`
	HTMLTitle   string          `json:"html_title,omitempty"` // the <title> element of an HTML page, which Title (the H1) may differ from
	Description string          `json:"description,omitempty"`
	Format      string          `json:"format"` // markdown | html
	Headings    []Heading       `json:"headings"`
	Anchors     map[string]bool `json:"-"`
	// AnchorsHidden says why some of an HTML page's anchors may not be in its
	// HTML: it loads a script that adds ids in the browser, or none of its
	// headings has an id. "" when the HTML is all there is.
	AnchorsHidden string `json:"-"`
	// AnchorRedirects are old anchors a script on the page forwards to
	// another address, from the script's map (#old -> new address). Set
	// with AnchorsHidden; an anchor the map doesn't list goes to the
	// script's fallback page.
	AnchorRedirects map[string]string `json:"-"`
	// NoIndex is set when a robots meta tag asks search engines not to index
	// the page (live mode).
	NoIndex bool `json:"-"`
	// Canonical is the page's <link rel="canonical"> URL (HTML pages).
	Canonical string `json:"-"`
	// HTMLCode are the code blocks of the page's HTML, when it was read from
	// Markdown and its HTML twin was read too (live mode): the two show
	// whether the site's renderer keeps each block's language.
	HTMLCode []CodeBlock `json:"-"`
	// BlockShortcodes are shortcodes on a line of their own that docsbot
	// doesn't expand ({{< cli/tools-list >}}): they may write headings when
	// the site is built, so an id missing from the source may be there.
	BlockShortcodes []string    `json:"-"`
	Links           []Link      `json:"links"`
	CodeBlocks      []CodeBlock `json:"code_blocks"`
	Words           int         `json:"words"`
	Chars           int         `json:"chars"` // characters of content: the source of Markdown, the main text of HTML
	Status          int         `json:"status,omitempty"`
	FinalURL        string      `json:"final_url,omitempty"`
	Source          string      `json:"source"` // llms.txt | sitemap | crawl | local
	Aliases         []string    `json:"aliases,omitempty"`
	Draft           bool        `json:"draft,omitempty"`
	Err             string      `json:"error,omitempty"`
	// SoftNotFound is set when the site answered a success status with its
	// not-found page (a soft 404). Err is set too (live mode).
	SoftNotFound bool `json:"-"`
	// NotChecked says why a page is read only as a link target, not checked:
	// it is excluded from the run, or the generator doesn't write it (Hugo
	// build.render). Links to it resolve; its anchors aren't known, so
	// fragments on links to it aren't checked.
	NotChecked string `json:"-"`
	// Text is the main text of a short HTML page (parse.ShortTextWords words
	// or fewer), and PasswordField is set when the page has a password
	// input: together they tell a sign-in wall from content (live mode).
	Text          string `json:"-"`
	PasswordField bool   `json:"-"`
	// NeedsScript is set when an HTML page has no content until a script
	// runs in the browser.
	NeedsScript bool `json:"-"`

	// Local-repository fields.
	RepoPath       string         `json:"repo_path,omitempty"` // path relative to the repository root
	FrontMatter    map[string]any `json:"front_matter,omitempty"`
	FrontMatterErr string         `json:"front_matter_error,omitempty"`
	FrontMatterEnd int            `json:"-"` // last line of the front matter block
	Tags           []string       `json:"tags,omitempty"`
	Type           string         `json:"type,omitempty"` // content type
	Audience       []string       `json:"audience,omitempty"`
	Owner          string         `json:"owner,omitempty"`
	Version        string         `json:"version,omitempty"`
	DocStatus      string         `json:"doc_status,omitempty"`    // front matter status (draft, ready ...)
	LastModified   int64          `json:"last_modified,omitempty"` // unix seconds, from git
	Includes       []Include      `json:"includes,omitempty"`
	InlineCode     []Span         `json:"-"`
	TableCells     []Span         `json:"-"` // first-column cells of tables
	Paragraphs     []Paragraph    `json:"-"`
	DefTerms       []Span         `json:"-"` // definition-list terms
	Lists          []List         `json:"-"`
	Tables         int            `json:"-"`
	Raw            []byte         `json:"-"`
	// Suppress lists the rules that comments in the page turn off, and where.
	Suppress []Suppression `json:"-"`
}

// Suppressed reports whether a comment in the page turns rule off at line.
func (p *Page) Suppressed(rule string, line int) bool {
	for _, s := range p.Suppress {
		if s.Rule == rule && line >= s.From && (s.To == 0 || line <= s.To) {
			return true
		}
	}
	return false
}

// List is a bulleted or numbered list.
type List struct {
	Ordered bool
	Items   int
	Line    int
}

// NotFound reports whether the page isn't there: the site answered 404 or
// 410, or a success status with its not-found page (live mode).
func (p *Page) NotFound() bool { return p.SoftNotFound || p.Status == 404 || p.Status == 410 }

// Redirected reports whether fetching the page ended at a different URL.
func (p *Page) Redirected() bool { return p.FinalURL != "" && p.FinalURL != p.URL }

// LLMSTxt describes the llms.txt file of a docs source.
type LLMSTxt struct {
	Location string   `json:"location"`
	Found    bool     `json:"found"`
	Size     int      `json:"size"`
	Links    []string `json:"links"` // pages listed in the file and in the llms.txt indexes it links to
	// Indexes are the nested llms.txt files that were followed (live mode).
	Indexes []string `json:"indexes,omitempty"`
	// Pages and External count Links by what they point to: distinct pages of
	// the site (a page and its .md copy count once) and other sites. Set when
	// the graph is built.
	Pages    int `json:"pages,omitempty"`
	External int `json:"external,omitempty"`
	// Text is the file's content (the top file only).
	Text string `json:"-"`
}

// Robots is what a site's robots.txt says.
type Robots struct {
	Location   string `json:"location"`
	Found      bool   `json:"found"`
	Directives int    `json:"directives"` // User-agent, Allow, Disallow and other lines
	Sitemaps   int    `json:"sitemaps"`   // Sitemap: lines
	// Generated is set when the site writes robots.txt from code (Next.js
	// app/robots.ts), so the repository has no file to read.
	Generated string `json:"generated,omitempty"`
}

// Fetched is something a run read from elsewhere because the configuration
// asks for it: a mount's folder of another repository, or the versions a
// sitemap lists.
type Fetched struct {
	For    string    `json:"for"`              // mounts[0] at /docs/agent/latest/, versions.published[0]
	Source string    `json:"source"`           // repository@ref/path, or the sitemap URL
	Commit string    `json:"commit,omitempty"` // the commit a folder was read at
	Cached bool      `json:"cached"`           // from docsbot's cache, not fetched on this run
	At     time.Time `json:"at"`               // when it was fetched
}
