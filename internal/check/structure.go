package check

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"unicode"
	"unicode/utf8"

	"errors"
	"fmt"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"
	"regexp"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

func (c *checker) structure() {
	titles := map[string][]*model.Page{}
	for _, p := range c.s.Pages {
		if p.Err != "" {
			continue
		}
		f := fileOf(p)
		// headings
		prev := 0
		if p.Title != "" {
			prev = 1 // the front matter title renders as the H1
		}
		h1 := 0
		for _, h := range p.Headings {
			if strings.TrimSpace(h.Text) == "" {
				c.e.Add("heading-empty", f, h.Line, 0, "", "Heading has no text", "Remove it or give it a title.")
				continue
			}
			if h.Level == 1 {
				h1++
				if h1 > 1 {
					c.e.Add("heading-multiple-h1", f, h.Line, 0, "", fmt.Sprintf("Second H1 %q", h.Text), "Use one H1 per page; make the others H2.")
				}
			}
			if prev > 0 && h.Level > prev+1 {
				c.e.Add("heading-skipped-level", f, h.Line, 0, "", fmt.Sprintf("H%d %q follows H%d", h.Level, h.Text, prev), fmt.Sprintf("Make it an H%d, or add the missing level.", prev+1))
			}
			prev = h.Level
		}
		// code blocks: one finding per block where there are lines, one per
		// page for rendered HTML, which has none
		taggable, untagged := 0, 0
		for _, cb := range p.CodeBlocks {
			if !cb.Taggable() {
				continue
			}
			taggable++
			if cb.Lang != "" {
				continue
			}
			if cb.Line > 0 || p.Format != "html" {
				c.e.Add("code-missing-language", srcFile(p, cb.From), cb.Line, 0, "", "Code block has no language", "Add one (```bash, ```yaml, ```text) so readers and agents can tell commands from output.")
			} else {
				untagged++
			}
		}
		if untagged > 0 {
			c.e.Add("code-missing-language", f, 0, 0, "", fmt.Sprintf("%d of %d code blocks have no language", untagged, taggable), "Mark each <pre> with a language (class=\"language-bash\" or data-language=\"bash\") so readers and agents can tell commands from output.")
		}
		// leftover markers in prose and headings (code is excluded)
		pats := c.opt.TodoPatterns
		if pats == nil {
			pats = DefaultTodo
		}
		// a paragraph from an include is reported where it is written
		scan := func(text, f string, line int) {
			mention := ""
			for _, re := range pats {
				for _, loc := range re.FindAllStringIndex(text, -1) {
					m := text[loc[0]:loc[1]]
					if !mentioned(text, loc[0], loc[1]) {
						c.e.Add("content-todo", f, c.lineWith(f, line, m), 0, m, fmt.Sprintf("Leftover marker %q", m), "Finish or remove it before publishing.")
						return
					}
					if mention == "" {
						mention = m
					}
				}
			}
			if mention != "" {
				c.e.Add("content-todo-mention", f, c.lineWith(f, line, mention), 0, mention, fmt.Sprintf("Mentions %q in running text: probably about a %s, not a leftover one", mention, mention), "Check it isn't a marker left in by mistake. If these are noise, turn the rule off in check.rules.")
			}
		}
		for _, para := range p.Paragraphs {
			if para.From != "" {
				scan(para.Text, para.From, para.Line)
			} else {
				scan(para.Text, f, para.Line)
			}
		}
		for _, h := range p.Headings {
			scan(h.Text, f, h.Line)
		}
		if t := strings.ToLower(strings.TrimSpace(p.Title)); t != "" && !p.Draft {
			// a site with a copy of its docs per version repeats every
			// title in each copy: compare titles within a version
			if v, ok := c.s.VersionOf(p); ok {
				t = v.Folder + "\x00" + t
			}
			titles[t] = append(titles[t], p)
		}
	}
	keys := make([]string, 0, len(titles))
	for k := range titles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// one finding per group of pages with the same title, on the first page
	// (the first one the filter keeps, with --changed-only)
	for _, k := range keys {
		ps := titles[k]
		if len(ps) < 2 {
			continue
		}
		sort.Slice(ps, func(i, j int) bool { return fileOf(ps[i]) < fileOf(ps[j]) })
		at := ps[0]
		if c.e.Filter != nil {
			for _, p := range ps {
				if c.e.Filter[fileOf(p)] {
					at = p
					break
				}
			}
		}
		var others []string
		docTitles := map[string]bool{}
		for _, o := range ps {
			if o != at {
				others = append(others, fileOf(o))
			}
			docTitles[strings.TrimSpace(o.HTMLTitle)] = true
		}
		msg := fmt.Sprintf("Title %q is used by %d pages: this one and %s", at.Title, len(ps), listSome(others, 5))
		hint := "Make titles specific so readers, search and agents can tell the pages apart."
		if !docTitles[""] && len(docTitles) > 1 {
			msg += fmt.Sprintf(". Their <title> tags differ (this page's is %q), so it is the H1 that repeats", at.HTMLTitle)
			hint = "Put what makes each page different into its H1, as the <title> does."
		}
		c.e.Add("title-duplicate", fileOf(at), 1, 0, "", msg, hint)
	}
}

