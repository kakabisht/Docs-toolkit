// Package config loads docsbot.yml and merges it with flag values.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/mcpctx"
	"gopkg.in/yaml.v3"
)

// Config is the full set of options. Zero values mean "use the default".
type Config struct {
	// BaseURL is the live site for a local repo, so absolute links to it count as internal
	// and afdocs can run against it.
	BaseURL string `yaml:"base_url"`
	// ContentDir overrides auto-detection of the content root inside a local repo.
	ContentDir string `yaml:"content_dir"`
	// Routes maps a folder inside the content root to the path it is published
	// under, for generators whose routes are set in code (Astro content
	// collections): blog: /blogs publishes blog/post.md at /blogs/post. A key
	// with :name parts is a pattern for file paths, and the value uses the
	// same names: "blog/:year-:month-:day-:slug.md": /blog/:year/:month/:day/:slug/.
	Routes map[string]string `yaml:"routes"`
	// Mounts are folders the site serves at a route although they are not in
	// the content root, such as another repository's docs that a build step
	// copies in. Each is read from a local path; docsbot fetches nothing.
	Mounts []MountConfig `yaml:"mounts"`
	// KnownRoutes are routes, or globs of routes (/webtools/**), the site
	// publishes from something docsbot doesn't read, such as page components:
	// links to them are not broken.
	KnownRoutes []string `yaml:"known_routes"`
	// StaticDirs are extra folders searched for images and downloads in local mode.
	StaticDirs   []string `yaml:"static_dirs"`
	NavFile      string   `yaml:"nav_file"`       // navigation source (mkdocs.yml, SUMMARY.md, sidebars.json, a YAML list); auto-detected when empty
	AnchorStyle  string   `yaml:"anchor_style"`   // github | mkdocs | sphinx | kramdown; detected from the generator when empty
	MDXLinkProps []string `yaml:"mdx_link_props"` // JSX props that hold link targets (default href, to)
	Vocabulary   string   `yaml:"vocabulary"`     // controlled vocabulary and alias file
	Include      []string `yaml:"include"`        // glob patterns of pages to keep
	Exclude      []string `yaml:"exclude"`        // glob patterns of pages to drop
	// IncludeDirs are folders, relative to the repository root, searched for
	// included files (include shortcodes, snippets) after the usual places.
	IncludeDirs []string `yaml:"include_dirs"`
	// IncludeShortcodes maps project shortcodes that wrap an include to the
	// file they include, looked up as an include shortcode's argument is.
	IncludeShortcodes map[string]string `yaml:"include_shortcodes"`

	MaxPages    int           `yaml:"max_pages"`
	Follow      *bool         `yaml:"follow"` // follow internal links beyond llms.txt and sitemap (live mode)
	Concurrency int           `yaml:"concurrency"`
	Delay       time.Duration `yaml:"delay"` // minimum delay between requests to the same host
	Timeout     time.Duration `yaml:"timeout"`
	UserAgent   string        `yaml:"user_agent"`
	CacheDir    string        `yaml:"cache_dir"`
	CacheTTL    time.Duration `yaml:"cache_ttl"`
	NoCache     bool          `yaml:"-"`
	// Offline fetches nothing that the configuration asks to fetch (mounts
	// with repo, versions from a sitemap): the cache, or an error.
	Offline bool `yaml:"-"`

	File string `yaml:"-"` // the config file that was read

	// Versions describes a site that keeps a copy of its docs for each
	// version: where the copies are, which versions readers use now, and the
	// latest release of each product the examples install.
	Versions VersionsConfig `yaml:"versions"`

	Links LinksConfig `yaml:"links"`
	Audit AuditConfig `yaml:"audit"`
	Check CheckConfig `yaml:"check"`
	Graph GraphConfig `yaml:"graph"`
	Draft DraftConfig `yaml:"draft"`
	Agent AgentConfig `yaml:"agent"`
}

