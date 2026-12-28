---
title: Changelog
description: What changed in each docsbot release, from v0.7.0 back to v0.4.0.
---

# Changelog

## v0.7.0

**Upgrade notes.** Scores and finding counts on live sites may change: sign-in, not-found,
`noindex` and JavaScript-only pages are no longer scored as content.

### Added

- **Agent skill.** `skills/docsbot-check-docs` tells an AI assistant how to run docsbot,
  read its results and suggest fixes. It works in Claude, Codex, the ChatGPT desktop app,
  Gemini CLI and Antigravity. docsbot's own output doesn't change. See
  [Use docsbot as an agent skill](solutions/skill.md) and
  [D28](decisions.md#d28-one-agent-skill-that-runs-docsbot).

- **Baselines.** `check --write-baseline FILE` records the findings a project has, and
  `--baseline FILE` or `check.baseline` makes later runs report and fail on new ones only.
  See [Start with a baseline](solutions/check.md#start-with-a-baseline) and
  [D31](decisions.md#d31-a-baseline-keeps-known-findings-apart).

### Fixed

- **Pages drawn in the browser.** docsbot doesn't run JavaScript, and it scored a live page
  whose HTML has no content as an empty page. Now `check` and `audit` leave such pages out
  and say "N pages have no content without JavaScript; not scored". `agent-ready check` has a
  new check for them, `content-without-javascript`. JSON reports list them in
  `needs_javascript`. See
  [D30](decisions.md#d30-a-page-drawn-in-the-browser-isnt-an-empty-page).
- **Crawls that reach `max_pages`.** On a live site with more URLs than the limit, each run
  read a slightly different set of pages, because it depended on which responses came back
  first. On one docs site, the same build gave from 134 to 147 warnings. docsbot now crawls
  level by level, so the same site gives the same pages.
- **Runs that stop at `max_pages` say so.** `check` and `audit` didn't mention that they had
  stopped at the limit, so a partial result looked complete. The run summary and the audit's
  notes now say it, and JSON reports give the limit in `truncated_at`. `agent-ready` said it
  only when no URL had been left out as a PDF, for example; now it always does.
- **Pages marked `noindex` in `audit` and `graph`.** On a live site, both commands counted
  pages whose robots meta tag says `noindex`, although `agent-ready` left them out and
  [D23](decisions.md#d23-versioned-docs-one-problem-one-finding-where-readers-are) says all
  three do. Now they leave them out, and the audit's notes say how many. When every page is
  marked, as on a staging site, all of them are still measured.
- **Sign-in walls on live sites.** A docs site behind a login answered every product page
  with `200` and the same small sign-in page, and docsbot scored 48 copies of it as docs.
  Now a short page that redirects to a sign-in address, asks the reader to sign in, or
  shares its text about signing in with two or more other pages is a page that needs
  sign-in. It isn't checked or scored, links to it and its anchors aren't reported, and
  `check`, `audit` and `agent-ready check` say "N pages need sign-in; not scored" with the
  first few URLs. JSON reports list them in `need_sign_in`. AFDocs' `auth-` checks, which
  read the wall as a public page, are left out of the agent-readiness score on such a site.
  On a lumen test site with five gated pages and three public ones, `check` gave 1 error
  and 4 warnings, all false, and now gives none; the audit scored 8 pages (44.8 / 100) and
  now scores the 3 public ones (80.6); agent readiness went from 66 to 78. See
  [D27](decisions.md#d27-a-sign-in-page-is-not-the-page-it-hides).
- **Links to missing pages on live sites.** `check` and `links` said nothing about a link
  to a page of the site that they had read and that returned `404`, or reported only its
  anchor. Such a link is now a `link-missing-file` error.
- **Soft 404s on live sites.** A Next.js site can answer `200` with its not-found page, and
  docsbot scored each one as a page. Now they aren't checked or scored, links to them are
  `link-missing-file` errors, and `check`, `audit` and `agent-ready check` say "N URLs
  answered 200 with a not-found page; not scored" with the first few. JSON reports list
  them in `soft_not_found`. See
  [D29](decisions.md#d29-a-not-found-page-is-a-missing-page-whatever-its-status).

### Changed

- **The GitHub Action installs the released binary.** It downloads the release and checks it
  against `checksums.txt`, instead of compiling docsbot on each run. A branch or commit as
  `version` is still built from source. The actions it uses are pinned to commits. See
  [D32](decisions.md#d32-the-action-installs-the-released-binary).

## v0.6.3

Release fix only.
### Fixed

- **Sigstore bundle name.** v0.6.3 was released with its Sigstore bundle as
  `attestation.json`: `docsbot.sigstore.json` was only the asset's label. So
  `gh release download -p docsbot.sigstore.json` found nothing, and OpenSSF Scorecard
  didn't count the bundle as a signature. Releases now have `docsbot.sigstore.json`.
- **Release attestations.** `release.yml` pinned `actions/attest` to a commit that
  doesn't exist, so the provenance job failed for v0.6.1 and v0.6.2. Those releases have
  SBOMs and `checksums.txt`, but no artifact attestations, Sigstore bundle or provenance
  record, although the v0.6.1 notes say they do. The pin is now the commit of
  `actions/attest` v4.2.2.

## v0.6.2

Changes since v0.6.1, from a run on the Prometheus docs (prometheus.io, a Next.js site
that copies the docs of two other repositories in when it builds). On the repository as it
is, the run gave 138 errors, 137 of them false. With these changes, `mounts` and
`versions.published`, it gives 14 errors, all real: 12 dead links and anchors, and 2
redirect rules that lead to a 404.

### Added

- **`mounts`.** Serve a local folder, such as a checkout of another repository's docs, at a
  route. `skip` leaves out files the build skips, and `root_links` sends links that start
  with `/` in those pages to the other repository, as prometheus.io's build does. With
  `repo`, `ref` and `path` instead of `source`, docsbot fetches that folder at that ref into
  its cache (a shallow git fetch of the folder only), reuses it for `cache_ttl`, and uses
  only the cache with `check --offline`. The run summary gives the commit each folder was
  read at. See [Mounts](reference/configuration.md#mounts).
- **Next.js sites.** A `next.config.*` file makes the repository root the content root, so
  `docs/x.md` is served at `/docs/x`. Markdown at the top of the repository, `README.md`
  files and Markdown kept with the code aren't pages. The routes of page components
  (`app/**/page.tsx`, `pages/**`) are link targets, without the ones a `[segment]` fills in.
- **`known_routes`.** Routes, or globs of routes, the site publishes from something docsbot
  doesn't read.
- **Route patterns.** A `routes` key with `:name` parts maps file paths to routes:
  `"blog/posts/:year-:month-:day-:slug.md": /blog/:year/:month/:day/:slug/`.
- **`versions.published`.** The versions the site serves at a route with `:version`. A link
  to another served version that the run doesn't read is the new `link-other-version`
  (info); a link to a version it doesn't list is `link-missing-file`, and the message names
  the version. `sitemap` adds the versions the site's sitemap lists, fetched and cached as a
  mount is; prometheus.io's sitemap leaves out versions it serves, such as 2.55, so list
  those too. On a live site the routes group a page's copies in each
  version, as `versions.folders` does for a repository.
- **`redirect-target-missing`** (error) reports a redirect rule whose destination doesn't
  exist, on the rule's line. **`redirect-shadows-page`** (warning) reports a forced rule
  (`301!`) over a page that has content.
- **New `agent-ready` checks:** `robots-txt`, `mcp-server` (not scored),
  `version-canonicals` (live sites) and `code-languages-html`, which compares the languages
  the Markdown declares with the HTML's. See [the CLI reference](reference/cli.md#docsbot-agent-ready-check).
- **Schema-style config references define their keys.** A YAML block of
  `[ key: <type> | default = x ]` lines, and the block under a `` `<type>` `` heading, define
  config keys in the graph, with the type's keys under each key of that type
  (`scrape_configs.job_name`). On the Prometheus docs, entities defined nowhere fell from
  618 to 309.

### Changed

- **The entry page isn't guessed.** It is the page at `/`, the page `/` or `/docs/`
  redirects to, the first of `check.entry_pages`, or the index at the top of the content.
  The shortest route was used before, which on prometheus.io was `/docs/specs`. With none
  of these, click depth is skipped and the report says so.
- **`page-descriptions`** counts descriptions that are one template with the title put in
  as missing.
- **Live sites: links in the content only.** The element marked `data-pagefind-body` is the
  page's content when there is one, and links in `<nav>` and `<aside>` inside the content
  are menu links.
- **URL quality** judges the URL a page is published at, and doesn't count a date in a
  blog, news or release-notes URL.

### Fixed

- A text fragment (`#:~:text=`) was checked as an anchor.
- Cloudflare's email links (`/cdn-cgi/l/email-protection`) were reported as missing pages.
- A broken link to the site root got "Did you mean" with a page whose name is short.
- "Did you mean" read the `.0` of `spec_2.0` as a file extension, and suggested the wrong
  page.
- Go's HTTP/2 client wrote "protocol error: received DATA on a HEAD request" to the
  terminal when a server sent a body with a HEAD response. The line is dropped; the result
  was right.
- The graph's config keys included `true`, `false` and numbers.

## v0.6.1

Release and security changes only. docsbot reports the same findings as v0.6.0.

### Added

- **SBOMs and provenance in releases.** Each release archive comes with an SPDX SBOM
  (`<archive>.sbom.json`). The release also has artifact attestations for every file in
  `checksums.txt`, a Sigstore bundle (`docsbot.sigstore.json`) and an in-toto provenance
  record (`provenance.intoto.jsonl`). Check an archive with
  `gh attestation verify <archive> --repo kakabisht/Docs-toolkit`.
- **Fuzz tests for the parsers.** `internal/parse` has fuzz tests for Markdown, AsciiDoc,
  HTML and front matter. They check that parsing doesn't panic, gives the same page for the
  same input, and reports lines that exist in the source.

### Changed

- `SECURITY.md` says how quickly we respond to a vulnerability report.

## v0.6.0

Changes since v0.5.1, from a run on the Jaeger docs. Not released yet.

**Upgrade notes.**

- New warnings: `link-external-lost`, `version-outdated` (only with `versions.latest`),
  `path-missing` and, on a live site, `sitemap-noindex`. At the default fail level
  (`error`), they don't fail a run.
- Some `link-external-redirect` findings are gone: a redirect on the same host to the home
  page, or to the same path with a language or region added, isn't reported. A deep link
  that redirects to the home page or the top of a section is now `link-external-lost`.
- Some `link-missing-file` and `link-missing-anchor` errors are gone: links to pages that
  are published but not checked on the run, and anchors that a shortcode may write, which
  are now `info`.
- `check.repo_docs` is on by default, so a run of the whole repository also checks the links
  and paths in `README.md`, `CONTRIBUTING.md` and `AGENTS.md`.
- The default User-Agent names the version you run (`docsbot/0.6.0`), not `docsbot/0.1`.

### Added

- **Versioned docs (`versions`).** Name the folders that each hold one version and the
  versions readers use now. A finding that repeats in several versions is reported once,
  with the other versions listed; a finding only in old versions is `info`; and `audit`,
  `graph` and `agent-ready check` leave out the old versions. The Jaeger docs keep 26
  copies (1.76, 2.0 to 2.23, and `_dev`), so most findings were one problem repeated in
  each copy.
- **Outdated releases in examples (`version-outdated`).** With `versions.latest`, an
  example, inline code or link that uses a release older than the oldest one examples
  should use is reported, such as `jaeger-1.76.0` when the latest is 2.23.0.
- **Lost pages (`link-external-lost`).** A deep link that redirects to a site's home page or
  the top of a section reads as working, but the page it pointed to is gone.
- **Repository docs (`check.repo_docs`, `path-missing`).** `CONTRIBUTING.md` and `AGENTS.md`
  tell contributors and AI agents where things are. Their links are checked as GitHub shows
  them, a link to a folder is fine, and a path in inline code that doesn't exist is
  reported. External links in these files aren't fetched.
- **Noindex pages in the sitemap (`sitemap-noindex`).** On a live site, a sitemap that lists
  pages marked `noindex` is reported once, with the count per section.
- **htmltest settings.** `IgnoreURLs` and `IgnoreDirs` in `.htmltest.yml` are followed, as
  lychee's settings are, and htmltest's `refcache.json` is read for `link-cache-stale`.
  `links.cache_file` names a cache at another path.
- **`links.redirects`.** Redirect rules that a template writes, which docsbot can't read,
  can be listed in the config, so links to them are redirects, not broken links.
- **Forwarded anchors.** When a page forwards old anchors with a script, as Jaeger's Kafka
  page does, an anchor the script lists is a redirect to its new page.

### Fixed

- **Links to pages the run doesn't check.** A page left out by `include` or `exclude`, or a
  Hugo page with `build: {render: never}` or `render: link`, is still published. Links to it
  were `link-missing-file` errors.
- **Globs with `**` in the middle.** `docs/v2/*/**` didn't match pages in the folders it
  names. `**` now matches any number of folders anywhere in a glob.
- **Anchors a shortcode writes.** A missing anchor on a page that uses a shortcode docsbot
  doesn't run, such as `{{< cli/tools-list >}}`, is `info`, and the message names the
  shortcode.
- **Docsy section cards.** The titles of Docsy's generated section cards were read as
  headings, which gave `heading-skipped-level` on every section page.
- **Line numbers of leftover markers.** A marker on a later line of a paragraph was
  reported on the paragraph's first line.
- **`agent-ready` samples.** Pages marked `noindex` and pages of old versions are left out
  of the sample: agents and search engines aren't meant to use them.
- **A graph file in a new folder.** `graph build --db out/graph.db` failed with "unable to
  open database file" when `out/` didn't exist. The folder is now made first.

## v0.5.1

Changes since v0.5.0.

### Fixed

- **The version of a `go install` build.** `docsbot --version` and the run summary said
  `dev` for a build from `go install`, so a report didn't say which version made it. They now
  give the module version, such as `0.5.1`. Release builds are unchanged.

### Added

- **`AGENTS.md`** at the repository root tells AI coding agents how to build and test
  docsbot, which files are generated, and what not to change without asking.

## v0.5.0

Changes since v0.4.0.

**Upgrade notes.**

- Every format now carries a run summary. Text output ends with a `Run:` section, and JSON
  has a `run` key and an `excerpt` on each finding. JSON no longer escapes `<`, `>` and `&`.
  If a script reads the text output or compares JSON as text, check the first run after
  upgrading.
- Some line numbers move. A reference-style link (`[text][label]`) is reported where its URL
  is written (`[label]: url`), not at the link text. Baselines that match findings by line
  see these as new findings. A markdownlint comment by the link text still turns the rule
  off.
- A missing `#anchor` on a page whose ids a script adds in the browser is now
  `link-external-unverified` (info), not `link-external-anchor` (warning).
- New warnings: `link-cache-stale` on a local run that fetches external links, and
  `markdown-copy-link-broken` on a live site. At the default fail level (`error`), they don't
  fail a run.

### Added

**Old component names (`deprecated-name`).** Give docsbot a rename map with `--renames` or
`check.renames` and it reports old component names in examples and in text.
`docsbot renames build` writes the map from the components' `metadata.yaml` files, such as
the OpenTelemetry Collector repositories at the version the docs describe. See
[Check code examples after a rename](solutions/check.md#check-code-examples-after-a-rename).

- A YAML key is a component only where its position says so: under `receivers`,
  `processors`, `exporters`, `connectors` or `extensions`, or in a `service.pipelines` list.
  A setting such as `protocols: otlp` inside an exporter isn't reported.
- Lists over several lines, commented-out YAML and bare snippets of one component's
  settings are read. YAML that doesn't parse, because of placeholders such as `...`, is read
  by indentation.
- In text, inline code is a component where the words around it say its kind ("the `otlp`
  exporter", "`batch` and `otlp` exporters"). Mermaid diagram labels are read too.

The rule is in a new group, `examples`: `--only examples`.

**Validate examples with the real tool (`code-example-invalid`).** `check.code_validators`
runs a command, such as `otelcol-contrib validate`, on the code examples in the languages
you name, and reports the examples it rejects with the tool's error. Validators run local
commands, so they run only with `--validate-examples`.

- With `prepare: collector`, docsbot builds a minimal Collector config from each example, as
  a person checking it by hand would. It reads Helm chart values (`config:`) and
  `OpenTelemetryCollector` resources (`spec.config`). Collector sections written beside
  `config:` instead of under it are reported without running the tool. YAML in other formats
  that share Collector keys, such as builder manifests and SDK configuration files, is left
  out.
  Examples that aren't Collector configs, or don't parse, are left out and counted in the
  run summary.
- With a rename map, an example that uses old names is validated with the old names and
  with the new ones. Its `deprecated-name` findings say which pass, so you know whether the
  rename is safe.
- With `--changed-only`, only the examples in changed files are validated. A command given as
  a path is relative to the config file.

**Stale link caches (`link-cache-stale`).** docsbot reads the project's link cache
(`link-cache.jsonc`, `link-cache.json` or `.lycheecache` at the repository root). A link
that fails live but that the cache records as passing is reported with both results: the
project's own check won't report it until the entry expires.

**Old blog posts (`links.skip_older_than`).** For a policy of not updating old posts, link
findings on pages older than an age you set, by their front matter `date` or `publishDate`,
are `info`.

**Links in Markdown copies.** On a live site, `check` reads each Markdown copy that
`llms.txt` lists and reports links that return 404 or 410 as `markdown-copy-link-broken`.
Agents follow the copy's links as written, so a link to `page.md` that the HTML rewrites can
break in the copy. `agent-ready check` has a matching check, `markdown-copy-links`, that
counts inline and reference-style links.

**A run summary in every format.** Each report says what was checked: the docsbot version,
the commit (and whether the working tree had changes), the command, the pages read, and how
many external URLs were fetched live, came from docsbot's cache or weren't fetched, with the
reason. JSON lists every external URL and how it was checked. `-f github` prints the summary
as a notice. SARIF has it in the run's invocation and version control details, and JUnit in
the suite's properties.

**Excerpts.** In a local run, each finding quotes the source line it is on. The text format
prints it under the finding, JSON has it as `excerpt`, and SARIF as the region's snippet.

**Issues from findings (`-f issue`).** It writes one issue per rule with the fields of the
repository's issue form for docs, a form in `.github/ISSUE_TEMPLATE` whose file name, name
or labels mention docs. Name another form with `--issue-form`. docsbot never ticks a form's
checkboxes.

**Findings out of scope (`check.scope`).** List findings whose work is tracked in another
issue (`tracked`, with the issue) or that need a maintainer's decision (`decide`, with the
reason). They are reported as `info`. The text format lists them under their own headings,
after the findings in scope, and `-f issue` leaves them out. Findings on pages the project's
own link checker skips are listed apart in the same way.

**Collector components in the graph.** Components in YAML examples are graph entities,
named with their kind. `docsbot graph explain "otlp exporter"` lists every page whose
examples define or use the component. `--type component` keeps them in `graph view` and
`graph export`.

**MCP.** The `check` and `links` tools return the run summary, with the `docsbot check`
command that gives the same results, and `rule` takes the `examples` group. Code validators
never run from a tool.

### Changed

- **Findings from docsbot's cache say so.** An external link finding whose response came
  from docsbot's own cache gives the date the URL was fetched. `--no-cache` fetches it
  again.
- **Config keys in YAML examples are on their own line in the graph.** Before, every key was
  at the first line of its code block. YAML that doesn't parse is read by indentation.

### Fixed

- **Reference-style links** were reported at the link text. They are now reported where the
  URL is written, which is where you fix it.
- **Code in included files.** A `code-missing-language` finding for a block in an included
  file was reported on every page that includes it, at the included file's line. It's now
  reported once, in the included file, as links and `content-todo` markers there already
  were.
- **Anchors that a script adds.** Pages that load AnchorJS or `anchorli.js`, call
  `anchors.add(` or have no heading ids in their HTML add their ids in the browser. A link to
  one of their anchors was reported as missing. It is now unverified, for a person to check.

### Known limitations

- Code validators run only from the command line with `--validate-examples`, never from
  `docsbot mcp serve`.
- With `prepare: collector`, an example that uses a component your Collector distribution
  doesn't include fails validation. Validate with a distribution that has it, or leave such
  examples out with `skip`.
- Only YAML examples are validated with their old names and with their new ones.
- A validator sees the environment docsbot runs in. Examples that read unset environment
  variables, use components only built for another platform, or need a feature gate can fail
  for that reason. The finding names unset variables.
- The link cache is read at the repository root only.
- In text, inline code with no kind beside it is reported only when the name is an old name
  of exactly one kind of component.
- `-f issue` reads GitHub issue forms (`.yml`), not Markdown issue templates.

## v0.4.0

Changes since v0.3.0.

**Upgrade notes.**

- Some findings are now grouped, so counts drop. A link that repeats on most pages is one
  finding instead of one per page, and `title-duplicate` is one finding per group of pages
  instead of one per page. If CI compares finding counts or reads JSON, SARIF or JUnit per
  page, check the first run after upgrading.
- On a Hugo site that doesn't set `contentDir`, the content root is now `content`, as in
  Hugo. Before, a `content/docs` folder was taken as the root, so pages had the wrong URLs.
- Link findings on pages that the project's own link checker skips are now `info`, so they
  no longer fail a run at the default fail level. Set `links.project_policy: false` to keep
  the old behaviour.

### Added

**Find problems over MCP.** On a repository, `docsbot mcp serve` now has a tool for each
command that finds problems. An assistant can find a problem and propose its fix in the same
session. Each tool reads the repository again when it's called. See
[Serve docs over MCP](solutions/mcp.md).

| Tool | Command | Arguments |
| --- | --- | --- |
| `check` | `check` | `file`, `rule`, `severity`, `base`, `external`, `limit` |
| `links` | `links` | the same as `check` |
| `audit` | `audit` | `part`, `dimension`, `limit` |
| `agent_ready` | `agent-ready check` | `afdocs`, `sample` |
| `graph_stats` | `graph stats` | `top` |
| `graph_explain` | `graph explain` | `entity`, `limit` |
| `doc_gaps` | `agent gaps` | `since`, `limit` |

`base` takes a git ref and keeps findings in the files changed against it, as
`check --changed-only` does. `base` and `since` must name a commit: git gets the commit's id,
never the text the assistant sent, and a value that starts with `-` is refused, so it can't
be read as a git option such as `--output`.

**Page tools over MCP.** These are offered on a repository, along with the tools above:

- `outline` lists a Markdown page's blocks, each with an id, kind, lines and a hash, and gives
  the page's `rev`.
- `read_block` returns blocks as Markdown.
- `check_page` runs the checks on one page.
- `guide` explains how to use the tools and edit pages.

**Edit proposals.** With `docsbot mcp serve --propose`, `propose_edit` takes edits that name
the page's `rev` and, for each block they replace or delete, the block's hash. It can also
replace or delete exact words. An edit is refused if the page changed since the outline it
was based on.

The edited page is checked against the whole repository, offline. An edit that adds an
error on any page is refused, such as renaming a heading another page links to. Accepted
edits are saved in `.docsbot/proposals` as `ID.json` and `ID.patch`, a unified diff that
`git apply` also accepts. No tool writes a page.

A branch can commit symlinks into the proposals folder, so proposals are read and written
only as regular files in real folders inside the repository, never through a symlink, and a
new proposal never replaces an existing file. `apply` writes a page only inside the
repository.

**`docsbot proposals`.** This reviews proposals with `list`, `show`, `apply` and `reject`.
`apply` refuses, with exit code 2, when the page changed after the proposal was made.
Applied and rejected proposals move to `applied/` and `rejected/` in the proposals folder.

**`docsbot mcp serve --network`.** The server doesn't use the network unless it's started
with `--network`. On such a server:

- `check` and `links` fetch external URLs when a call passes `external`.
- `agent_ready` runs AFDocs when a call passes `afdocs`.

On a server started without `--network`, those calls are refused with `network_off`.

**Hugo and Docsy sites.** docsbot now checks the site Hugo builds, not only the content
folder. See [Hugo and Docsy sites](solutions/check.md#hugo-and-docsy-sites).

- **Module mounts outside the content root** are read at their published path. A mount's
  `lang` and `sites.matrix.languages` and its `files` filters are honoured. When a mounted
  folder doesn't exist because a build step creates it, docsbot says so, and links into it
  aren't checked.
- **Static mounts** are searched for images.
- **Other languages.** Links to another language's pages, such as `/zh/`, resolve. With
  `defaultContentLanguageInSubdir`, `/en/docs/` is the page at `/docs/`.
- **Redirects** are read from Netlify `_redirects`, `netlify.toml` and `redirects` front
  matter (`from` and `to` relative to the page, with `*`, `:splat` and `:name`). A link to a
  redirected path is a `link-redirect`, not a missing page. A rule with status 200 is a
  rewrite, so the link simply works.
- **Docsy.** The list of child pages Docsy writes on a section page counts as links: for
  orphans, dead ends and click depth, but not for `cross-linking`. Pages with `toc_hide`
  aren't in the sidebar. Without `sidebar_menu_compact`, every page of a top-level section
  is one click from the others.

**Includes.** `{{% include file.md %}}` without quotes is recognized. An include shortcode
also looks in the `_includes` folders above the page, as opentelemetry.io's does. New
settings: `include_dirs` (more folders to search) and `include_shortcodes` (project
shortcodes that include a file). See [Includes](reference/configuration.md#includes).

**The project's own link-check settings.** docsbot reads lychee's `exclude` and
`exclude_path` (`lychee.toml`, `.lychee.toml`, `lychee.base.toml`) and
`link_check_exclude_path` front matter. Excluded links aren't checked. Link findings on
excluded pages are `info`, and the message names the setting. `links.skip_pages` adds pages
by glob, and `links.project_policy: false` turns this off.

**markdownlint comments** turn off the matching docsbot rules: `MD001`, `MD025`, `MD040`,
`MD042`, `MD045` and `MD051`, by number or name, with `disable`, `enable`, `disable-line`,
`disable-next-line`, `disable-file`, `capture`, `restore` and `configure-file`. See the
[rules reference](reference/rules.md).

**New link settings.**

- `links.ignore_fragments`: `#fragments` that a script adds in the browser are not checked.
- `links.rewrite`: changes links before they resolve, as a render hook does, optionally on
  some pages only.
- `links.relative: url`: a relative link that names no file (`../`) resolves from the
  published page, as a browser does. Hugo publishes `page.md` at `page/`.

**`content-todo-mention`** (info). A marker in running text that is quoted ("TODO") or
follows a word such as "the" or "a" ("the TODO warned") is probably about a marker, not a
leftover one. It is reported with this rule instead of `content-todo`.

**`agent-ready check --site` reads the live `llms.txt`** when the repository has none,
because the site generates it at build time. The report warns that it did. An HTML response
doesn't count.

**Anchors on GitHub.** With `--external-anchors`, anchors on a GitHub repository page, a
Markdown file under `/blob/` or a folder under `/tree/` are read from the raw Markdown,
because GitHub adds heading ids in the browser.

### Changed

- **Links that repeat on most pages are reported once.** Some link findings have the same
  rule, target and message on at least half the pages, and on five or more. They become one
  finding on the first page, ending "(on N of M pages)", with a hint to fix the link in the
  site's template.
- **Duplicate titles are reported once per group.** `title-duplicate` is one finding on the
  first page of each group of pages that share a title. With `--changed-only`, it goes on the
  first changed page. It names up to five other pages and how many more. When the pages
  share an H1 but their `<title>` tags differ, the message says so. The audit's
  duplicate-title items also list at most five pages.
- **`code-missing-language` covers rendered HTML.** On an HTML page, `<pre>` blocks without
  a language are one finding per page with a count, such as "1 of 3 code blocks have no
  language". Markdown blocks are still reported one by one, with their line.
- **`graph stats` names files.** Orphan pages, dead ends and hubs show the page's file, such
  as `docs/old-install.md`, instead of its route.
- **The `agent-ready` sample follows section size.** Sections get slots in proportion to
  their size first. Leftover slots then go to sections that have none, biggest first.
  Before, every top-level section got a slot first, so many one-page sections could take
  most of the sample.
- **The `llms-txt` check counts pages.** Its message gives distinct pages, nested
  `llms.txt` indexes and links to other sites separately. A page and its `.md` copy count
  once.
- **`links.external_per_host` is used.** It sets the most concurrent requests to one host
  for every request docsbot makes. Before, it was accepted but ignored, and the limit was
  always 2, which is still the default.
- **Decorative images.** `image-missing-alt` no longer reports an HTML image with
  `alt=""`, which WCAG allows for decorative images. A Markdown image with no alt text, and
  an HTML image with no `alt` attribute, are still reported.
- **Drafts.** Pages with `draft: true` are left out of `audit` and `graph`, as they aren't
  published.
- **Text from includes isn't duplication.** Pages that share text through an include no
  longer overlap in `audit` and `graph`.
- **Findings in included files.** A `content-todo` marker in an included file is reported
  once, in that file, instead of on each page that includes it. A link inside a template
  `{{ if }}` or `{{ with }}` block of an included file is reported as `info`: docsbot
  doesn't evaluate the condition, so the link may not render on the page where it fails.

### Fixed

- **Links to a page's Markdown copy.** Some sites publish a Markdown copy of each page, such
  as `/docs/index.md` for `/docs/`, and `llms.txt` files often link to those copies. In a
  local repository, such a link didn't resolve to its page, so `llms-txt-coverage` missed
  the pages listed that way. On opentelemetry.io it reported 1 of 1,194 pages listed; its
  `llms.txt` lists 19 of them. The link now resolves to the page.
- **Page size on live sites.** `page-size` and the audit's "pages over 50,000 characters"
  counted an HTML page's bytes, scripts and markup included. They now count the text of the
  page's main content.
- **Nested `llms.txt` indexes.** On a live site, docsbot now follows the `llms.txt` files
  that the top-level one links to on the same host, up to three levels deep and 200 files.
  Pages listed in any of them count toward `llms-txt-coverage` and are crawled.
- **Code block languages in HTML.** `data-language` on `<pre>` or `<code>` now sets the
  language. `data-lang` on `<code>` was read but never matched; it now works.
  `check`, `agent-ready` and the audit summary now count the same blocks: blocks that can
  declare a language. That means fenced Markdown blocks, AsciiDoc `----` blocks and `<pre>`
  elements.
- **Content types from URL paths.** A path rule matched anywhere in the URL, so a page under
  `/tutorials/dictate/how-to/` was a tutorial. Path segments are now matched whole, with
  words split at hyphens, and the path names the type of its deepest segment that names
  one: for that page, how-to. The title and the page's shape still count as before.
- **Audits of live sites.** A live site has no front matter, owners or git history, so the
  audit scored those as missing:
  - `content-types` isn't scored when no page has a type.
  - Metadata fields that no page has, other than `title` and `description`, are left out
    of the `metadata` score.
  - Owners are left out of `ownership-freshness`, which isn't scored when nothing is left.

  Each dimension's summary says what wasn't scored.
- **Listing pages in the duplication check.** An index page that repeats its entries' text,
  such as a changelog, no longer counts as duplication. An overlap is left out when one page
  links to the other, and either the other page is under its URL or the linking page is a
  landing page. The report gives the count as "listing overlaps left out".
- **Cross-link suggestions for copies.** Pages that overlap are no longer suggested as links
  to each other; `duplication` lists them.
- **Non-page URLs on live sites.** Responses that aren't HTML, such as JSON, XML, PDFs and
  images, were parsed as pages. They're now left out, and the progress output lists them.
- **A contradicting AFDocs diagnostic.** AFDocs' `markdown-partially-discoverable` diagnostic
  can say that HTML pages have no `llms.txt` directive, even when AFDocs' own
  `llms-txt-directive-html` check found one. docsbot now drops the diagnostic when that check
  found the directive on more than half the pages, and adds a warning that says so.
- **`agent-ready check --afdocs off` on a repository** no longer warns that AFDocs needs
  Node 22.
- **Links to `README.md`** resolve to the folder's `_index.md` or `index.md` when there is no
  README page, as site generators publish it.
- **Relative images on Hugo pages.** Hugo publishes `page.md` at `page/`, so a relative
  image that isn't next to the file is looked up from the page's URL, as a browser does.
- **Comment shortcodes.** Text in a Hugo `{{< comment >}}` or `{{% comment %}}` shortcode is
  no longer checked, so a `TODO` in a comment isn't reported.
- **External fragments that aren't element ids** are no longer checked: line and comment
  links (`#L10`, `#issuecomment-…`, `#diff-…`), text fragments (`#:~:text=…`), app state
  (fragments with `=` or `&`, or starting with `/` or `!`) and GitHub's `#readme`.
- **Hugo pages in folders without an `_index.md`** belong to the nearest section above, as in
  Hugo: they are under it in the navigation docsbot builds from folders, and on Docsy sites
  in its page list.

### Known limitations

- Nested `llms.txt` files are followed on live sites only, not in a local repository.
- `docsbot mcp serve` reads a local repository. It can't serve or check a live site.
- Commands that write files are not MCP tools: `graph build`, `graph view`, `graph export`,
  `agent-ready generate`, `convert` and `draft`.
- Anchors that a shortcode generates from data, such as a list rendered from a data file,
  are not seen, so links to them are reported as missing anchors.
- docsbot parses Markdown as written. Hugo replaces a paired shortcode such as
  `{{< tabpane >}}…{{< /tabpane >}}` before it renders the Markdown around it, so a list or
  heading around such a shortcode can parse differently in docsbot.
- docsbot doesn't evaluate template conditionals in included files. Headings inside them
  count as anchors on every page that includes the file.
- `links.relative` is not detected from the site's link render hook; set it by hand.
- A finding in a paragraph, such as `content-todo`, is reported at the paragraph's first
  line.
- `content-todo` doesn't search the items of a tight list (one without blank lines between
  items), and it does search inline code inside a paragraph. Both were so in v0.3.0.
- markdownlint's `enable-file` comment is not read.
- A Hugo site is recognized by a `hugo.toml`, `hugo.yaml` or `hugo.json` file, at the root or
  in `config/_default/`. A site with only a `config.toml` is not.
