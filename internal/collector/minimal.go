package collector

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/kakabisht/Docs-toolkit/internal/yamlkeys"
)

// ErrNotConfig is returned for an example that holds no Collector config:
// a Kubernetes manifest, a fragment with placeholders, prose.
var ErrNotConfig = errors.New("not a Collector config")

// StructureError is a mistake in how an example is laid out, found without
// running a validator, such as Collector sections written beside a Helm
// chart's config: key instead of under it.
type StructureError struct {
	Line int // in the example, from 1
	Msg  string
}

func (e *StructureError) Error() string { return e.Msg }

// Filler is the component Minimal adds where a pipeline would have no
// receiver or exporter. Collector core and contrib both ship the nop
// receiver and exporter.
const Filler = "nop/docsbot"

// Config is a Collector config built from a docs example.
type Config struct {
	root *yaml.Node // the config's mapping
	// Commented is set when the config was commented out in the example.
	Commented bool
}

// Minimal builds a Collector config that can be validated on its own from a
// docs example, the way a person checks one by hand:
//
//   - the config is the example itself, the config: key of Helm chart values,
//     or spec.config of an OpenTelemetryCollector resource;
//   - a bare snippet of one component's settings is put under its section,
//     with kindOf naming the kind of a component type ("" when unknown);
//   - when the example holds no config but its commented-out lines do, those
//     are used;
//   - pipelines drop the components the example leaves out, a pipeline left
//     with no receiver or exporter gets the Filler, and a config with no
//     pipelines gets one, so each component the example defines is checked.
func Minimal(src string, kindOf func(typ string) string) (*Config, error) {
	c, err := minimal(src, kindOf)
	if !errors.Is(err, ErrNotConfig) {
		return c, err
	}
	un, ok := yamlkeys.Uncomment(src)
	if !ok {
		return nil, err
	}
	c, err2 := minimal(un, kindOf)
	if err2 != nil {
		var se *StructureError
		if errors.As(err2, &se) {
			return nil, err2
		}
		return nil, err
	}
	c.Commented = true
	return c, nil
}

func minimal(src string, kindOf func(string) string) (*Config, error) {
	dec := yaml.NewDecoder(strings.NewReader(src))
	for {
		var doc yaml.Node
		if err := dec.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				return nil, ErrNotConfig
			}
			return nil, ErrNotConfig // a fragment with placeholders
		}
		if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
			continue
		}
		root, err := locate(doc.Content[0], kindOf, 0, 0)
		if err != nil {
			return nil, err
		}
		if root != nil {
			complete(root)
			return &Config{root: root}, nil
		}
	}
}

