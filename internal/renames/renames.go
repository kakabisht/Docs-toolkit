// Package renames holds a map of component names that changed: old and new
// names per component kind, such as the OpenTelemetry Collector's otlp
// exporter, now otlp_grpc. The map is a YAML file, written by hand or built
// from the components' metadata.yaml files (their type and deprecated_type
// fields), so `check` can report old names in config examples and prose.
package renames

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Map is the rename map.
type Map struct {
	// Renames maps a kind (receiver, processor, exporter, connector,
	// extension) to old name -> new name.
	Renames map[string]map[string]string `yaml:"renames"`
	// Types are the current component types by kind. Optional: they mark an
	// old name that is still another kind's current name (the otlp receiver
	// kept its name when the otlp exporter became otlp_grpc), so prose that
	// names it is ambiguous and is not reported.
	Types map[string][]string `yaml:"types,omitempty"`
	// Source says where the map came from.
	Source string `yaml:"source,omitempty"`

	current kinds // kind -> current types
}

// Load reads a rename map.
func Load(path string) (*Map, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Map
	if err := yaml.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(m.Renames) == 0 {
		return nil, fmt.Errorf("%s: no renames (want renames: {exporter: {old: new}})", path)
	}
	m.index()
	return &m, nil
}

func (m *Map) index() {
	m.current = kinds{}
	for kind, ts := range m.Types {
		for _, t := range ts {
			m.current.add(kind, t)
		}
	}
	for kind, rs := range m.Renames {
		for _, n := range rs {
			m.current.add(kind, n)
		}
	}
}

type kinds map[string]map[string]bool

func (k kinds) add(kind, t string) {
	if k[kind] == nil {
		k[kind] = map[string]bool{}
	}
	k[kind][t] = true
}

// New returns the new name of an old component type of kind, or "".
func (m *Map) New(kind, old string) string {
	if m == nil {
		return ""
	}
	return m.Renames[kind][old]
}

// Kinds returns the kinds in which old is an old name, sorted.
func (m *Map) Kinds(old string) []string {
	var out []string
	for kind, rs := range m.Renames {
		if _, ok := rs[old]; ok {
			out = append(out, kind)
		}
	}
	sort.Strings(out)
	return out
}

// Current reports whether t is a current type of kind, as far as the map
// knows.
func (m *Map) Current(kind, t string) bool {
	return m != nil && m.current[kind][t]
}

// Build reads every metadata.yaml under dirs and returns the renames their
// deprecated_type fields record, with the current type of every component.
// Nothing is fetched: point it at local clones of the component
// repositories.
func Build(dirs ...string) (*Map, int, error) {
	m := &Map{Renames: map[string]map[string]string{}, Types: map[string][]string{}}
	files := 0
	seen := kinds{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", "node_modules", "vendor", "testdata":
					return filepath.SkipDir
				}
				return nil
			}
			if d.Name() != "metadata.yaml" {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var md struct {
				Type           string `yaml:"type"`
				DeprecatedType any    `yaml:"deprecated_type"`
				Status         struct {
					Class string `yaml:"class"`
				} `yaml:"status"`
			}
			if yaml.Unmarshal(b, &md) != nil || md.Type == "" {
				return nil
			}
			kind := md.Status.Class
			switch kind {
			case "receiver", "processor", "exporter", "connector", "extension":
			default:
				return nil // pkg, cmd, scraper, ...
			}
			files++
			if !seen[kind][md.Type] {
				seen.add(kind, md.Type)
				m.Types[kind] = append(m.Types[kind], md.Type)
			}
			for _, old := range strings_(md.DeprecatedType) {
				if old == "" || old == md.Type {
					continue
				}
				if m.Renames[kind] == nil {
					m.Renames[kind] = map[string]string{}
				}
				m.Renames[kind][old] = md.Type
			}
			return nil
		})
		if err != nil {
			return nil, files, err
		}
	}
	for k := range m.Types {
		sort.Strings(m.Types[k])
	}
	m.Source = "metadata.yaml type and deprecated_type fields under " + strings.Join(dirs, ", ")
	m.index()
	return m, files, nil
}

func strings_(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{strings.TrimSpace(x)}
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

// Count returns the number of renames.
func (m *Map) Count() int {
	n := 0
	for _, rs := range m.Renames {
		n += len(rs)
	}
	return n
}

// Marshal writes the map as YAML, in a fixed order.
func (m *Map) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("# Component renames: old name -> new name, by kind. Used by `docsbot check`\n")
	buf.WriteString("# (rule deprecated-name). Built by `docsbot renames build`, or written by hand.\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), enc.Close()
}