// MountConfig serves a local folder at a route.
type MountConfig struct {
	// Source is the folder, relative to the repository root or absolute,
	// such as a checkout of another repository's docs folder: ../lumen-agent/docs.
	Source string `yaml:"source"`
	// Repo, Ref and Path name the folder in a git repository instead of
	// Source: docsbot fetches that folder at that ref into its cache (a
	// shallow fetch of the folder only), and reads it from there.
	Repo string `yaml:"repo"`
	Ref  string `yaml:"ref"`
	Path string `yaml:"path"`
	// Label names a fetched folder in findings (host/owner/repo@ref/path).
	Label string `yaml:"-"`
	// Route is where its files are published: /docs/agent/latest/.
	Route string `yaml:"route"`
	// Skip are globs, relative to Source, of files the build leaves out.
	Skip []string `yaml:"skip"`
	// RootLinks is where a link that starts with / in these pages points,
	// when the build sends such links to the file in the other repository:
	// https://github.com/lumen/agent/blob/main/.
	RootLinks string `yaml:"root_links"`
}

// VersionsConfig describes a site that keeps a copy of its docs per version.
type VersionsConfig struct {
	// Folders are globs of the folders that each hold one version of the
	// docs, relative to the content root: [docs/v1/*, docs/v2/*]. A version
	// is named after its folder.
	Folders []string `yaml:"folders"`
	// Current are the versions readers use now, by folder name: [_dev, "2.23"].
	// Findings on the other versions are info, a problem repeated across
	// versions is reported once, and audit, graph and agent-ready leave the
	// other versions out. None named means every version is current.
	Current []string `yaml:"current"`
	// Latest are the latest releases of products that examples download or
	// run: version numbers older than Oldest next to the product's name are
	// reported (rule version-outdated).
	Latest []ProductRelease `yaml:"latest"`
	// Published are the versions of a set of docs the site serves, when a
	// run reads only some of them: a link to another version it serves is
	// not checked (info), and a link to a version it doesn't serve is broken.
	Published []PublishedVersions `yaml:"published"`
}

// PublishedVersions are the versions the site serves at a route.
type PublishedVersions struct {
	// Route has a :version part: /docs/agent/:version/.
	Route string `yaml:"route"`
	// Versions are the names in the route: [latest, "3.17", "2.55"].
	Versions []string `yaml:"versions"`
	// Sitemap is a sitemap whose URLs under Route give the versions, added
	// to Versions. It is fetched, and cached like a mount.
	Sitemap string `yaml:"sitemap"`
}

// ProductRelease is a product's latest release.
type ProductRelease struct {
	Name    string `yaml:"name"`    // as it is written next to a version: lumen (lumen-3.2.0, lumen:3.2.0, lumen v3.2.0)
	Version string `yaml:"version"` // the latest release: 3.2.0
	// Oldest is the oldest version examples may use; older ones are
	// reported. Default: the first release of the latest's major version
	// (2.0.0), or the latest release itself for 0.x versions.
	Oldest string `yaml:"oldest"`
}

// AgentConfig sets up `agent run`. The model provider is the draft section's.
type AgentConfig struct {
	Out       string                `yaml:"out"`        // run folder (default drafts/agent); never inside the docs
	MaxDrafts int                   `yaml:"max_drafts"` // groups drafted per run (default 3)
	MinScore  int                   `yaml:"min_score"`  // evaluation gate, 0–100 (default 80)
	MinJudge  int                   `yaml:"min_judge"`  // lowest judge score per criterion, 1–5 (default 3)
	Judge     bool                  `yaml:"judge"`      // score drafts with the model provider as well
	MCP       []mcpctx.ServerConfig `yaml:"mcp"`        // product context servers
}

// DraftConfig sets up `draft write`. With no provider, drafts are extractive
// and nothing leaves the machine.
type DraftConfig struct {
	Template    string        `yaml:"template"`     // Markdown template (default: built-in best-practice template)
	Provider    string        `yaml:"provider"`     // none (default), ollama, openai, anthropic
	Model       string        `yaml:"model"`        // model name
	Endpoint    string        `yaml:"endpoint"`     // base URL for ollama and OpenAI-compatible servers
	APIKeyEnv   string        `yaml:"api_key_env"`  // environment variable that holds the API key
	AllowRemote bool          `yaml:"allow_remote"` // allow sending source passages to an endpoint off this machine
	Timeout     time.Duration `yaml:"timeout"`      // per request (default 5m)
}