// locate finds the Collector config in m: nil when there is none.
func locate(m *yaml.Node, kindOf func(string) string, depth, offset int) (*yaml.Node, error) {
	// a Collector section is a mapping: service: my-app (serverless.yml) and
	// receivers: [- gomod: ...] (a builder manifest) are other formats
	var sections, foreign []string
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i].Value, m.Content[i+1]
		switch {
		case (k == "service" || Sections[k] != "") && (v.Kind == yaml.MappingNode || v.Tag == "!!null"):
			sections = append(sections, k)
		case k != "config" && !misspelt(k):
			foreign = append(foreign, k)
		}
	}
	cfgKey, cfg := entry(m, "config")
	if len(sections) > 0 {
		if cfgKey == nil && len(foreign) > 0 {
			// keys the Collector doesn't know, and not misspellings of its
			// own: another format (file_format: of SDK configuration)
			return nil, nil
		}
		if cfgKey != nil {
			verb := "is"
			if len(sections) > 1 {
				verb = "are"
			}
			return nil, &StructureError{Line: offset + cfgKey.Line, Msg: fmt.Sprintf(
				"%s %s beside config:, not under it, so what reads config: gets none of it", strings.Join(sections, " and "), verb)}
		}
		return m, nil
	}
	if cfg != nil {
		switch {
		case cfg.Kind == yaml.MappingNode:
			if r, err := locate(cfg, kindOf, depth+1, offset); r != nil || err != nil {
				if r != nil && depth == 0 {
					dropNulls(r) // Helm chart values: null removes a default
				}
				return r, err
			}
		case cfg.Kind == yaml.ScalarNode && strings.Contains(cfg.Value, ":"):
			// config: | with the config as a string (the Collector operator)
			var inner yaml.Node
			if yaml.Unmarshal([]byte(cfg.Value), &inner) == nil && len(inner.Content) > 0 && inner.Content[0].Kind == yaml.MappingNode {
				if r, err := locate(inner.Content[0], kindOf, depth+1, offset+cfg.Line); r != nil || err != nil {
					return r, err
				}
			}
		}
	}
	if _, spec := entry(m, "spec"); spec != nil && spec.Kind == yaml.MappingNode {
		if r, err := locate(spec, kindOf, depth+1, offset); r != nil || err != nil {
			return r, err
		}
	}
	if depth > 0 || kindOf == nil {
		return nil, nil
	}
	// a bare snippet: each top-level key is a component of a known kind
	bySection := map[string]*yaml.Node{}
	var order []string
	for i := 0; i+1 < len(m.Content); i += 2 {
		t := TypeOf(m.Content[i].Value)
		kind := ""
		if t != "" {
			kind = kindOf(t)
		}
		if kind == "" {
			return nil, nil
		}
		section := sectionOf(kind)
		if bySection[section] == nil {
			bySection[section] = &yaml.Node{Kind: yaml.MappingNode}
			order = append(order, section)
		}
		bySection[section].Content = append(bySection[section].Content, m.Content[i], m.Content[i+1])
	}
	if len(order) == 0 {
		return nil, nil
	}
	root := &yaml.Node{Kind: yaml.MappingNode}
	for _, s := range order {
		root.Content = append(root.Content, str(s), bySection[s])
	}
	return root, nil
}

// dropNulls removes the components and pipelines set to null, which in Helm
// chart values take the chart's defaults out of the config.
func dropNulls(root *yaml.Node) {
	isNull := func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == "!!null" }
	prune := func(m *yaml.Node) {
		if m == nil || m.Kind != yaml.MappingNode {
			return
		}
		var kept []*yaml.Node
		for i := 0; i+1 < len(m.Content); i += 2 {
			if !isNull(m.Content[i+1]) {
				kept = append(kept, m.Content[i], m.Content[i+1])
			}
		}
		m.Content = kept
	}
	for s := range Sections {
		_, sec := entry(root, s)
		prune(sec)
	}
	if _, svc := entry(root, "service"); svc != nil {
		_, p := entry(svc, "pipelines")
		prune(p)
	}
}

// collectorKeys are the Collector config's own keys, top level and under
// service, singular and plural.
var collectorKeys = []string{"receivers", "processors", "exporters", "connectors", "extensions", "service", "pipelines", "telemetry",
	"receiver", "processor", "exporter", "connector", "extension", "services", "pipeline"}

// misspelt reports whether k is one of the Collector's own keys written
// wrong, such as services: for service:, a mistake for the validator to
// report rather than a sign of another format.
func misspelt(k string) bool {
	k = strings.ToLower(k)
	for _, c := range collectorKeys {
		if k == c || distance(k, c) <= 2 {
			return true
		}
	}
	return false
}

// distance is the Levenshtein distance between a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// complete fills in what a config needs to validate on its own.
func complete(root *yaml.Node) {
	defined := definedIDs(root)
	service := mapping(root, "service")
	pipelines := mapping(service, "pipelines")
	if len(pipelines.Content) == 0 {
		pipelines.Content = append(pipelines.Content, str("traces"), &yaml.Node{Kind: yaml.MappingNode})
	}
	needR, needE := false, false
	for i := 1; i < len(pipelines.Content); i += 2 {
		p := pipelines.Content[i]
		if p.Kind != yaml.MappingNode {
			*p = yaml.Node{Kind: yaml.MappingNode}
		}
		for _, list := range []string{"receivers", "processors", "exporters"} {
			kept := keep(seq(p, list), defined, allowed[list]...)
			if len(kept.Content) == 0 {
				switch list {
				case "receivers":
					kept.Content, needR = []*yaml.Node{str(Filler)}, true
				case "exporters":
					kept.Content, needE = []*yaml.Node{str(Filler)}, true
				}
			}
			set(p, list, kept)
		}
	}
	if _, ext := entry(service, "extensions"); ext != nil {
		set(service, "extensions", keep(ext, defined, "extensions"))
	}
	if needR {
		addFiller(root, "receivers")
	}
	if needE {
		addFiller(root, "exporters")
	}
}

