package check

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// repoDocs checks the files at the repository root that describe the
// repository, such as CONTRIBUTING.md and AGENTS.md (check.repo_docs), on a
// run of the whole repository. They are read as GitHub shows them: links
// resolve from the file's folder, or from the repository root when they
// start with /, and a link to a folder is fine. Paths they name in inline
// code must exist (rule path-missing). A file that is also a page of the
// site is checked as a page instead. Their external links aren't fetched:
// that would send requests from every run that didn't before.
func (c *checker) repoDocs() {
	if c.s.Mode != crawl.Local || c.s.Only != "" || len(c.opt.RepoDocs) == 0 {
		return
	}
	pages := map[string]bool{}
	for _, p := range c.s.Pages {
		pages[p.RepoPath] = true
	}
	for _, name := range c.opt.RepoDocs {
		actual, ok := c.s.FileExists(name)
		if !ok || pages[actual] {
			continue
		}
		b, err := os.ReadFile(filepath.Join(c.s.Root, filepath.FromSlash(actual)))
		if err != nil {
			continue
		}
		p := parse.Markdown(b) // GitHub's heading ids
		p.RepoPath, p.Key = actual, "/"
		linked := map[fileLine]bool{} // a link whose text is its path is reported as a link
		for _, l := range p.Links {
			c.repoLink(p, l)
			linked[fileLine{strings.Trim(strings.TrimSpace(l.Text), "`"), l.Line}] = true
		}
		for _, sp := range p.InlineCode {
			if !linked[fileLine{strings.TrimSpace(sp.Text), sp.Line}] {
				c.repoPath(p, sp)
			}
		}
	}
}

// repoLink checks a link in a repository file.
func (c *checker) repoLink(p *model.Page, l model.Link) {
	file := p.RepoPath
	href := strings.TrimSpace(l.Href)
	if href == "" || c.ignoredHref(href) {
		return
	}
	u, err := url.Parse(href)
	if err != nil {
		c.e.Add("link-malformed", file, l.Line, l.Column, href, fmt.Sprintf("%s is not a valid URL: %s", href, shortErr(err.Error())), "Fix the typo; a stray backslash or space is the usual cause.")
		return
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		// a link to the docs site itself (base_url) is checked against the
		// repository; other external links aren't fetched
		if t := c.s.Resolve(p, href); t.Kind != crawl.KindExternal && !t.Exists {
			c.e.Add("link-missing-file", file, l.Line, l.Column, href, "Links to a page or file that does not exist: "+href, c.suggestPage(t))
		}
		return
	case "":
	default:
		return // mailto:, tel:
	}
	if u.Path == "" {
		if u.Fragment != "" && !hasAnchor(p.Anchors, u.Fragment) {
			c.e.Add("link-missing-anchor", file, l.Line, l.Column, href, fmt.Sprintf("No heading or element with id %q on this page", u.Fragment), suggestAnchor(p.Anchors, u.Fragment))
		}
		return
	}
	target := path.Clean(path.Join(path.Dir(file), u.Path))
	if strings.HasPrefix(u.Path, "/") {
		target = path.Clean(strings.TrimPrefix(u.Path, "/"))
	}
	if target == ".." || strings.HasPrefix(target, "../") {
		return // outside the repository
	}
	if target == "." || c.inRepo(target) {
		return
	}
	rule, what := "link-missing-file", "a file or folder"
	if l.Image {
		rule, what = "image-missing", "an image"
	}
	c.e.Add(rule, file, l.Line, l.Column, href, fmt.Sprintf("Links to %s that does not exist in the repository: %s", what, href), c.movedTo(target))
}

// repoPathText is inline code that reads as a path in the repository:
// folders separated by /, with no spaces, options, URLs or placeholders.
var repoPathText = regexp.MustCompile(`^(?:\./)?[\w.-]+(?:/[\w.-]+)+/?$`)

// repoPath reports inline code in a repository file that names a path in
// the repository that doesn't exist. Only paths whose first folder exists in
// the repository are checked, so a path on the reader's machine
// (config/lumen.yaml) or in another project isn't reported.
func (c *checker) repoPath(p *model.Page, sp model.Span) {
	t := strings.TrimSpace(sp.Text)
	if !repoPathText.MatchString(t) {
		return
	}
	t = strings.TrimSuffix(strings.TrimPrefix(t, "./"), "/")
	for _, seg := range strings.Split(t, "/") {
		if seg == "." || seg == ".." {
			return // relative to a folder the text names, not the root
		}
	}
	first, _, _ := strings.Cut(t, "/")
	if !c.inRepo(first) || c.inRepo(t) {
		return
	}
	c.e.Add("path-missing", p.RepoPath, sp.Line, 0, t, fmt.Sprintf("Names %s, which does not exist in the repository", t), c.movedTo(t))
}

// inRepo reports whether rel, relative to the repository root, is a file or
// folder of the repository. Folders docsbot doesn't read, such as build
// output and folders named site, are looked up on disk.
func (c *checker) inRepo(rel string) bool {
	if _, ok := c.s.FileExists(rel); ok {
		return true
	}
	if _, ok := c.s.DirExists(rel); ok {
		return true
	}
	_, err := os.Stat(filepath.Join(c.s.Root, filepath.FromSlash(rel)))
	return err == nil
}

// movedTo suggests where a missing repository path went: the one file with
// the same name, if there is one.
func (c *checker) movedTo(target string) string {
	if base := path.Base(target); strings.Contains(base, ".") {
		if same := c.s.FilesNamed(base); len(same) == 1 {
			return "Did you mean " + same[0] + "?"
		}
	}
	return "Update the path to where the file or folder is now, or remove it."
}
