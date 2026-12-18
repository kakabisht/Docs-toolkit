package crawl

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// redirect is one server-side redirect rule, as Netlify (and Cloudflare
// Pages) read them: a source route with an optional trailing * (the splat)
// and :name segments, a destination that may use :splat and :name, and a
// status (301 when not given; 200 serves the destination at the source).
type redirect struct {
	from   []string // route segments, lowercase
	to     string
	status int
	source string // file the rule came from
}

// redirectTo applies the first rule that matches route (a RouteKey) and
// returns where it leads.
func (s *Site) redirectTo(route string) (to string, status int, ok bool) {
	segs := routeSegments(route)
	for _, r := range s.redirects {
		vars, ok := matchSegments(r.from, segs)
		if !ok {
			continue
		}
		to := r.to
		if v, ok := vars["splat"]; ok {
			to = strings.ReplaceAll(to, ":splat", v)
		}
		for k, v := range vars {
			if k != "splat" {
				to = strings.ReplaceAll(to, ":"+k, v)
			}
		}
		if u, err := urlPathOnSite(s, to); err == nil {
			to = u
		}
		return to, r.status, true
	}
	return "", 0, false
}

// urlPathOnSite turns an absolute URL on the docs site into its path, so a
// rule that redirects to https://docs.example.com/new resolves to /new.
func urlPathOnSite(s *Site, to string) (string, error) {
	if !strings.HasPrefix(to, "http://") && !strings.HasPrefix(to, "https://") {
		return to, nil
	}
	if s.Base == nil {
		return to, nil
	}
	if i := strings.Index(to, "://"); i >= 0 {
		rest := to[i+3:]
		host, p, _ := strings.Cut(rest, "/")
		if strings.EqualFold(stripWWW(host), stripWWW(s.Base.Host)) {
			return "/" + p, nil
		}
	}
	return to, nil
}

func routeSegments(route string) []string {
	var out []string
	for _, p := range strings.Split(strings.ToLower(route), "/") {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// matchSegments matches route segments against a rule's from segments.
func matchSegments(pat, route []string) (map[string]string, bool) {
	vars := map[string]string{}
	for i, seg := range pat {
		if seg == "*" {
			if i < len(route) {
				vars["splat"] = strings.Join(route[i:], "/")
			} else {
				vars["splat"] = ""
			}
			return vars, true
		}
		if i >= len(route) {
			return nil, false
		}
		if strings.HasPrefix(seg, ":") {
			vars[seg[1:]] = route[i]
			continue
		}
		if seg != route[i] {
			return nil, false
		}
	}
	return vars, len(pat) == len(route)
}

// newRedirect builds a rule; from must be a site path (rules for other hosts
// are dropped). to may carry a status after a space ("/new 302").
func newRedirect(from, to string, status int, source string) (redirect, bool) {
	from = strings.TrimSpace(from)
	if i := strings.IndexAny(from, "?#"); i >= 0 {
		from = from[:i]
	}
	if !strings.HasPrefix(from, "/") {
		return redirect{}, false
	}
	f := strings.Fields(to)
	if len(f) == 0 {
		return redirect{}, false
	}
	to = f[0]
	if status == 0 && len(f) > 1 {
		status, _ = strconv.Atoi(strings.TrimSuffix(f[1], "!"))
	}
	if status == 0 {
		status = 301
	}
	return redirect{from: routeSegments(from), to: to, status: status, source: source}, true
}

// loadRedirects reads the rules of the links.redirects setting first, then
// Netlify's _redirects files (from the static folders, the content root and
// the repository root), netlify.toml and the redirects front matter key,
// which sites such as opentelemetry.io turn into _redirects at build time: a
// list of {from, to}, relative to the page.
func (s *Site) loadRedirects(configured []string) {
	if len(configured) > 0 {
		s.readRedirectsFile([]byte(strings.Join(configured, "\n")), "links.redirects")
	}
	seen := map[string]bool{}
	for _, d := range append(append([]string{"."}, s.Static...), s.Content) {
		rel := path.Join(d, "_redirects")
		if seen[rel] {
			continue
		}
		seen[rel] = true
		if b, err := os.ReadFile(filepath.Join(s.Root, filepath.FromSlash(rel))); err == nil {
			s.readRedirectsFile(b, rel)
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.Root, "netlify.toml")); err == nil {
		var conf struct {
			Redirects []struct {
				From   string `toml:"from"`
				To     string `toml:"to"`
				Status int    `toml:"status"`
			} `toml:"redirects"`
		}
		if _, err := toml.Decode(string(b), &conf); err == nil {
			for _, r := range conf.Redirects {
				if rd, ok := newRedirect(r.From, r.To, r.Status, "netlify.toml"); ok {
					s.redirects = append(s.redirects, rd)
				}
			}
		}
	}
	for _, p := range s.Pages {
		list, _ := p.FrontMatter["redirects"].([]any)
		for _, x := range list {
			m, ok := x.(map[string]any)
			if !ok {
				continue
			}
			from, _ := m["from"].(string)
			to, _ := m["to"].(string)
			if from == "" || to == "" {
				continue
			}
			// relative to the page's URL, as the generated rules are
			base := strings.TrimSuffix(p.Key, "/") + "/"
			if !strings.HasPrefix(from, "/") {
				from = base + from
			}
			if !strings.HasPrefix(to, "/") && !strings.Contains(to, "://") {
				to = base + to
			}
			if rd, ok := newRedirect(from, to, 0, p.RepoPath+" (redirects)"); ok {
				s.redirects = append(s.redirects, rd)
			}
		}
	}
	if n := len(s.redirects); n > 0 {
		files := map[string]bool{}
		var names []string
		for _, r := range s.redirects {
			name := r.source
			if strings.HasSuffix(name, " (redirects)") {
				name = "front matter redirects"
			}
			if !files[name] {
				files[name] = true
				names = append(names, name)
			}
		}
		s.Notes = append(s.Notes, fmt.Sprintf("read %d redirect rules (%s): links to them count as redirects, not broken links", n, strings.Join(names, ", ")))
	}
}

func (s *Site) readRedirectsFile(b []byte, source string) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.Contains(line, "{{") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		status := 0
		if len(f) > 2 {
			status, _ = strconv.Atoi(strings.TrimSuffix(f[2], "!"))
		}
		if rd, ok := newRedirect(f[0], f[1], status, source); ok {
			s.redirects = append(s.redirects, rd)
		}
	}
}
