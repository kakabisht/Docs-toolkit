// Package yamlkeys reads the keys and list items of a YAML snippet, each with
// the line it is written on. Snippets in docs often don't parse: they hold
// placeholders such as "...", or part of the YAML is commented out (Helm
// values). Those are read line by line instead, by indentation, so their keys
// are still found, and commented-out keys are reported as such.
package yamlkeys

import (
	"errors"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Key is a mapping key.
type Key struct {
	Path      []string // keys from the snippet root to this one, this one last
	Line      int      // 1-based line within the snippet
	Commented bool     // written in a commented-out line
	Value     string   // the key's value when it is a plain scalar on the same line
	InList    bool     // a key of a mapping that is a list item ("- name: x")
}

// Item is a scalar list item.
type Item struct {
	Path      []string // the key whose list it is in
	Value     string
	Line      int
	Commented bool
}

// Snippet is what was read.
type Snippet struct {
	Keys  []Key
	Items []Item
	// Parsed is false when the snippet is not valid YAML and was read line by
	// line.
	Parsed bool
}

var (
	// a commented-out line that holds YAML, not prose: "# key:" or "# - item".
	// Keys start lower case, so "# Note: ..." and "# TODO: ..." stay comments.
	commentedYAML = regexp.MustCompile(`^(\s*)#\s?(\s*(?:[a-z0-9_"'][\w./"'-]*\s*:(?:\s|$)|-\s+\S).*)$`)
	commentLine   = regexp.MustCompile(`^\s*#`)
	keyLine       = regexp.MustCompile(`^("[^"]+"|'[^']+'|[A-Za-z0-9_][\w./-]*)\s*:(?:\s+(.*))?$`)
	itemLine      = regexp.MustCompile(`^-(?:\s+(.*))?$`)
)

// Uncomment returns src with its commented-out YAML lines ("# key: value",
// "# - item") turned back into YAML, and whether there were any. Prose
// comments stay as they are.
func Uncomment(src string) (string, bool) {
	lines, commented := uncomment(src)
	return strings.Join(lines, "\n"), len(commented) > 0
}

// uncomment returns the lines of src with commented-out YAML turned back into
// YAML, and which lines (1-based) were commented out.
func uncomment(src string) ([]string, map[int]bool) {
	lines := strings.Split(src, "\n")
	uncommented := make([]string, len(lines))
	commented := map[int]bool{}
	for i, l := range lines {
		if m := commentedYAML.FindStringSubmatch(l); m != nil {
			uncommented[i] = m[1] + m[2]
			commented[i+1] = true
			continue
		}
		uncommented[i] = l
	}
	return uncommented, commented
}

// Read reads src.
func Read(src string) Snippet {
	uncommented, commented := uncomment(src)
	var s Snippet
	if keys, items, err := parseNodes(src); err == nil {
		s = Snippet{Keys: keys, Items: items, Parsed: true}
		if len(commented) == 0 {
			return s
		}
		// add what the commented-out lines hold, placed by the lines around them
		lk, li := byLines(uncommented)
		for _, k := range lk {
			if commented[k.Line] {
				k.Commented = true
				s.Keys = append(s.Keys, k)
			}
		}
		for _, it := range li {
			if commented[it.Line] {
				it.Commented = true
				s.Items = append(s.Items, it)
			}
		}
		return s
	}
	keys, items := byLines(uncommented)
	for i := range keys {
		keys[i].Commented = commented[keys[i].Line]
	}
	for i := range items {
		items[i].Commented = commented[items[i].Line]
	}
	return Snippet{Keys: keys, Items: items}
}

// parseNodes reads every document in src with the YAML parser.
func parseNodes(src string) ([]Key, []Item, error) {
	dec := yaml.NewDecoder(strings.NewReader(src))
	var keys []Key
	var items []Item
	var walk func(n *yaml.Node, path []string, inList bool)
	walk = func(n *yaml.Node, path []string, inList bool) {
		switch n.Kind {
		case yaml.DocumentNode:
			for _, c := range n.Content {
				walk(c, path, false)
			}
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				if k.Kind != yaml.ScalarNode {
					continue
				}
				p := append(append([]string{}, path...), k.Value)
				key := Key{Path: p, Line: k.Line, InList: inList}
				if v.Kind == yaml.ScalarNode && v.Line == k.Line {
					key.Value = v.Value
				}
				keys = append(keys, key)
				walk(v, p, false)
			}
		case yaml.SequenceNode:
			for _, c := range n.Content {
				if c.Kind == yaml.ScalarNode {
					items = append(items, Item{Path: path, Value: c.Value, Line: c.Line})
					continue
				}
				walk(c, path, true)
			}
		}
	}
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		walk(&doc, nil, false)
	}
	return keys, items, nil
}

