package check

import (
	"net/url"
	"path"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// githubRaw maps a GitHub repository page to the raw Markdown its anchors
// come from. GitHub adds heading ids to these pages in the browser, so the
// HTML a link checker gets has none. gh is true for every repository page
// (the repository home, /blob/ and /tree/); raw is "" when the file is not
// Markdown, whose anchors (line numbers) can't be checked.
func githubRaw(u string) (raw string, gh bool) {
	pu, err := url.Parse(u)
	if err != nil || !strings.EqualFold(strings.TrimPrefix(pu.Host, "www."), "github.com") {
		return "", false
	}
	segs := strings.Split(strings.Trim(pu.Path, "/"), "/")
	if len(segs) < 2 || segs[0] == "" || segs[1] == "" {
		return "", false
	}
	base := "https://raw.githubusercontent.com/" + segs[0] + "/" + segs[1] + "/"
	switch {
	case len(segs) == 2:
		return base + "HEAD/README.md", true
	case len(segs) >= 4 && segs[2] == "blob":
		file := strings.Join(segs[3:], "/") // ref, then the path
		switch strings.ToLower(path.Ext(file)) {
		case ".md", ".markdown", ".mdx":
			return base + file, true
		}
		return "", true
	case len(segs) >= 4 && segs[2] == "tree":
		return base + strings.Join(segs[3:], "/") + "/README.md", true
	}
	return "", false
}

// githubAnchors are the anchors GitHub gives a rendered Markdown file: its
// heading slugs and explicit ids, with and without the user-content- prefix
// GitHub adds to them.
func githubAnchors(md []byte) map[string]bool {
	anchors := map[string]bool{}
	for a := range parse.MarkdownWith(md, parse.Options{AnchorStyle: parse.StyleGitHub}).Anchors {
		for _, v := range []string{a, strings.ToLower(a)} {
			anchors[v] = true
			anchors["user-content-"+v] = true
		}
	}
	return anchors
}
