// Package remote fetches what a site's build reads from elsewhere, when the
// configuration asks for it: a folder of another repository at a ref (a
// mount with repo), and the versions a site's sitemap lists
// (versions.published with sitemap). Results are cached for a TTL, and an
// offline run uses only the cache.
package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// Options say where results are cached and when to fetch.
type Options struct {
	CacheDir string
	TTL      time.Duration // a cached result younger than this is used
	Refresh  bool          // fetch even when the cache is fresh (--no-cache)
	Offline  bool          // never fetch: the cache, or an error
	Client   *fetch.Client // for sitemaps
}

// Source is a folder of a git repository at a ref.
type Source struct {
	Repo string // https://, ssh://, git@host:owner/repo or file:// URL
	Ref  string // branch, tag or commit id
	Path string // folder in the repository; "" or "." for all of it
}

// Label names the source in findings: host/owner/repo@ref/path.
func (s Source) Label() string {
	name := s.Repo
	if u, err := url.Parse(s.Repo); err == nil && u.Host != "" {
		name = u.Host + u.Path
	} else if at := strings.Index(s.Repo, "@"); at >= 0 && strings.Contains(s.Repo, ":") {
		name = strings.Replace(s.Repo[at+1:], ":", "/", 1) // git@github.com:owner/repo
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, "/"), ".git")
	return path.Join(name+"@"+s.Ref, cleanPath(s.Path))
}

// Result is a fetched or cached folder.
type Result struct {
	Dir     string // the folder on disk
	Commit  string
	Fetched bool      // fetched on this run, not taken from the cache
	At      time.Time // when it was fetched
}

var (
	repoURL = regexp.MustCompile(`^(https?://|ssh://|file://)[^\s]+$|^[\w.-]+@[\w.-]+:[\w./~-]+$`)
	refName = regexp.MustCompile(`^[\w][\w./+-]*$`)
)

func cleanPath(p string) string {
	p = path.Clean(strings.Trim(filepath.ToSlash(p), "/"))
	if p == "" {
		return "."
	}
	return p
}

func (s Source) validate() error {
	if !repoURL.MatchString(s.Repo) || strings.HasPrefix(s.Repo, "-") {
		return fmt.Errorf("repo %q: give an https://, ssh:// or file:// URL, or git@host:owner/repo", s.Repo)
	}
	if s.Ref == "" {
		return fmt.Errorf("repo %s: give the ref the site builds from (a branch, tag or commit)", s.Repo)
	}
	if !refName.MatchString(s.Ref) || strings.Contains(s.Ref, "..") {
		return fmt.Errorf("ref %q: not a branch, tag or commit name", s.Ref)
	}
	if p := cleanPath(s.Path); p == ".." || strings.HasPrefix(p, "../") || path.IsAbs(p) {
		return fmt.Errorf("path %q: give a folder inside the repository", s.Path)
	}
	return nil
}

// stamp records what a cached checkout holds.
type stamp struct {
	Repo, Ref, Path, Commit string
	At                      time.Time
}

// Folder returns the folder of s on disk: from the cache when it is fresh
// (or the run is offline), else fetched with a shallow, sparse git fetch of
// that folder only.
func Folder(ctx context.Context, s Source, opt Options) (Result, error) {
	if err := s.validate(); err != nil {
		return Result{}, err
	}
	s.Path = cleanPath(s.Path)
	sum := sha256.Sum256([]byte(s.Repo + "\x00" + s.Ref + "\x00" + s.Path))
	dir := filepath.Join(opt.CacheDir, "mounts", hex.EncodeToString(sum[:8]))
	stampFile := filepath.Join(dir, ".docsbot-mount.json")
	var st stamp
	cached := false
	if b, err := os.ReadFile(stampFile); err == nil && json.Unmarshal(b, &st) == nil && st.Commit != "" {
		cached = true
	}
	folder := filepath.Join(dir, "tree", filepath.FromSlash(s.Path))
	if cached && (opt.Offline || (!opt.Refresh && time.Since(st.At) < opt.TTL)) {
		return Result{Dir: folder, Commit: st.Commit, At: st.At}, nil
	}
	if opt.Offline {
		return Result{}, fmt.Errorf("%s isn't in docsbot's cache, and --offline fetches nothing: run once without --offline", s.Label())
	}
	tree := filepath.Join(dir, "tree")
	if err := os.MkdirAll(tree, 0o755); err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	git := func(args ...string) (string, error) { return runGit(ctx, tree, "", args...) }
	if _, err := os.Stat(filepath.Join(tree, ".git")); err != nil {
		if _, err := git("init", "-q"); err != nil {
			return Result{}, err
		}
		if _, err := git("remote", "add", "origin", s.Repo); err != nil {
			return Result{}, err
		}
	} else if _, err := git("remote", "set-url", "origin", s.Repo); err != nil {
		return Result{}, err
	}
	if s.Path != "." {
		// only the folder: a pattern read from stdin, so it is never an option
		if _, err := runGit(ctx, tree, "/"+s.Path+"/\n", "sparse-checkout", "set", "--no-cone", "--stdin"); err != nil {
			return Result{}, err
		}
	}
	// the ref is checked by validate and passed after --
	if _, err := git("fetch", "-q", "--depth", "1", "--filter=blob:none", "origin", "--", s.Ref); err != nil {
		return Result{}, fmt.Errorf("fetching %s: %w", s.Label(), err)
	}
	if _, err := git("checkout", "-q", "--force", "FETCH_HEAD"); err != nil {
		return Result{}, err
	}
	id, err := git("rev-parse", "HEAD")
	if err != nil {
		return Result{}, err
	}
	if _, err := os.Stat(folder); err != nil {
		return Result{}, fmt.Errorf("%s: the repository has no folder %s at %s", s.Repo, s.Path, s.Ref)
	}
	st = stamp{Repo: s.Repo, Ref: s.Ref, Path: s.Path, Commit: id, At: time.Now()}
	b, _ := json.Marshal(st)
	if err := os.WriteFile(stampFile, b, 0o644); err != nil {
		return Result{}, err
	}
	return Result{Dir: folder, Commit: id, Fetched: true, At: st.At}, nil
}

