package check

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Release is a product's latest release and the oldest version examples
// should use (versions.latest), for rule version-outdated.
type Release struct {
	Name, Latest, Oldest string
	oldest               []int
	re                   *regexp.Regexp
}

var fullVersion = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

// NewRelease reads a product's latest release. oldest defaults to the first
// release of the latest's major version (2.0.0 for 2.23.0), or to the latest
// release itself for a 0.x product.
func NewRelease(name, latest, oldest string) (*Release, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("give the product's name, as it is written next to a version (such as jaeger in jaeger-2.23.0)")
	}
	lv, ok := numbers(latest)
	if !ok {
		return nil, fmt.Errorf("version %q is not a release such as 2.23.0", latest)
	}
	if oldest == "" {
		oldest = fmt.Sprintf("%d.0.0", lv[0])
		if lv[0] == 0 {
			oldest = strings.TrimPrefix(latest, "v")
		}
	}
	ov, ok := numbers(oldest)
	if !ok {
		return nil, fmt.Errorf("oldest %q is not a release such as 2.0.0", oldest)
	}
	// the name, then a separator or a release path, then x.y.z:
	// lumen-1.39.0, lumen:1.39.0, lumen v1.39.0, lumen/releases/tag/v1.39.0
	re := regexp.MustCompile(`(?i)(?:^|[^\w.-])` + regexp.QuoteMeta(name) + `(?:[-_:@ ]v?|/releases/(?:tag|download)/v?)(\d+\.\d+\.\d+)\b`)
	return &Release{Name: name, Latest: strings.TrimPrefix(latest, "v"), Oldest: oldest, oldest: ov, re: re}, nil
}

func numbers(v string) ([]int, bool) {
	m := fullVersion.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return nil, false
	}
	out := make([]int, 3)
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out, true
}

// older returns the first version of the product in text that is older than
// the oldest one examples should use, or "".
func (r *Release) older(text string) string {
	for _, m := range r.re.FindAllStringSubmatch(text, -1) {
		v, _ := numbers(m[1])
		for i := range v {
			if v[i] != r.oldest[i] {
				if v[i] < r.oldest[i] {
					return m[1]
				}
				break
			}
		}
	}
	return ""
}

// outdatedVersions reports examples that download or run a product release
// older than the oldest one examples should use: in code blocks, inline code
// and link targets. Pages of versions readers don't use now describe old
// releases, so they are not checked.
func (c *checker) outdatedVersions() {
	if len(c.opt.Releases) == 0 {
		return
	}
	for _, p := range c.s.Pages {
		if p.Err != "" || c.s.OldVersion(p) {
			continue
		}
		// one finding per file and release, on its first line, listing the
		// others: a page that uses an old release uses it on several lines
		type use struct {
			file, version string
			r             *Release
		}
		lines := map[use][]int{}
		var order []use
		seen := map[fileLine]bool{}
		report := func(file string, line int, text string) {
			for _, r := range c.opt.Releases {
				v := r.older(text)
				if v == "" || seen[fileLine{file, line}] {
					continue
				}
				seen[fileLine{file, line}] = true
				u := use{file, v, r}
				if lines[u] == nil {
					order = append(order, u)
				}
				lines[u] = append(lines[u], line)
			}
		}
		emit := func() {
			for _, u := range order {
				ls := lines[u]
				sort.Ints(ls)
				msg := fmt.Sprintf("%s %s is older than the oldest version examples should use (%s); the latest release is %s", u.r.Name, u.version, u.r.Oldest, u.r.Latest)
				if len(ls) > 1 {
					msg += fmt.Sprintf(" (also on %s %s)", plural(len(ls)-1, "line", "lines"), joinInts(ls[1:]))
				}
				c.e.Add("version-outdated", u.file, ls[0], 0, u.version, msg,
					"Update the example to a current release, or say why it needs this one.")
			}
		}
		for _, cb := range p.CodeBlocks {
			for i, l := range strings.Split(cb.Content, "\n") {
				report(srcFile(p, cb.From), cb.LineOf(i+1), l)
			}
		}
		for _, sp := range p.InlineCode {
			report(srcFile(p, sp.From), sp.Line, sp.Text)
		}
		for _, l := range p.Links {
			if !l.Nav && !l.Generated {
				f := fileOf(p)
				if l.From != "" {
					f = l.From
				}
				report(f, l.Line, l.Href)
			}
		}
		emit()
	}
}

// joinInts writes 3, 5 and 8.
func joinInts(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	if len(s) == 1 {
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}