// allowed are the sections a pipeline list may name components from.
var allowed = map[string][]string{
	"receivers":  {"receivers", "connectors"},
	"processors": {"processors"},
	"exporters":  {"exporters", "connectors"},
}

func definedIDs(root *yaml.Node) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for section := range Sections {
		out[section] = map[string]bool{}
		if _, v := entry(root, section); v != nil && v.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(v.Content); i += 2 {
				out[section][v.Content[i].Value] = true
			}
		}
	}
	return out
}

// keep returns the items of list (a sequence, or nothing) that are defined
// in one of the sections.
func keep(list *yaml.Node, defined map[string]map[string]bool, sections ...string) *yaml.Node {
	out := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	if list == nil || list.Kind != yaml.SequenceNode {
		return out
	}
	for _, it := range list.Content {
		for _, s := range sections {
			if defined[s][it.Value] {
				out.Content = append(out.Content, it)
				break
			}
		}
	}
	return out
}

func addFiller(root *yaml.Node, section string) {
	m := mapping(root, section)
	if k, _ := entry(m, Filler); k == nil {
		m.Content = append(m.Content, str(Filler), &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle})
	}
}

// Rename returns a copy of the config with each component whose type has a
// new name renamed, keeping the /name part, and whether anything changed.
func (c *Config) Rename(newType func(kind, typ string) string) (*Config, bool) {
	var root yaml.Node
	if b, err := yaml.Marshal(c.root); err != nil || yaml.Unmarshal(b, &root) != nil || len(root.Content) == 0 {
		return c, false
	}
	r := root.Content[0]
	defined := definedIDs(r)
	changed := false
	rename := func(n *yaml.Node, kind string) {
		t := TypeOf(n.Value)
		if t == "" {
			return
		}
		if nt := newType(kind, t); nt != "" {
			n.Value = nt + strings.TrimPrefix(n.Value, t)
			changed = true
		}
	}
	for section, kind := range Sections {
		if _, v := entry(r, section); v != nil && v.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(v.Content); i += 2 {
				rename(v.Content[i], kind)
			}
		}
	}
	service := mapping(r, "service")
	if _, ext := entry(service, "extensions"); ext != nil && ext.Kind == yaml.SequenceNode {
		for _, it := range ext.Content {
			rename(it, "extension")
		}
	}
	pipelines := mapping(service, "pipelines")
	for i := 1; i < len(pipelines.Content); i += 2 {
		for _, list := range []string{"receivers", "processors", "exporters"} {
			l := seq(pipelines.Content[i], list)
			if l == nil {
				continue
			}
			for _, it := range l.Content {
				kind := Sections[list]
				if list != "processors" && defined["connectors"][it.Value] {
					kind = "connector"
				}
				rename(it, kind)
			}
		}
	}
	return &Config{root: r, Commented: c.Commented}, changed
}

// String is the config as YAML.
func (c *Config) String() string {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(c.root); err != nil {
		return ""
	}
	_ = enc.Close()
	return b.String()
}

func sectionOf(kind string) string {
	for s, k := range Sections {
		if k == kind {
			return s
		}
	}
	return ""
}

func str(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

// entry returns the key and value nodes of key in mapping m.
func entry(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// mapping returns the mapping at key in m, adding it (or replacing an empty
// value) when needed.
func mapping(m *yaml.Node, key string) *yaml.Node {
	if _, v := entry(m, key); v != nil {
		if v.Kind != yaml.MappingNode {
			*v = yaml.Node{Kind: yaml.MappingNode}
		}
		return v
	}
	v := &yaml.Node{Kind: yaml.MappingNode}
	m.Content = append(m.Content, str(key), v)
	return v
}

func seq(m *yaml.Node, key string) *yaml.Node {
	_, v := entry(m, key)
	return v
}

func set(m *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, str(key), v)
}