// GraphConfig tunes the knowledge graph.
type GraphConfig struct {
	DB               string            `yaml:"db"`                // SQLite file (default docsbot-graph.db)
	Repository       string            `yaml:"repository"`        // repository name (default: the repo folder name)
	Commands         []string          `yaml:"commands"`          // product CLI names; detected from code blocks when empty
	ContentTypes     map[string]string `yaml:"content_types"`     // glob -> content type, overriding front matter and heuristics
	Similarity       *bool             `yaml:"similarity"`        // related-to and overlaps-with edges (default true)
	RelatedThreshold float64           `yaml:"related_threshold"` // cosine similarity (default 0.35)
	OverlapThreshold float64           `yaml:"overlap_threshold"` // share of shared five-word sequences (default 0.5)
	MaxRelated       int               `yaml:"max_related"`       // related-to edges per page (default 3)
}

// CheckConfig tunes `check`.
type CheckConfig struct {
	Rules        map[string]string `yaml:"rules"`         // rule ID -> error | warning | info | off
	FailLevel    string            `yaml:"fail_level"`    // lowest severity that fails the run (default error)
	Schema       string            `yaml:"schema"`        // JSON Schema (JSON or YAML) for front matter
	TodoPatterns []string          `yaml:"todo_patterns"` // regexes for leftover markers (replace the defaults)
	EntryPages   []string          `yaml:"entry_pages"`   // page routes allowed to have no inbound links
	// Renames is a rename map file (old and new component names by kind) for
	// the deprecated-name rule; build one with `docsbot renames build`.
	Renames string `yaml:"renames"`
	// Baseline is a file of known findings, which don't fail a run; write
	// one with `docsbot check --write-baseline FILE`.
	Baseline string `yaml:"baseline"`
	// CodeValidators run local commands on code examples. They run only with
	// --validate-examples: a config file read from the repository being
	// checked must not be able to run commands on its own.
	CodeValidators []CodeValidatorConfig `yaml:"code_validators"`
	// Scope says which findings are out of scope because the work is tracked
	// elsewhere, and which need a maintainer's decision. Both are reported
	// as info, in lists of their own.
	Scope ScopeConfig `yaml:"scope"`
	// RepoDocs are files at the repository root that describe the repository,
	// such as CONTRIBUTING.md. On a whole-repository run their links, and
	// the repository paths they name in inline code, are checked too. An
	// empty list turns this off.
	RepoDocs []string `yaml:"repo_docs"`
}

// ScopeConfig sorts findings out of scope.
type ScopeConfig struct {
	// Tracked: findings on these pages are work tracked in another issue.
	Tracked []ScopeRule `yaml:"tracked"`
	// Decide: findings on these pages need a maintainer's decision, such as
	// pages that describe a real organisation.
	Decide []ScopeRule `yaml:"decide"`
}

// ScopeRule matches findings by page and rule.
type ScopeRule struct {
	Pages  []string `yaml:"pages"`  // globs relative to the content root, as in links.skip_pages
	Rules  []string `yaml:"rules"`  // rule ids or groups (default: every rule)
	Issue  string   `yaml:"issue"`  // tracked: the issue the work is tracked in
	Reason string   `yaml:"reason"` // decide: what has to be decided
}

// AgeRule is a glob of pages and an age in days.
type AgeRule struct {
	Pages string `yaml:"pages"` // glob relative to the content root, as in skip_pages
	Days  int    `yaml:"days"`
}