// lineWith is the line, from line on, of the source file that holds text:
// a paragraph's line is where it starts, and a marker may be on a later one.
// It is line when the file can't be read or the text isn't found nearby.
func (c *checker) lineWith(file string, line int, text string) int {
	if line <= 0 || c.s.Mode != crawl.Local || c.s.Root == "" {
		return line
	}
	if c.lines == nil {
		c.lines = map[string][]string{}
	}
	ls, ok := c.lines[file]
	if !ok {
		if b, err := os.ReadFile(filepath.Join(c.s.Root, filepath.FromSlash(file))); err == nil {
			ls = strings.Split(string(b), "\n")
		}
		c.lines[file] = ls
	}
	for i := line - 1; i >= 0 && i < len(ls) && i < line-1+50; i++ {
		if strings.Contains(ls[i], text) {
			return i + 1
		}
	}
	return line
}

// listSome joins up to n items and says how many more there are.
func listSome(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:n], ", "), len(items)-n)
}

func (c *checker) metadata() {
	for _, p := range c.s.Pages {
		if p.Err != "" || p.RepoPath == "" {
			continue
		}
		f := fileOf(p)
		if p.FrontMatterErr != "" {
			c.e.Add("frontmatter-invalid", f, 1, 0, "", "Front matter does not parse: "+firstLine(p.FrontMatterErr), "")
			continue
		}
		if strings.TrimSpace(p.Title) == "" {
			c.e.Add("frontmatter-missing-title", f, 1, 0, "", "Page has no title", "Add `title:` to the front matter or an H1.")
		}
		if c.opt.Schema != nil && p.Format == "markdown" {
			c.validate(p)
		}
		if !c.opt.Vocab.Empty() {
			for _, tag := range p.Tags {
				name, known, alias := c.opt.Vocab.Canonical(tag)
				line := keyLine(p.Raw, "tags", "keywords")
				switch {
				case !known:
					c.e.Add("tag-not-in-vocabulary", f, line, 0, tag, fmt.Sprintf("Tag %q is not in the vocabulary", tag), "Use an existing term, or add it to the vocabulary file after review.")
				case alias:
					c.e.Add("tag-alias", f, line, 0, tag, fmt.Sprintf("Tag %q is an alias of %q", tag, name), fmt.Sprintf("Use %q.", name))
				}
			}
		}
	}
}