type level struct {
	indent int
	key    string
	inList bool // the key belongs to a list item's mapping
}

// byLines reads YAML by indentation, without a parser, for snippets that
// don't parse.
func byLines(lines []string) ([]Key, []Item) {
	var keys []Key
	var items []Item
	var stack []level
	path := func() []string {
		p := make([]string, len(stack))
		for i, l := range stack {
			p[i] = l.key
		}
		return p
	}
	pop := func(indent int, inclusive bool) {
		for len(stack) > 0 {
			top := stack[len(stack)-1].indent
			if top > indent || (inclusive && top == indent) {
				stack = stack[:len(stack)-1]
				continue
			}
			break
		}
	}
	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		if strings.TrimSpace(raw) == "" || commentLine.MatchString(raw) {
			continue
		}
		text := stripComment(raw)
		trimmed := strings.TrimLeft(text, " \t")
		indent := len(text) - len(trimmed)
		trimmed = strings.TrimSpace(trimmed)
		if trimmed == "---" || trimmed == "..." {
			if indent == 0 {
				stack = nil
			}
			continue
		}
		if m := itemLine.FindStringSubmatch(trimmed); m != nil {
			// an item belongs to the nearest key at or above its indentation:
			// a list may be written at its key's own indentation (key:\n- a)
			pop(indent, false)
			content := strings.TrimSpace(m[1])
			if km := keyLine.FindStringSubmatch(content); km != nil {
				// a mapping inside the list: its keys belong to the list's key
				k := unquote(km[1])
				keys = append(keys, Key{Path: append(path(), k), Line: i + 1, Value: scalar(km[2]), InList: true})
				stack = append(stack, level{indent + 2, k, true})
				i = flowItems(lines, i, km[2], append(path(), k), &items)
				continue
			}
			if content != "" && !strings.HasPrefix(content, "[") && !strings.HasPrefix(content, "{") {
				items = append(items, Item{Path: path(), Value: unquote(content), Line: i + 1})
			}
			continue
		}
		km := keyLine.FindStringSubmatch(trimmed)
		if km == nil {
			continue // a continuation line, a placeholder or a scalar
		}
		// a key at the indentation of a list item's first key is that item's too
		inList := len(stack) > 0 && stack[len(stack)-1].indent == indent && stack[len(stack)-1].inList
		pop(indent, true)
		k := unquote(km[1])
		stack = append(stack, level{indent, k, inList})
		keys = append(keys, Key{Path: path(), Line: i + 1, Value: scalar(km[2]), InList: inList})
		i = flowItems(lines, i, km[2], path(), &items)
	}
	return keys, items
}

// flowItems reads a flow list value ("[a, b]"), which may run over several
// lines, as items of path. It returns the last line it read.
func flowItems(lines []string, i int, value string, path []string, items *[]Item) int {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") {
		return i
	}
	value = value[1:]
	for {
		end := strings.Index(value, "]")
		part := value
		if end >= 0 {
			part = value[:end]
		}
		for _, v := range strings.Split(part, ",") {
			if v = unquote(strings.TrimSpace(v)); v != "" {
				*items = append(*items, Item{Path: path, Value: v, Line: i + 1})
			}
		}
		if end >= 0 || i+1 >= len(lines) {
			return i
		}
		i++
		value = stripComment(lines[i])
	}
}

// stripComment removes a trailing " # comment" that is not inside quotes.
func stripComment(s string) string {
	inS, inD := false, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inD {
				inS = !inS
			}
		case '"':
			if !inS {
				inD = !inD
			}
		case '#':
			if !inS && !inD && i > 0 && (s[i-1] == ' ' || s[i-1] == '\t') {
				return strings.TrimRight(s[:i], " \t")
			}
		}
	}
	return strings.TrimRight(s, " \t\r")
}

// scalar is a value written after a key, unless it opens a list, a mapping
// or a block.
func scalar(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v[:1], "[{|>&*!") {
		return ""
	}
	return unquote(v)
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}
