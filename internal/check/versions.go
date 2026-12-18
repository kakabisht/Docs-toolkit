package check

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
)

// versioned applies the versions setting. A site that keeps a copy of its
// docs per version repeats each problem in every copy, so:
//   - a problem found in several versions is reported once, in the newest
//     current version (or the newest version, if none is current), with
//     the others listed, so the fix can be made in each copy;
//   - findings on old versions are info and out of scope, so they are
//     listed apart and don't fail the run.
//
// Findings are the same problem when they have the same rule, page within
// the version folder, target and message, once the version's folder and name
// are taken out. Line numbers may differ between versions.
func (c *checker) versioned(fs []finding.Finding) []finding.Finding {
	if c.s.Versions == nil {
		return fs
	}
	vers := map[string]crawl.Version{}
	for _, p := range c.s.Pages {
		if v, ok := c.s.VersionOf(p); ok {
			vers[fileOf(p)] = v
		}
	}
	if len(vers) == 0 {
		return fs
	}
	type key struct{ rule, within, target, msg string }
	groups := map[key][]int{}
	var order []key
	for i, f := range fs {
		v, ok := vers[f.File]
		if !ok {
			continue
		}
		k := key{f.Rule, v.Within, c.withoutVersion(f.Target, v), c.withoutVersion(f.Message, v)}
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], i)
	}
	drop := map[int]bool{}
	for _, k := range order {
		// the versions the problem is in, newest first, current ones apart
		in := map[string][]int{}
		var cur, old []string
		for _, i := range groups[k] {
			v := vers[fs[i].File]
			if _, ok := in[v.Name]; !ok {
				if v.Current {
					cur = append(cur, v.Name)
				} else {
					old = append(old, v.Name)
				}
			}
			in[v.Name] = append(in[v.Name], i)
		}
		if len(in) < 2 {
			continue
		}
		crawl.SortVersions(cur)
		crawl.SortVersions(old)
		var keep string
		var note string
		if len(cur) > 0 {
			keep = cur[0]
			var parts []string
			if len(cur) > 1 {
				parts = append(parts, listSome(cur[1:], 5))
			}
			if len(old) > 0 {
				parts = append(parts, fmt.Sprintf("%d %s: %s", len(old), plural(len(old), "version that isn't current", "versions that aren't current"), listSome(old, 5)))
			}
			note = " (also in " + strings.Join(parts, ", and in ") + ")"
		} else {
			keep = old[0]
			note = fmt.Sprintf(" (also in %d older %s: %s)", len(old)-1, plural(len(old)-1, "version", "versions"), listSome(old[1:], 5))
		}
		for n, is := range in {
			for _, i := range is {
				if n == keep {
					fs[i].Message += note
				} else {
					drop[i] = true
				}
			}
		}
	}
	out := fs[:0]
	for i, f := range fs {
		if drop[i] {
			continue
		}
		if v, ok := vers[f.File]; ok && !v.Current && f.Scope == "" {
			f.Severity, f.Scope = finding.Info, finding.ScopeOut
			f.Message += fmt.Sprintf(" (version %s, which isn't in versions.current)", v.Name)
		}
		out = append(out, f)
	}
	return out
}

// withoutVersion takes a version's folder and name out of a finding's text,
// so the same problem reads the same in every version.
func (c *checker) withoutVersion(s string, v crawl.Version) string {
	if s == "" {
		return s
	}
	s = strings.ReplaceAll(s, path.Join(c.s.Content, v.Folder)+"/", "{version}/")
	s = strings.ReplaceAll(s, v.Folder+"/", "{version}/")
	re := regexp.MustCompile(`(^|[^\w.-])` + regexp.QuoteMeta(v.Name) + `($|[^\w-])`)
	return re.ReplaceAllString(s, "${1}{version}${2}")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
