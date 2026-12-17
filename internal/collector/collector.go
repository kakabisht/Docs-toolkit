// Package collector recognises OpenTelemetry Collector configuration in YAML
// examples: the components a config defines under receivers, processors,
// exporters, connectors and extensions, and the references to them in
// service.pipelines and service.extensions.
//
// A key's position decides what it is. "otlp" directly under exporters is
// the otlp exporter; "otlp" under exporters.loadbalancing.protocol is a
// setting of the load-balancing exporter, and is not a component.
package collector

import (
	"regexp"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/yamlkeys"
)

// Sections maps a config section to the kind of component it holds.
var Sections = map[string]string{
	"receivers":  "receiver",
	"processors": "processor",
	"exporters":  "exporter",
	"connectors": "connector",
	"extensions": "extension",
}

// Kinds lists the component kinds in a fixed order.
var Kinds = []string{"receiver", "processor", "exporter", "connector", "extension"}

// Uses of a component.
const (
	Defined  = "defined"  // a key under a component section
	Pipeline = "pipeline" // an item of a service.pipelines or service.extensions list
	Listed   = "listed"   // a "- name: <type>" entry under a section, as otelcol components prints
	Bare     = "bare"     // a top-level key of a snippet with no section, kind unknown
)

// Ref is one component in a config.
type Ref struct {
	Kind      string // receiver, processor, exporter, connector, extension; "" for Bare
	ID        string // as written: type or type/name
	Type      string // the part before "/"
	Line      int    // 1-based, within the snippet
	Use       string // Defined, Pipeline or Bare
	Commented bool
}

var idRe = regexp.MustCompile(`^([a-z][a-z0-9_]*)(?:/[^\s/]*)?$`)

// TypeOf returns the component type of a component ID (type or type/name),
// or "" when id is not one.
func TypeOf(id string) string {
	if m := idRe.FindStringSubmatch(id); m != nil {
		return m[1]
	}
	return ""
}

// Refs returns the components in a snippet. A component section counts at
// the snippet root, under a "config" key (Helm values, operator resources),
// or next to another section or a service key.
func Refs(s yamlkeys.Snippet) []Ref {
	siblings := map[string]map[string]bool{} // parent path -> its keys
	for _, k := range s.Keys {
		parent := strings.Join(k.Path[:len(k.Path)-1], "\x00")
		if siblings[parent] == nil {
			siblings[parent] = map[string]bool{}
		}
		siblings[parent][k.Path[len(k.Path)-1]] = true
	}
	isSection := func(path []string) bool {
		// path ends in a section name
		if len(path) == 0 || Sections[path[len(path)-1]] == "" {
			return false
		}
		parent := path[:len(path)-1]
		if len(parent) == 0 || parent[len(parent)-1] == "config" {
			return true
		}
		if in(parent, "service") {
			return false
		}
		for k := range siblings[strings.Join(parent, "\x00")] {
			if k != path[len(path)-1] && (Sections[k] != "" || k == "service") {
				return true
			}
		}
		return false
	}
	var refs []Ref
	defined := map[string]string{} // type -> kind, for connectors used in pipelines
	sectionSeen := false
	for _, k := range s.Keys {
		if len(k.Path) >= 1 && isSection(k.Path) {
			sectionSeen = true
		}
		if len(k.Path) < 2 || !isSection(k.Path[:len(k.Path)-1]) {
			continue
		}
		id, use := k.Path[len(k.Path)-1], Defined
		if k.InList {
			// otelcol components lists each component as "- name: <type>",
			// with its other details beside the name
			if id != "name" {
				continue
			}
			id, use = k.Value, Listed
		}
		t := TypeOf(id)
		if t == "" {
			continue
		}
		kind := Sections[k.Path[len(k.Path)-2]]
		refs = append(refs, Ref{Kind: kind, ID: id, Type: t, Line: k.Line, Use: use, Commented: k.Commented})
		if kind == "connector" {
			defined[t] = kind
		}
	}
	for _, it := range s.Items {
		kind := pipelineKind(it.Path)
		if kind == "" {
			continue
		}
		t := TypeOf(it.Value)
		if t == "" {
			continue
		}
		if defined[t] == "connector" && (kind == "receiver" || kind == "exporter") {
			kind = "connector"
		}
		refs = append(refs, Ref{Kind: kind, ID: it.Value, Type: t, Line: it.Line, Use: Pipeline, Commented: it.Commented})
	}
	if !sectionSeen && len(refs) == 0 {
		// a bare snippet such as "k8sattributes:\n  auth_type: ..." shows one
		// component's settings without its section: the kind is unknown
		for _, k := range s.Keys {
			if len(k.Path) == 1 {
				if t := TypeOf(k.Path[0]); t != "" {
					refs = append(refs, Ref{ID: k.Path[0], Type: t, Line: k.Line, Use: Bare, Commented: k.Commented})
				}
			}
		}
	}
	return refs
}

// pipelineKind is the kind of component a list at path references: the
// lists of service.pipelines.<pipeline> and service.extensions.
func pipelineKind(path []string) string {
	n := len(path)
	if n >= 4 && path[n-4] == "service" && path[n-3] == "pipelines" {
		switch path[n-1] {
		case "receivers", "processors", "exporters":
			return Sections[path[n-1]]
		}
	}
	if n >= 2 && path[n-2] == "service" && path[n-1] == "extensions" {
		return "extension"
	}
	return ""
}

func in(path []string, k string) bool {
	for _, p := range path {
		if p == k {
			return true
		}
	}
	return false
}
