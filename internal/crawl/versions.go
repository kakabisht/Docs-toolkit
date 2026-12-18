package crawl

import (
	"sort"
	"strconv"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// Versions says where a site keeps a copy of its docs for each version, and
// which versions readers use now (the versions setting). A version is a
// folder that matches one of Folders; its name is the folder's name.
type Versions struct {
	Folders []string        // globs of version folders, relative to the content root: docs/v2/*
	Current map[string]bool // names of the versions readers use now; none means every version
}

// NewVersions builds the versions setting, or returns nil when no folders
// are given.
func NewVersions(folders, current []string) *Versions {
	if len(folders) == 0 {
		return nil
	}
	v := &Versions{Folders: folders, Current: map[string]bool{}}
	for _, c := range current {
		v.Current[c] = true
	}
	return v
}

// Version is the version of the docs a page belongs to.
type Version struct {
	Name    string // the version folder's name: 2.23, _dev
	Folder  string // the folder, relative to the content root: docs/v2/2.23
	Within  string // the page's path inside the folder: storage/kafka.md
	Current bool   // a version readers use now
}

// Of returns the version a page belongs to, given its path relative to the
// content root. A page directly above the version folders belongs to none.
func (v *Versions) Of(rel string) (Version, bool) {
	if v == nil || rel == "" {
		return Version{}, false
	}
	segs := strings.Split(rel, "/")
	for _, g := range v.Folders {
		gs := strings.Split(strings.Trim(g, "/"), "/")
		n := len(gs)
		if len(segs) <= n || !matchSegs(gs, segs[:n]) {
			continue
		}
		name := segs[n-1]
		return Version{Name: name, Folder: strings.Join(segs[:n], "/"), Within: strings.Join(segs[n:], "/"),
			Current: len(v.Current) == 0 || v.Current[name]}, true
	}
	return Version{}, false
}

// VersionOf returns the version page p belongs to, when the site has a
// versions setting.
func (s *Site) VersionOf(p *model.Page) (Version, bool) {
	if s.Versions == nil || p == nil {
		return Version{}, false
	}
	return s.Versions.Of(p.Path)
}

// OldVersion reports whether p belongs to a version readers don't use now.
func (s *Site) OldVersion(p *model.Page) bool {
	v, ok := s.VersionOf(p)
	return ok && !v.Current
}

// SortVersions orders version names newest first: numbers by value (2.23
// before 2.9), names that are not numbers (_dev, next) before them.
func SortVersions(names []string) {
	sort.SliceStable(names, func(i, j int) bool {
		a, aok := versionNumbers(names[i])
		b, bok := versionNumbers(names[j])
		if aok != bok {
			return !aok
		}
		if !aok {
			return names[i] < names[j]
		}
		for k := 0; k < len(a) || k < len(b); k++ {
			var x, y int
			if k < len(a) {
				x = a[k]
			}
			if k < len(b) {
				y = b[k]
			}
			if x != y {
				return x > y
			}
		}
		return names[i] < names[j]
	})
}

// versionNumbers reads "v2.23.1" or "2.x" as its numbers.
func versionNumbers(name string) ([]int, bool) {
	name = strings.TrimPrefix(strings.ToLower(name), "v")
	var out []int
	for _, part := range strings.Split(name, ".") {
		if part == "x" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, len(out) > 0
}

// versionNote says what the versions setting does on this run.
func (s *Site) versionNote() string {
	if s.Versions == nil {
		return ""
	}
	names := map[string]bool{}
	for _, p := range s.Pages {
		if v, ok := s.VersionOf(p); ok {
			names[v.Name] = true
		}
	}
	var current, old []string
	for n := range names {
		if s.Versions.Current[n] || len(s.Versions.Current) == 0 {
			current = append(current, n)
		} else {
			old = append(old, n)
		}
	}
	SortVersions(current)
	SortVersions(old)
	var missing []string
	for c := range s.Versions.Current {
		if !names[c] {
			missing = append(missing, c)
		}
	}
	sort.Strings(missing)
	note := "versions: " + strconv.Itoa(len(names)) + " version folders"
	if len(current) > 0 {
		note += "; current: " + strings.Join(current, ", ")
	}
	if len(old) > 0 {
		note += "; findings on the other " + strconv.Itoa(len(old)) + " are info, a problem repeated across versions is reported once, and audit and graph leave those versions out"
	}
	if len(missing) > 0 {
		note += "; versions.current names " + strings.Join(missing, ", ") + ", which no version folder has"
	}
	return note
}
