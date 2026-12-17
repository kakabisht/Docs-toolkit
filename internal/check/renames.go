package check

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/collector"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/yamlkeys"
)

// yamlBlock is a YAML example read once for every check that needs it. An
// example in an included file is read once, at the file it is written in.
type yamlBlock struct {
	p    *model.Page
	cb   model.CodeBlock
	file string // where the example is written
	refs []collector.Ref
}

// srcFile is the file a block or span of p is written in: the included file
// it came from, or p's own.
func srcFile(p *model.Page, from string) string {
	if from != "" {
		return from
	}
	return fileOf(p)
}

func (c *checker) yamlBlocks() []yamlBlock {
	if c.yaml != nil {
		return c.yaml
	}
	c.yaml = []yamlBlock{}
	seen := map[fileLine]bool{}
	for _, p := range c.s.Pages {
		if p.Err != "" {
			continue
		}
		for _, cb := range p.CodeBlocks {
			switch strings.ToLower(cb.Lang) {
			case "yaml", "yml":
				k := fileLine{srcFile(p, cb.From), cb.Line}
				if seen[k] {
					continue // an included example, read on an earlier page
				}
				seen[k] = true
				c.yaml = append(c.yaml, yamlBlock{p, cb, k.file, collector.Refs(yamlkeys.Read(cb.Content))})
			}
		}
	}
	return c.yaml
}

// deprecatedNames reports old component names from the rename map: in YAML
// examples (component definitions, pipeline lists, commented-out config and
// snippets of one component's settings) and in inline code. A component's
// kind comes from where its key is written, so a setting that happens to
// share an old name (protocol.otlp in the load-balancing exporter) is not
// reported.
func (c *checker) deprecatedNames() {
	m := c.opt.Renames
	if m == nil {
		return
	}
	blocks := c.yamlBlocks()
	unambiguous := c.renamedKind
	report := func(file string, block, line int, id, kind string, where ...string) {
		t := collector.TypeOf(id)
		newID := m.New(kind, t) + strings.TrimPrefix(id, t)
		msg := fmt.Sprintf("%s is the old name of the %s %s", id, m.New(kind, t), kind)
		if len(where) > 0 {
			msg += " (" + strings.Join(where, ", ") + ")"
		}
		hint := fmt.Sprintf("Use %s. The old name is deprecated.", newID)
		if v, ok := c.verdicts[fileLine{file, block}]; ok {
			msg += fmt.Sprintf(". %s: old names %s, new names %s", v.name, passFail(v.old.bad), passFail(v.new.bad))
			if v.new.bad && !v.old.bad {
				hint = fmt.Sprintf("Check before you rename: with the new names the example fails %s: %s", v.name, v.new.msg)
			}
		}
		c.e.Add("deprecated-name", file, line, 0, id, msg, hint)
	}
	for _, b := range blocks {
		file := b.file
		for _, r := range b.refs {
			kind := c.renamedRef(r)
			if kind == "" {
				continue
			}
			var where []string
			switch r.Use {
			case collector.Pipeline:
				where = append(where, "in a pipeline")
			case collector.Listed:
				where = append(where, "in a component list")
			case collector.Bare:
				where = append(where, "a snippet of its settings")
			}
			if r.Commented {
				where = append(where, "in commented-out YAML")
			}
			report(file, b.cb.Line, b.cb.LineOf(r.Line), r.ID, kind, where...)
		}
	}
	for _, p := range c.s.Pages {
		if p.Err != "" {
			continue
		}
		for _, s := range p.InlineCode {
			id := strings.TrimSpace(s.Text)
			t := collector.TypeOf(id)
			if t == "" {
				continue
			}
			// the prose says which kind: "the `otlp` exporter", "`otlp` and
			// `debug` exporters", "the exporter `otlp`"
			if kind := proseKind(s.Before, s.After); kind != "" {
				if m.New(kind, t) != "" {
					report(srcFile(p, s.From), 0, s.Line, id, kind, "in text")
				}
				continue
			}
			if kind := unambiguous(t); kind != "" {
				report(srcFile(p, s.From), 0, s.Line, id, kind, "in inline code")
			}
		}
		for _, cb := range p.CodeBlocks {
			if !strings.EqualFold(cb.Lang, "mermaid") {
				continue
			}
			for i, line := range strings.Split(cb.Content, "\n") {
				for _, d := range diagramLabels(line) {
					if m.New(d.kind, collector.TypeOf(d.id)) != "" {
						report(srcFile(p, cb.From), 0, cb.LineOf(i+1), d.id, d.kind, "in a diagram label")
					}
				}
			}
		}
	}
}

// usedAs returns the kinds each component type is configured as in the docs'
// own examples.
func (c *checker) usedAs() map[string]map[string]bool {
	if c.kindsUsed != nil {
		return c.kindsUsed
	}
	c.kindsUsed = map[string]map[string]bool{}
	for _, b := range c.yamlBlocks() {
		for _, r := range b.refs {
			if r.Kind != "" {
				if c.kindsUsed[r.Type] == nil {
					c.kindsUsed[r.Type] = map[string]bool{}
				}
				c.kindsUsed[r.Type][r.Kind] = true
			}
		}
	}
	return c.kindsUsed
}