func (c *checker) validate(p *model.Page) {
	// round-trip through JSON so YAML dates and TOML values become JSON types
	b, err := json.Marshal(p.FrontMatter)
	if err != nil {
		return
	}
	var inst any
	if err := json.Unmarshal(b, &inst); err != nil {
		return
	}
	err = c.opt.Schema.Validate(inst)
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return
	}
	for _, leaf := range leaves(ve) {
		key := ""
		if len(leaf.InstanceLocation) > 0 {
			key = leaf.InstanceLocation[0]
		}
		loc := "/" + strings.Join(leaf.InstanceLocation, "/")
		msg := leaf.ErrorKind.LocalizedString(message.NewPrinter(language.English))
		line := 1
		if key != "" {
			line = keyLine(p.Raw, key)
		}
		if missing := missingProps.FindStringSubmatch(msg); missing != nil {
			key = strings.Trim(missing[1], "'")
		}
		c.e.Add("frontmatter-schema", fileOf(p), line, 0, key, fmt.Sprintf("Front matter %s: %s", loc, msg), "")
	}
}

var missingProps = regexp.MustCompile(`missing propert(?:y|ies) (.+)$`)

func leaves(ve *jsonschema.ValidationError) []*jsonschema.ValidationError {
	if len(ve.Causes) == 0 {
		return []*jsonschema.ValidationError{ve}
	}
	var out []*jsonschema.ValidationError
	for _, c := range ve.Causes {
		out = append(out, leaves(c)...)
	}
	return out
}

// keyLine finds the line of a top-level front matter key, or 1.
func keyLine(raw []byte, keys ...string) int {
	lines := strings.Split(string(raw), "\n")
	for i, l := range lines {
		if i > 0 && (strings.TrimSpace(l) == "---" || strings.TrimSpace(l) == "+++") {
			break
		}
		for _, k := range keys {
			if strings.HasPrefix(l, k+":") || strings.HasPrefix(l, k+" =") || strings.HasPrefix(l, k+"=") {
				return i + 1
			}
		}
	}
	return 1
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// CompileSchema loads a JSON Schema file, written in JSON or YAML.
func CompileSchema(file string) (*jsonschema.Schema, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var doc any
	if strings.HasSuffix(file, ".yaml") || strings.HasSuffix(file, ".yml") {
		var y any
		if err := yaml.Unmarshal(b, &y); err != nil {
			return nil, err
		}
		j, err := json.Marshal(y)
		if err != nil {
			return nil, err
		}
		b = j
	}
	if doc, err = jsonschema.UnmarshalJSON(bytes.NewReader(b)); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("file:///frontmatter.schema.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("file:///frontmatter.schema.json")
}

// determiners are words that, right before a marker, make it the subject of
// the sentence ("the TODO warned") rather than a note to the writer.
var determiners = map[string]bool{
	"the": true, "a": true, "an": true, "this": true, "that": true, "these": true, "those": true,
	"its": true, "their": true, "our": true, "his": true, "her": true, "any": true, "each": true,
	"every": true, "no": true, "one": true, "another": true, "such": true,
}

// mentioned reports whether the marker at text[i:j] is written about rather
// than left in: quoted ("TODO", 'TODO', “TODO”), or right after a
// determiner ("the TODO warned").
func mentioned(text string, i, j int) bool {
	before, after := text[:i], text[j:]
	open, size := utf8.DecodeLastRuneInString(before)
	closing, _ := utf8.DecodeRuneInString(after)
	if size > 0 && strings.ContainsRune(`"'“‘«`, open) && strings.ContainsRune(`"'”’»`, closing) {
		return true
	}
	trimmed := strings.TrimRight(before, " \t")
	if trimmed == "" || len(trimmed) == len(before) {
		return false // no word before it, or no space between them
	}
	last := trimmed
	if k := strings.LastIndexFunc(trimmed, func(r rune) bool { return !unicode.IsLetter(r) }); k >= 0 {
		_, n := utf8.DecodeRuneInString(trimmed[k:])
		last = trimmed[k+n:]
	}
	return determiners[strings.ToLower(last)]
}
