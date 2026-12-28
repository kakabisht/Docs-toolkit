package finding

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
)

// Baseline is a record of the findings a project already has, so a run can
// tell new ones apart. An entry has no line number: a finding stays known
// when text above it moves.
type Baseline struct {
	Version int             `json:"docsbot_baseline"`
	Entries []BaselineEntry `json:"findings"`
}

// BaselineEntry is one known finding: its rule and file, and the link target
// or, for a finding that isn't about a link, the line's text.
type BaselineEntry struct {
	Rule    string `json:"rule"`
	File    string `json:"file,omitempty"`
	Target  string `json:"target,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
	Count   int    `json:"count"` // how many findings are the same but for their line
}

const baselineVersion = 1

func entryOf(f Finding) BaselineEntry {
	e := BaselineEntry{Rule: f.Rule, File: f.File, Target: f.Target}
	if e.Target == "" {
		e.Excerpt = f.Excerpt
	}
	return e
}

// NewBaseline records fs. Findings out of scope, or waiting for a
// maintainer's decision, are left out: they are already kept apart.
func NewBaseline(fs []Finding) *Baseline {
	counts := map[BaselineEntry]int{}
	for _, f := range fs {
		if f.Scope == "" {
			counts[entryOf(f)]++
		}
	}
	b := &Baseline{Version: baselineVersion, Entries: []BaselineEntry{}}
	for e, n := range counts {
		e.Count = n
		b.Entries = append(b.Entries, e)
	}
	sort.Slice(b.Entries, func(i, j int) bool {
		x, y := b.Entries[i], b.Entries[j]
		if x.File != y.File {
			return x.File < y.File
		}
		if x.Rule != y.Rule {
			return x.Rule < y.Rule
		}
		if x.Target != y.Target {
			return x.Target < y.Target
		}
		return x.Excerpt < y.Excerpt
	})
	return b
}

// Total is how many findings the baseline records.
func (b *Baseline) Total() int {
	n := 0
	for _, e := range b.Entries {
		n += e.Count
	}
	return n
}

// Split separates the findings that aren't in the baseline from those that
// are, and returns the entries that match nothing. When there are more
// findings like an entry than it counts, the ones furthest down are new.
func (b *Baseline) Split(all []Finding) (fresh, known []Finding, missing []BaselineEntry) {
	left := map[BaselineEntry]int{}
	for _, e := range b.Entries {
		n := e.Count
		e.Count = 0
		left[e] += n
	}
	matched := map[BaselineEntry]bool{}
	for _, f := range all {
		e := entryOf(f)
		if f.Scope == "" && left[e] > 0 {
			left[e]--
			matched[e] = true
			known = append(known, f)
			continue
		}
		fresh = append(fresh, f)
	}
	for _, e := range b.Entries {
		k := e
		k.Count = 0
		if !matched[k] {
			missing = append(missing, e)
		}
	}
	return fresh, known, missing
}

// LoadBaseline reads a baseline file.
func LoadBaseline(path string) (*Baseline, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("baseline %s doesn't exist: write it with --write-baseline %s", path, path)
	}
	if err != nil {
		return nil, fmt.Errorf("baseline: %w", err)
	}
	var b Baseline
	if err := json.Unmarshal(raw, &b); err != nil || b.Version == 0 {
		return nil, fmt.Errorf("%s isn't a docsbot baseline: write one with --write-baseline", path)
	}
	if b.Version != baselineVersion {
		return nil, fmt.Errorf("baseline %s has version %d, and this docsbot reads version %d: write it again with --write-baseline", path, b.Version, baselineVersion)
	}
	return &b, nil
}

// Write saves the baseline. It replaces an older baseline, and refuses to
// replace any other file.
func (b *Baseline) Write(path string) error {
	if raw, err := os.ReadFile(path); err == nil {
		var old Baseline
		if json.Unmarshal(raw, &old) != nil || old.Version == 0 {
			return fmt.Errorf("--write-baseline: %s exists and isn't a docsbot baseline; choose another file", path)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("--write-baseline: %w", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(b); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
