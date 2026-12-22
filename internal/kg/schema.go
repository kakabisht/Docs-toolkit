package kg

import (
	"regexp"
	"sort"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// A configuration reference may be written as a schema, as Prometheus and
// Alertmanager write theirs: each key on a line with its type in angle
// brackets, optional keys in square brackets, and the keys of a type in a
// block under a heading that names it:
//
//	scrape_configs:
//	  [ - <scrape_config> ... ]
//
//	### `<scrape_config>`
//	job_name: <job_name>
//	[ scrape_interval: <duration> | default = 1m ]
//
// Such a block defines its keys. A key whose type has a block has that
// type's keys under it, so scrape_configs.job_name is defined where
// <scrape_config> is.
var (
	schemaKey     = regexp.MustCompile(`^(\s*)(?:\[\s*)?(?:-\s+)?([A-Za-z_][\w.-]*)\s*:\s*(.*)$`)
	schemaItem    = regexp.MustCompile(`^(\s*)\[?\s*-\s*<([A-Za-z_][\w-]*)>`)
	schemaLine    = regexp.MustCompile(`(?m)^\s*(?:\[\s*(?:-\s+)?[A-Za-z_][\w.-]*\s*:\s*<|[A-Za-z_][\w.-]*\s*:\s*\[?\s*<[A-Za-z_][\w-]*>|\[\s*-\s*<[A-Za-z_][\w-]*>)`)
	typeRef       = regexp.MustCompile(`<([A-Za-z_][\w-]*)>`)
	typeHeading   = regexp.MustCompile("^`?<([A-Za-z_][\\w-]*)>`?$")
	schemaMaxPath = 3
)

type schemaNode struct {
	key      string
	typ      string // the <type> of its value, if any
	indent   int
	line     int
	span     string
	page     *model.Page
	children []*schemaNode
}

// schemaBlock reports a YAML block written as a schema.
func schemaBlock(cb model.CodeBlock) bool {
	l := strings.ToLower(cb.Lang)
	return (l == "yaml" || l == "yml" || l == "") && len(schemaLine.FindAllStringIndex(cb.Content, 2)) >= 1
}

// parseSchema reads the keys of a schema block, nested by indentation.
func parseSchema(p *model.Page, cb model.CodeBlock) []*schemaNode {
	var top []*schemaNode
	var stack []*schemaNode
	for i, raw := range strings.Split(cb.Content, "\n") {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if m := schemaItem.FindStringSubmatch(raw); m != nil {
			// "[ - <type> ... ]": the list items of the key above are of this type
			indent := len(m[1])
			for j := len(stack) - 1; j >= 0; j-- {
				if stack[j].indent < indent {
					if stack[j].typ == "" {
						stack[j].typ = m[2]
					}
					break
				}
			}
			continue
		}
		m := schemaKey.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		n := &schemaNode{key: m[2], indent: len(m[1]), line: cb.LineOf(i + 1), span: t, page: p}
		if r := typeRef.FindStringSubmatch(m[3]); r != nil {
			n.typ = r[1]
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= n.indent {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			top = append(top, n)
		} else {
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, n)
		}
		stack = append(stack, n)
	}
	return top
}

// headingAbove is the text of the last heading before line.
func headingAbove(p *model.Page, line int) string {
	text := ""
	for _, h := range p.Headings {
		if h.Line > 0 && h.Line < line {
			text = h.Text
		}
	}
	return text
}

// schemaDefinitions returns, by page, the config keys the site's schema
// blocks define.
func schemaDefinitions(pages []*model.Page) map[*model.Page][]occurrence {
	types := map[string][]*schemaNode{}
	var roots []*schemaNode
	for _, p := range pages {
		for _, cb := range p.CodeBlocks {
			if !schemaBlock(cb) {
				continue
			}
			nodes := parseSchema(p, cb)
			if m := typeHeading.FindStringSubmatch(strings.TrimSpace(headingAbove(p, cb.Line))); m != nil {
				types[m[1]] = append(types[m[1]], nodes...)
			}
			// a type's keys are defined on their own too: job_name
			roots = append(roots, nodes...)
		}
	}
	out := map[*model.Page][]occurrence{}
	seen := map[string]bool{}
	var expand func(prefix string, nodes []*schemaNode, depth int, via map[string]bool)
	expand = func(prefix string, nodes []*schemaNode, depth int, via map[string]bool) {
		if depth > schemaMaxPath {
			return
		}
		for _, n := range nodes {
			name := n.key
			if prefix != "" {
				name = prefix + "." + n.key
			}
			// the full path, and the key on its own, as prose names it
			for _, nm := range []string{name, n.key} {
				if k := nm + "\x00" + n.page.Key; !seen[k] {
					seen[k] = true
					out[n.page] = append(out[n.page], occurrence{KConfig, nm, EDefines, n.line, n.span})
				}
			}
			expand(name, n.children, depth+1, via)
			if sub, ok := types[n.typ]; ok && !via[n.typ] {
				via[n.typ] = true
				expand(name, sub, depth+1, via)
				delete(via, n.typ)
			}
		}
	}
	expand("", roots, 1, map[string]bool{})
	for _, occ := range out {
		sort.SliceStable(occ, func(i, j int) bool { return occ[i].line < occ[j].line })
	}
	return out
}

// valueName reports names that are values, not keys: true, false, null and
// numbers.
func valueName(name string) bool {
	last := name
	if i := strings.LastIndex(name, "."); i >= 0 {
		last = name[i+1:]
	}
	switch strings.ToLower(last) {
	case "true", "false", "null", "yes", "no", "on", "off", "~":
		return true
	}
	return strings.Trim(name, "0123456789.-_") == ""
}