// CodeValidatorConfig is one validator: the examples it takes and the command
// that checks one. {file} in the command is the example's file; without it the
// example is passed on stdin. No shell runs the command.
type CodeValidatorConfig struct {
	Name    string        `yaml:"name"`    // label in findings (default: the command's first word)
	Langs   []string      `yaml:"langs"`   // code block languages, such as [yaml, yml]
	Match   string        `yaml:"match"`   // regex: only examples that contain it (such as ^receivers:)
	Skip    string        `yaml:"skip"`    // regex: examples that contain it are not validated (such as placeholders)
	Command string        `yaml:"command"` // such as "otelcol-contrib validate --config=file:{file}"
	Timeout time.Duration `yaml:"timeout"` // per example (default 30s)
	// Prepare is empty to validate each example as written, or "collector"
	// to validate a minimal OpenTelemetry Collector config built from it
	// (bare snippets wrapped, Helm config: taken out, pipelines filled in)
	// and, with a rename map, the same config with the new component names.
	Prepare string `yaml:"prepare"`
}

// LinksConfig tunes the broken link checker.
type LinksConfig struct {
	External        *bool    `yaml:"external"`         // check external URLs (default true)
	ExcludeURLs     []string `yaml:"exclude_urls"`     // regexes of URLs never checked
	IgnoreHrefs     []string `yaml:"ignore_hrefs"`     // regexes of raw hrefs to skip (e.g. render-hook shorthands like "^g$")
	ExternalAnchors bool     `yaml:"external_anchors"` // also verify #fragments on external pages
	FailOn          []string `yaml:"fail_on"`          // problems that fail the run
	MaxRedirects    int      `yaml:"max_redirects"`
	ExternalPerHost int      `yaml:"external_per_host"` // concurrent requests per host
	// IgnoreFragments are regexes of #fragments never checked: anchors that
	// a script adds in the browser.
	IgnoreFragments []string `yaml:"ignore_fragments"`
	// Rewrite changes links before they are resolved, as a site's link render
	// hook does.
	Rewrite []LinkRewrite `yaml:"rewrite"`
	// SkipPages are globs of pages whose links the project doesn't maintain:
	// their link findings are reported as info.
	SkipPages []string `yaml:"skip_pages"`
	// SkipOlderThan reports link findings as info on pages whose front
	// matter date is older than an age, as a policy of not updating old blog
	// posts does: [{pages: "blog/**", days: 365}].
	SkipOlderThan []AgeRule `yaml:"skip_older_than"`
	// ProjectPolicy reads the project's own link-check configuration (lychee
	// exclude and exclude_path, link_check_exclude_path front matter). Default true.
	ProjectPolicy *bool `yaml:"project_policy"`
	// Redirects are redirect rules the site serves but that docsbot can't read
	// from a file, such as rules a template generates, in the _redirects
	// format: "/docs/latest/* /docs/2.23/:splat 302". Links to them count as
	// redirects, not broken links.
	Redirects []string `yaml:"redirects"`
	// CacheFile is the project's link checker cache, relative to the
	// repository root, when it isn't found on its own (lychee and htmltest
	// caches at their usual paths are).
	CacheFile string `yaml:"cache_file"`
	// Relative says how a relative link that is not a file path resolves:
	// "file" (default) from the source file's folder first, then from the
	// published page; "url" from the published page first, as a browser does
	// when the site's link render hook leaves relative links alone. Hugo
	// publishes page.md at page/, so there ../ is the page's own section.
	Relative string `yaml:"relative"`
}

// LinkRewrite is one link rewrite: a regex and its replacement ($1 for
// groups), applied to the pages matching Pages (all pages when empty).
type LinkRewrite struct {
	Match   string   `yaml:"match"`
	Replace string   `yaml:"replace"`
	Pages   []string `yaml:"pages"`
}