// renamedKind returns the one kind in which name is an old name and no other
// kind's current name, or "". An old name that is still another kind's name
// ("otlp" is still the OTLP receiver) is ambiguous where the kind can't be
// seen.
func (c *checker) renamedKind(name string) string {
	m := c.opt.Renames
	if m == nil {
		return ""
	}
	ks := m.Kinds(name)
	if len(ks) != 1 {
		return ""
	}
	for other := range c.usedAs()[name] {
		if other != ks[0] && m.New(other, name) == "" {
			return ""
		}
	}
	for _, other := range collector.Kinds {
		if other != ks[0] && m.Current(other, name) {
			return ""
		}
	}
	return ks[0]
}

// kindOn returns the kind of a component type in an example on page p where
// nothing in the example says it: from the rename map, or the one kind the
// page's other examples configure it as. A snippet is read in its page's
// context, so an OBI config's attributes: on a page with no Collector
// processors is not taken for the attributes processor.
func (c *checker) kindOn(p *model.Page, t string) string {
	if k := c.renamedKind(t); k != "" {
		return k
	}
	if c.pageKinds == nil {
		c.pageKinds = map[*model.Page]map[string]map[string]bool{}
	}
	used, ok := c.pageKinds[p]
	if !ok {
		used = map[string]map[string]bool{}
		for _, cb := range p.CodeBlocks {
			if l := strings.ToLower(cb.Lang); l != "yaml" && l != "yml" {
				continue
			}
			for _, r := range collector.Refs(yamlkeys.Read(cb.Content)) {
				if r.Kind != "" {
					if used[r.Type] == nil {
						used[r.Type] = map[string]bool{}
					}
					used[r.Type][r.Kind] = true
				}
			}
		}
		c.pageKinds[p] = used
	}
	var only string
	for k := range used[t] {
		if only != "" {
			return ""
		}
		only = k
	}
	return only
}

func passFail(bad bool) string {
	if bad {
		return "fail"
	}
	return "pass"
}

var (
	kinds = `(receiver|processor|exporter|connector|extension)s?\b`
	// after the code span: more code spans joined by "," "and" "or", then
	// the kind ("`otlp` and `debug` exporters")
	kindAfter = regexp.MustCompile("(?i)^(?:\\s*(?:,|,?\\s*(?:and|or))\\s*`[^`]+`)*\\s+" + kinds)
	// before it: "the exporter `otlp`"
	kindBefore = regexp.MustCompile(`(?i)\b` + kinds + `\s+$`)
	// a diagram label: an id, perhaps quoted, then the kind ("#quot;otlp#quot; Exporter")
	diagramLabel = regexp.MustCompile("(?i)(?:^|[\\s\"'`\\[(|>])([a-z][a-z0-9_]*(?:/[\\w.-]+)?)[\"'`]?\\s+" + kinds)
)

// proseKind returns the component kind the words around an inline code span
// name, or "".
func proseKind(before, after string) string {
	if m := kindAfter.FindStringSubmatch(after); m != nil {
		return strings.ToLower(m[1])
	}
	if m := kindBefore.FindStringSubmatch(before); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

type labelRef struct{ id, kind string }

// diagramLabels returns the components a diagram line names with their
// kind, as Mermaid labels do: ["`#quot;otlp#quot; Exporter`"].
func diagramLabels(line string) []labelRef {
	line = strings.ReplaceAll(line, "#quot;", `"`)
	var out []labelRef
	for _, m := range diagramLabel.FindAllStringSubmatch(line, -1) {
		if collector.TypeOf(m[1]) != "" && m[1] == strings.ToLower(m[1]) {
			out = append(out, labelRef{m[1], strings.ToLower(m[2])})
		}
	}
	return out
}

// renamedRef returns the kind under which a component reference in an
// example has a new name, or "" when it has none or its kind can't be told.
func (c *checker) renamedRef(r collector.Ref) string {
	m := c.opt.Renames
	if m == nil {
		return ""
	}
	kind := r.Kind
	if r.Use == collector.Bare {
		if kind = c.renamedKind(r.Type); kind == "" {
			return ""
		}
	}
	if m.New(kind, r.Type) == "" && (kind == "receiver" || kind == "exporter") && m.New("connector", r.Type) != "" {
		kind = "connector" // a connector is listed as a receiver or exporter
	}
	if m.New(kind, r.Type) == "" {
		return ""
	}
	return kind
}

// renamedExample returns a YAML example with the old component names its
// references use replaced by the new ones, where they are written, and
// whether anything changed. Validators without prepare: collector get it to
// compare the old names with the new.
func (c *checker) renamedExample(file string, cb model.CodeBlock) (string, bool) {
	var refs []collector.Ref
	for _, b := range c.yamlBlocks() {
		if b.file == file && b.cb.Line == cb.Line {
			refs = b.refs
		}
	}
	lines := strings.Split(cb.Content, "\n")
	changed := false
	for _, r := range refs {
		kind := c.renamedRef(r)
		if kind == "" || r.Line < 1 || r.Line > len(lines) {
			continue
		}
		newID := c.opt.Renames.New(kind, r.Type) + strings.TrimPrefix(r.ID, r.Type)
		re := regexp.MustCompile(`(^|[^\w/.-])` + regexp.QuoteMeta(r.ID) + `($|[^\w/.-])`)
		if loc := re.FindStringSubmatchIndex(lines[r.Line-1]); loc != nil {
			l := lines[r.Line-1]
			lines[r.Line-1] = l[:loc[3]] + newID + l[loc[4]:]
			changed = true
		}
	}
	return strings.Join(lines, "\n"), changed
}