// runGit runs git in dir with prompts for passwords turned off, so a private
// repository fails instead of waiting for input.
func runGit(ctx context.Context, dir, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true")
	if os.Getenv("GIT_SSH_COMMAND") == "" {
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// SitemapVersions reads the versions a sitemap lists under route, a path
// with a :version part, following a sitemap index on the same host. It
// returns them newest first, and when and whether they were fetched on this
// run. A site may serve versions its sitemap doesn't list.
func SitemapVersions(ctx context.Context, sitemap, route string, opt Options) ([]string, time.Time, bool, error) {
	sum := sha256.Sum256([]byte(sitemap + "\x00" + route))
	file := filepath.Join(opt.CacheDir, "versions", hex.EncodeToString(sum[:8])+".json")
	var c struct {
		Versions []string
		At       time.Time
	}
	cached := false
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &c) == nil && len(c.Versions) > 0 {
		cached = true
	}
	if cached && (opt.Offline || (!opt.Refresh && time.Since(c.At) < opt.TTL)) {
		return c.Versions, c.At, false, nil
	}
	if opt.Offline {
		return nil, time.Time{}, false, fmt.Errorf("the versions in %s aren't in docsbot's cache, and --offline fetches nothing: run once without --offline", sitemap)
	}
	if opt.Client == nil {
		return nil, time.Time{}, false, fmt.Errorf("no HTTP client to read %s", sitemap)
	}
	su, err := url.Parse(sitemap)
	if err != nil || su.Host == "" {
		return nil, time.Time{}, false, fmt.Errorf("sitemap %q is not a URL", sitemap)
	}
	pat := segments(route)
	found := map[string]bool{}
	var names []string
	queue, seen := []string{sitemap}, map[string]bool{}
	for len(queue) > 0 && len(seen) < 50 {
		u := queue[0]
		queue = queue[1:]
		if seen[u] {
			continue
		}
		seen[u] = true
		r := opt.Client.Get(ctx, u)
		if !r.OK() {
			if u == sitemap {
				return nil, time.Time{}, false, fmt.Errorf("reading %s: status %d %s", sitemap, r.Status, r.Err)
			}
			continue
		}
		pages, maps := parse.Sitemap(r.Body)
		for _, m := range maps {
			if mu, err := url.Parse(m); err == nil && strings.EqualFold(mu.Host, su.Host) {
				queue = append(queue, m)
			}
		}
		for _, p := range pages {
			pu, err := url.Parse(p)
			if err != nil {
				continue
			}
			if v, ok := versionIn(pat, segments(pu.Path)); ok && !found[v] {
				found[v] = true
				names = append(names, v)
			}
		}
	}
	if len(names) == 0 {
		return nil, time.Time{}, true, fmt.Errorf("%s lists no page under %s", sitemap, route)
	}
	crawl.SortVersions(names)
	c.Versions, c.At = names, time.Now()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
		b, _ := json.Marshal(c)
		_ = os.WriteFile(file, b, 0o644)
	}
	return names, c.At, true, nil
}

func segments(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// versionIn is the :version segment of route when it is under pat.
func versionIn(pat, route []string) (string, bool) {
	if len(route) < len(pat) {
		return "", false
	}
	v := ""
	for i, s := range pat {
		if s == ":version" {
			v = route[i]
			continue
		}
		if !strings.EqualFold(s, route[i]) {
			return "", false
		}
	}
	return v, v != ""
}