// AuditConfig tunes the structure and findability audit, and agent readiness.
type AuditConfig struct {
	Tasks           string                   `yaml:"tasks"`     // findability tasks file
	QueryLog        string                   `yaml:"query_log"` // search query log (CSV)
	Templates       map[string]AuditTemplate `yaml:"templates"` // content type -> template (replaces the defaults)
	RequiredMeta    []string                 `yaml:"required_metadata"`
	RecommendedMeta []string                 `yaml:"recommended_metadata"`
	StaleDays       int                      `yaml:"stale_days"`
	MaxClicks       int                      `yaml:"max_clicks"`
	MaxNavChildren  int                      `yaml:"max_nav_children"`
	MaxNavLevels    int                      `yaml:"max_nav_levels"`
	ShortWords      int                      `yaml:"short_words"`
	LongWords       int                      `yaml:"long_words"`
	MaxSectionWords int                      `yaml:"max_section_words"`
	TopK            int                      `yaml:"search_top_k"`
	Weights         map[string]float64       `yaml:"weights"`
	Afdocs          string                   `yaml:"afdocs"`        // auto | on | off
	AfdocsCmd       string                   `yaml:"afdocs_cmd"`    // command to run, default "npx -y afdocs@0.23"
	AfdocsWeight    float64                  `yaml:"afdocs_weight"` // share of the overall score from afdocs (0-1)
	FailUnder       int                      `yaml:"fail_under"`    // fail the run if the overall score is below this
	MaxPageChars    int                      `yaml:"max_page_chars"`
	MaxDepth        int                      `yaml:"max_depth"`
}

// AuditTemplate is what a page of one content type must contain.
type AuditTemplate struct {
	RequiredHeadings []string `yaml:"required_headings"`
	Steps            bool     `yaml:"steps"`
	Structured       bool     `yaml:"structured"`
	MinLinks         int      `yaml:"min_links"`
}

// Default returns the built-in defaults.
func Default() Config {
	t := true
	return Config{
		MaxPages:    2000,
		Follow:      &t,
		Concurrency: 8,
		Delay:       100 * time.Millisecond,
		Timeout:     20 * time.Second,
		UserAgent:   "", // docsbot/<version> (+docs link checker), set by the command
		CacheDir:    defaultCacheDir(),
		CacheTTL:    6 * time.Hour,
		Links: LinksConfig{
			External:        &t,
			FailOn:          []string{"broken", "broken-anchor"},
			MaxRedirects:    10,
			ExternalPerHost: 2,
		},
		Check: CheckConfig{FailLevel: "error", RepoDocs: []string{"README.md", "CONTRIBUTING.md", "AGENTS.md"}},
		Audit: AuditConfig{
			Afdocs:       "auto",
			AfdocsCmd:    "npx -y afdocs@0.23",
			AfdocsWeight: 0.6,
			MaxPageChars: 50000,
			MaxDepth:     4,
		},
	}
}

func defaultCacheDir() string {
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "docsbot")
	}
	return filepath.Join(os.TempDir(), "docsbot-cache")
}

// Load reads path (or ./docsbot.yml when path is empty) on top of the defaults.
func Load(path string, searchDirs ...string) (Config, error) {
	cfg := Default()
	explicit := path != ""
	if !explicit {
		for _, d := range append([]string{"."}, searchDirs...) {
			for _, c := range []string{"docsbot.yml", "docsbot.yaml", ".docsbot.yml"} {
				p := filepath.Join(d, c)
				if _, err := os.Stat(p); err == nil {
					path = p
					break
				}
			}
			if path != "" {
				break
			}
		}
		if path == "" {
			return cfg, nil
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	cfg.File = path
	// file paths in the config are relative to the config file
	dir := filepath.Dir(path)
	for _, p := range []*string{&cfg.Vocabulary, &cfg.Check.Schema, &cfg.Check.Renames, &cfg.Check.Baseline, &cfg.Audit.Tasks, &cfg.Audit.QueryLog} {
		if *p != "" && !filepath.IsAbs(*p) {
			*p = filepath.Join(dir, *p)
		}
	}
	return cfg, nil
}

// FollowLinks reports whether the live crawler should follow internal links.
func (c Config) FollowLinks() bool { return c.Follow == nil || *c.Follow }

// UseProjectPolicy reports whether the project's own link-check configuration is read.
func (c Config) UseProjectPolicy() bool {
	return c.Links.ProjectPolicy == nil || *c.Links.ProjectPolicy
}

// CheckExternal reports whether external URLs are checked.
func (c Config) CheckExternal() bool { return c.Links.External == nil || *c.Links.External }
