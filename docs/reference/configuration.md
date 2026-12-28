---
title: Configuration reference
description: Every key in docsbot.yml, with its type, default and what it does.
---

# Configuration reference

docsbot reads its configuration from a YAML file. Every key is optional, and flags on the
command line override the file.

## Where docsbot looks

docsbot uses the first file it finds:

1. the file given with `-c` or `--config`
2. `docsbot.yml`, `docsbot.yaml` or `.docsbot.yml` in the current folder
3. the same names in the `SOURCE` folder (or the folder of a `SOURCE` file)

File paths inside the configuration (`vocabulary`, `check.schema`, `audit.tasks`,
`audit.query_log`) are relative to the configuration file.

[`docsbot.example.yml`](../../docsbot.example.yml) is a commented copy to start from.

Durations use Go syntax: `100ms`, `20s`, `5m`, `6h`.

## Top-level keys

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `base_url` | string | | live site for a local repo. Absolute links to it count as internal, and `agent-ready check` runs AFDocs against it. Flag: `--base-url` |
| `content_dir` | string | auto-detect | content root inside the repo. On Hugo sites: the source of the module mount whose target is `content` (for the default language), then `contentDir`, the default language's `contentDir`, `content/<default language>` and `content`. On Next.js sites (a `next.config.*` file): the repository root, so `docs/x.md` is served at `/docs/x`. On other sites: the first of `content/en`, `content`, `src/content`, `docs` … that holds pages. Flag: `--content-dir` |
| `routes` | map | none | published path of a folder in the content root, for generators that set routes in code, such as Astro content collections: `blog: /blogs` serves `blog/post.md` at `/blogs/post`. The longest matching folder wins; a page with `url` front matter keeps it. A key with `:name` parts is a pattern for file paths instead, and the value uses the same names: `"blog/posts/:year-:month-:day-:slug.md": /blog/:year/:month/:day/:slug/` serves `blog/posts/2024-05-01-launch.md` at `/blog/2024/05/01/launch/`. Patterns are tried before folders |
| `mounts` | list | | folders the site serves at a route that aren't in the content root, such as another repository's docs that a build step copies in. See [Mounts](#mounts) |
| `known_routes` | list | | routes the site publishes from something docsbot doesn't read, such as page components: `[/download/, /webtools/**]`. Links to them aren't broken. Next.js app routes are found without it |
| `static_dirs` | list | | extra folders searched for images and downloads, for example `[static, public]` |
| `include_dirs` | list | | extra folders, relative to the repo root, searched for included files. See [Includes](#includes) |
| `include_shortcodes` | map | | project shortcodes that wrap an include, to the file they include. See [Includes](#includes) |
| `nav_file` | string | auto-detect | navigation source: `mkdocs.yml`, `SUMMARY.md`, `sidebars.json` or a YAML list, relative to the repo root |
| `anchor_style` | string | from the generator | heading anchor style: `github`, `mkdocs`, `sphinx`, `kramdown` |
| `mdx_link_props` | list | `[href, to]` | JSX props that hold link targets in MDX |
| `vocabulary` | string | | controlled vocabulary and alias file ([format](file-formats.md#vocabulary)), used by `check`, `graph`, `audit` and `draft` |
| `include` | list | `[]` | globs of pages to keep, relative to the content root. Flag: `--include` (added to the list) |
| `exclude` | list | `[]` | globs of pages to skip. Flag: `--exclude` (added to the list) |
| `max_pages` | int | `2000` | stop after this many pages. On a live site, this counts the URLs fetched, level by level from the sitemap, `llms.txt` and the start page, so each run reads the same ones. The report says when a run stopped here. Flag: `--max-pages` |
| `follow` | bool | `true` | live sites: also crawl links beyond `llms.txt` and the sitemap. Flag: `--no-follow` |
| `concurrency` | int | `8` | maximum concurrent HTTP requests. Flag: `--concurrency` |
| `delay` | duration | `100ms` | minimum gap between requests to one host. Flag: `--delay` |
| `timeout` | duration | `20s` | per-request timeout. Flag: `--timeout` |
| `user_agent` | string | `docsbot/<version> (+docs link checker)` | User-Agent header for HTTP requests. The default names the version you run |
| `cache_dir` | string | `<user cache dir>/docsbot` | HTTP cache folder |
| `cache_ttl` | duration | `6h` | how long cached responses are reused. Flag: `--no-cache` turns the cache off |

## Mounts

A site may serve folders that aren't in its content root: prometheus.io, for example, copies
the `docs/` folder of two other repositories to `/docs/prometheus/latest/` and
`/docs/alerting/latest/` when it builds. Without them, every link into those routes is
broken. `mounts` publishes each folder's pages at its route. The folder is either a local
path, a checkout you make, or a folder of a git repository at a ref, which docsbot fetches.

| Key | Type | Description |
| --- | --- | --- |
| `source` | string | the folder, relative to the repository root or absolute: `../lumen-agent/docs` |
| `repo` | string | instead of `source`: a git repository, as an `https://`, `ssh://` or `file://` URL or `git@host:owner/repo` |
| `ref` | string | with `repo`: the branch, tag or commit the site builds from: `v3.2.0` |
| `path` | string | with `repo`: the folder in the repository: `docs`. Default: all of it |
| `route` | string | where its files are published: `/docs/agent/latest/` |
| `skip` | list | globs, relative to `source`, of files the build leaves out: `[index.md]` |
| `root_links` | string | where a link that starts with `/` in these pages points, when the build sends such links to the file in the other repository: `https://github.com/lumen/agent/blob/main/`. Such links are then external |

```yaml
mounts:
  - source: ../lumen-agent/docs
    route: /docs/agent/latest/
    skip: [index.md]
    root_links: https://github.com/lumen/agent/blob/main/
  - repo: https://github.com/lumen/alerts
    ref: v0.35.1
    path: docs
    route: /docs/alerting/latest/
```

**Mounts with `repo`.** docsbot fetches only that folder, at that ref, with a shallow git
fetch (`git` must be installed), into `cache_dir`. The next run within `cache_ttl` uses the
cache; `--no-cache` fetches it again, which a branch needs to pick up new commits.
`check --offline`, and `mcp serve` without `--network`, never fetch: they use the cache,
and stop with an error when the folder isn't there. git never asks for a password, so a
private repository fails rather than waiting; it uses the credentials git already has.
Findings name the files by repository, ref and path
(`github.com/lumen/alerts@v0.35.1/docs/config.md`), and the run summary gives the commit
each folder was read at and whether it came from the cache.

A page of the content root at the same route wins. Images and other files in the folder
resolve as the site serves them. A mount whose folder doesn't exist is noted in the run
summary, and links into its route aren't checked. Findings on mounted pages name the file
by its path from the repository root (`../lumen-agent/docs/config.md`), or its absolute
path for an absolute `source`.

**Next.js sites.** A site with a `next.config.*` file is read from the repository root.
Markdown files at the top of the repository (`README.md`, `CONTRIBUTING.md` and guides for
contributors), a `README.md` in any folder, and Markdown under `src`, `app`, `pages`,
`components`, `lib`, `scripts` and `public` aren't pages: the site's code imports them or
GitHub shows them. The routes its page components publish (`app/**/page.tsx`,
`src/app/**/page.tsx`, `pages/**`) are link targets; route groups (`(marketing)`) add
nothing to the route, `_private` folders are left out, and a route with a `[segment]` takes
it from data, so it is left to the pages that fill it in.

## links

Settings for link checking, used by `check`, `links` and wherever links are resolved.

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `links.external` | bool | `true` | check external URLs. `false` is the same as `--offline` every time |
| `links.exclude_urls` | list of regex | | URLs never fetched, for example `^https://(www\.)?linkedin\.com/` |
| `links.ignore_hrefs` | list of regex | | raw hrefs to skip entirely, for example render-hook shorthands such as `^g$` |
| `links.external_anchors` | bool | `false` | also verify `#fragments` on external pages. Flag: `--external-anchors` |
| `links.max_redirects` | int | `10` | redirects followed before giving up |
| `links.fail_on` | list | `[broken, broken-anchor]` | accepted, but not used by any command at present. Use `check.fail_level` and `check.rules` |
| `links.external_per_host` | int | `2` | most concurrent requests to one host, for every request docsbot makes. Lower it for hosts that throttle, such as GitHub |
| `links.ignore_fragments` | list of regex | | `#fragments` never checked, on internal and external links: anchors a script adds in the browser, for example `^type-` |
| `links.rewrite` | list | | changes links before they are resolved, as a site's link render hook does. See below |
| `links.relative` | string | `file` | how a relative link that names no file (`../`, `../install/`) resolves: `file` from the source file's folder first, then from the published page; `url` from the published page first, as a browser does. See below |
| `links.skip_pages` | list | | globs of pages, relative to the content root, whose links the project doesn't maintain. Their link findings are reported as `info` |
| `links.skip_older_than` | list | | pages whose link findings are reported as `info` once their front matter `date` is older than an age: entries of `pages` (a glob, as in `skip_pages`) and `days`. See below |
| `links.project_policy` | bool | `true` | follow the project's own link-check configuration. See below |
| `links.redirects` | list | | redirect rules the site serves that docsbot can't read from a file, such as rules a template writes, in the `_redirects` format: `/docs/latest/* /docs/2.23/:splat 302`. Links they match are `link-redirect`, not `link-missing-file` |
| `links.cache_file` | string | | the project's link-check cache, relative to the repository root, for `link-cache-stale`, when it isn't at a usual path. lychee's caches and htmltest's `refcache.json` are found on their own |

**`links.rewrite`.** Each entry has a `match` regex, a `replace` string (`${1}` for a group)
and optional `pages` globs, relative to the content root, that it applies to. With no
`pages`, it applies to every page. For example, for a render hook that turns `/spec/` links
in the collector docs into links to the spec pages:

```yaml
links:
  rewrite:
    - match: '^/spec/'
      replace: '/docs/specs/otel/'
      pages: ['docs/collector/**']
```

A link to a `README.md` needs no rewrite: when there is no such page, it resolves to the
folder's `_index.md` or `index.md`.

**`links.skip_older_than`.** For a policy of not updating old blog posts, such as "posts
over a year old are not updated":

```yaml
links:
  skip_older_than:
    - pages: 'blog/**'
      days: 365
```

The age is counted from the time of the run, from front matter `date` (or `publishDate`). A
page with no date is checked as usual.

**`links.relative`.** Hugo publishes `page.md` at `page/`, so a browser resolves `../` on it
to the page's own section, while the file's folder's parent is one level higher. Which one
readers get depends on the site's link render hook. Set `url` when the hook leaves relative
links as written, as opentelemetry.io's does. Links to files such as `../install.md` still
resolve from the file's folder.

**`links.project_policy`.** docsbot reads the project's own link-check settings:

- `exclude` in `lychee.toml`, `.lychee.toml` or `lychee.base.toml`, and `IgnoreURLs` in
  `.htmltest.yml`: links that match are not checked.
- `exclude_path` in the lychee files, `IgnoreDirs` in `.htmltest.yml` (matched against the
  page's published path), and `link_check_exclude_path` front matter (as on
  opentelemetry.io): link findings on the pages they match are reported as `info`, and the
  message names the setting.
- htmltest's cache, `refcache.json` (in `tmp/.htmltest/`, `data/` or `static/`), is read for
  `link-cache-stale` when the repository has an htmltest config.

`false` turns both off.

## Includes

docsbot reads an included file into the page that includes it. Its headings count as the
page's anchors, and its links are reported in the included file. They resolve from the
including page, except in MDX imports, which resolve from their own folder as Docusaurus
does.
It recognizes `{{% include "file" %}}`, `{{< readfile file="file" >}}` (quoted or not), MDX
imports and MkDocs snippets, and looks the file up in this order:

1. the page's folder (unless the path starts with `/`)
2. the content root, then the repo root
3. for an include shortcode whose path doesn't start with `/` or `.`, the `_includes`
   folder of the page's folder and of each folder above it, as opentelemetry.io's `include`
   shortcode does
4. each folder in `include_dirs`

`include_shortcodes` is for project shortcodes that include a file themselves. On
opentelemetry.io, `{{% docs/languages/exporters/intro %}}` includes `exporters/intro.md`:

```yaml
include_shortcodes:
  docs/languages/exporters/intro: exporters/intro.md
```

The file is looked up as an include shortcode's argument is. A link inside a template
`{{ if }}` or `{{ with }}` block of an included file renders on some pages only, so its
findings are `info`. Text from includes doesn't count as duplication in `audit` and
`graph`: it is written once.

## check

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `check.fail_level` | string | `error` | lowest severity that exits `1`: `error`, `warning`, `info`, `off`. Flag: `--fail-level` |
| `check.rules` | map | | rule ID to severity (`error`, `warning`, `info`, `off`). See the [rules reference](rules.md). Flag: `--rule` |
| `check.schema` | string | | JSON Schema (in JSON or YAML) that front matter must match |
| `check.todo_patterns` | list of regex | `TODO`, `FIXME`, `TBD`, `XXX`, `lorem ipsum`, `[PLACEHOLDER]`, `[INSERT …]` | patterns for `content-todo`. Replaces the defaults. Code blocks are not searched |
| `check.entry_pages` | list | | page routes allowed to have no inbound links, for example `[/]`. The graph, `audit` and `agent-ready check` also start click depth from the first that exists when the site has no page at `/` and `/` doesn't redirect to one |
| `check.renames` | string | | rename map file (old and new component names by kind) for the `deprecated-name` rule, relative to the config file. Build it with `docsbot renames build`. Flag: `--renames` |
| `check.baseline` | string | | file of known findings, relative to the config file: a run reports and fails on new ones only. Write it with `docsbot check --write-baseline`. See [Start with a baseline](../solutions/check.md#start-with-a-baseline). Flag: `--baseline` |
| `check.code_validators` | list | | commands that validate code examples, for the `code-example-invalid` rule. They run only with `--validate-examples`. See below |
| `check.repo_docs` | list | `[README.md, CONTRIBUTING.md, AGENTS.md]` | files at the repository root that describe the repository. On a run of the whole repository, their links within the repository are checked as GitHub shows them, and the paths they name in inline code must exist (`path-missing`). Their external links aren't fetched. A file that is also a page of the site is checked as a page. `[]` turns this off |
| `check.scope` | map | | findings that are out of scope: `tracked` (the work is tracked in another issue) and `decide` (a maintainer has to decide). They are reported as `info`, in lists of their own. See below |

```yaml
check:
  fail_level: error
  rules:
    page-orphan: warning
    content-todo: off
  schema: frontmatter.schema.json
  todo_patterns: ['\bTODO\b', '\bTBD\b']
  entry_pages: [/, /changelog]
  renames: renames.yaml
```

**`check.renames`.** The file lists old names by kind, as `docsbot renames build` writes it:

```yaml
renames:
  exporter:
    otlp: otlp_grpc
    otlphttp: otlp_http
  processor:
    k8sattributes: k8s_attributes
```

**`check.code_validators`.** Each validator takes the examples in some languages and runs a
local command on each one. An example the command rejects (it exits non-zero) is reported
with the command's error. No shell runs the command, and it runs in the repository root. A
command given as a path, such as `./bin/validate`, is relative to the config file; a bare
name is looked up on `PATH`.

Validators run only where a finding can come of them: not when `code-example-invalid` is off
(or left out by `--only`) and there is no rename map, and with `--changed-only` only on the
changed files. An example in an included file is validated once and reported in that file.

| Key | Description |
| --- | --- |
| `name` | label in findings (default: the command's name) |
| `langs` | code block languages, for example `[yaml, yml]` (default with `prepare: collector`: `yaml`, `yml`) |
| `match` | regex: only examples that contain it |
| `skip` | regex: examples that contain it are not validated, for fragments and placeholders |
| `command` | the command. `{file}` is the example's file; without it, the example is passed on standard input |
| `timeout` | per example, for example `30s` (default) |
| `prepare` | `collector` to validate a minimal OpenTelemetry Collector config built from each example, as a person checking it by hand would. See below |

```yaml
check:
  renames: renames.yaml
  code_validators:
    - name: otelcol-contrib 0.167.0
      prepare: collector
      command: otelcol-contrib validate --config=file:{file}
```

With `prepare: collector`, docsbot:

- takes the config from the example, from its `config:` key (Helm chart values), or from
  `spec.config` (an `OpenTelemetryCollector` resource);
- puts a bare snippet of one component's settings under its section, when the component's
  kind is known from the rename map or from the other examples on its page;
- leaves out components and pipelines that Helm chart values set to `null`, as the chart
  removes them;
- uses the commented-out lines when the example holds no config of its own;
- drops the components a pipeline names that the example leaves out, and adds the `nop`
  receiver or exporter where a pipeline would have none, so every component the example
  defines is checked.

An example that is not a Collector config, or that doesn't parse (placeholders such as
`...`), is left out and counted in the run summary. So is YAML in another format that uses
some of the same keys: a builder manifest, `otelcol components` output, an SDK configuration
file (`file_format:`) or a `serverless.yml`. A top-level key that misspells one of the
Collector's own, such as `services:`, is kept for the validator to report. Collector sections written beside a Helm
chart's `config:` key, instead of under it, are reported without running the command.

A failing example that reads environment variables (`${env:NAME}` or `${NAME}`, without a
default) that weren't set when docsbot ran says so: the validator saw them empty, which may
be why it failed. Set them where docsbot runs.

Some failures depend on where the validator runs, not on the example. Some components
validate only on their own platform, such as the OBI receiver on Linux and the Windows
performance counters receiver on Windows. Others need a feature gate, which you can add to the
command (`--feature-gates=...`). Run the validator where the docs' readers run the
Collector, for example in a Linux CI job.

With a rename map, each YAML example that uses old names is validated twice, with the old
names and with the new ones, and its `deprecated-name` findings say which pass. With
`prepare: collector`, the new names go into the minimal config. Without it, docsbot replaces
each old name where the example writes it, at the positions that make it a component.

**`check.scope`.** Some findings are real but are not the change you are making: the work is
tracked in another issue, or a maintainer has to decide what to do. List them here and they
are reported as `info`, with the reason at the end of the message. The text format lists
them under their own headings, after the findings in scope, and `-f issue` leaves them out.

| Key | Description |
| --- | --- |
| `tracked` | entries of `pages` (globs relative to the content root, as in `links.skip_pages`), `rules` (rule IDs or groups; default: every rule) and `issue`, the issue the work is tracked in. Required |
| `decide` | entries of `pages`, `rules` and `reason`, what a maintainer has to decide. Required |

```yaml
check:
  scope:
    tracked:
      - pages: [docs/zero-code/obi/**]
        rules: [deprecated-name]
        issue: https://github.com/example/docs/issues/123
    decide:
      - pages: [community/end-users/**]
        reason: the page describes a real organisation
```

Findings on pages the project's own link checker skips (see `links.project_policy`) are out
of scope by the same rule.

## versions

For a site that keeps a copy of its docs for each version, such as `docs/v2/2.23/` and
`docs/v2/2.22/`.

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `versions.folders` | list | | globs, relative to the content root, of the folders that each hold one version: `[docs/v1/*, docs/v2/*]`. A version is named after its folder |
| `versions.current` | list | every version | the versions readers use now, by folder name: `[_dev, "2.23"]`. Needs `folders` |
| `versions.latest` | list | | the latest release of each product the examples install or run, for `version-outdated`: entries of `name`, `version` and `oldest` |
| `versions.published` | list | | the versions the site serves, when a run reads only some: entries of `route`, with a `:version` part, and `versions`. See below |

With `folders`:

- a finding that repeats in several versions (the same rule, target and message, with the
  version taken out) is reported once, in a current version, or the newest one if none is
  current, and the message lists the others;
- a finding only in versions that aren't current is `info`, out of scope, and the message
  names the version;
- pages titled the same in different versions aren't `title-duplicate`;
- `audit`, `graph` and `agent-ready check` leave out the versions that aren't current.

A name in `current` that no folder has is reported in the run summary. Quote version
numbers, so that YAML reads `"2.20"` as text, not as the number 2.2.

**`versions.latest`.** `name` is the product as it is written next to a version number:
`lumen` matches `lumen-1.4.0`, `lumen:1.4.0`, `lumen v1.4.0` and
`lumen/releases/download/v1.4.0`. `version` is the latest release, and `oldest` the oldest
one examples should use; the default is the first release of the latest one's major version
(`3.0.0`), or the latest release itself for `0.x`. Older versions in code blocks, inline
code and links are reported, except in versions of the docs that aren't current.

```yaml
versions:
  folders: [docs/v1/*, docs/v2/*]
  current: [_dev, "2.23"]
  latest:
    - name: lumen
      version: 3.2.0
```

**`versions.published`.** A site may serve many versions of a set of docs while the
repository, or the run, holds one: prometheus.io serves `/docs/prometheus/3.17/`,
`/docs/prometheus/2.55/` and others, built from another repository. For a link to a route
under `route` in a version no page of the run is in:

- a version in `versions` is served, but not read: `link-other-version` (info);
- any other version is no longer served: `link-missing-file`, and the message names the
  version and the ones that are served.

```yaml
versions:
  published:
    - route: /docs/agent/:version/
      versions: [latest, "3.17", "3.16", "2.55"]
```

`sitemap` reads the versions from the site's sitemap instead, or as well: the version part of
every URL it lists under `route`, following a sitemap index on the same host. It is fetched
and cached as a mount with `repo` is. A site may serve versions its sitemap leaves out, as
prometheus.io does, so list those in `versions` too: a link to a version in neither is
reported as broken.

```yaml
versions:
  published:
    - route: /docs/agent/:version/
      sitemap: https://lumen.example.com/sitemap.xml
      versions: ["2.55"]   # served, but not in the sitemap
```

On a live site, `versions.folders` and the routes of `versions.published` are matched
against URL paths (`docs/agent/*`), so the copies of a page in each version are grouped as
they are for a repository, and `current` works the same way. A live run doesn't need
`folders` for `current` when `published` is set.
## audit

Settings for `audit` (structure and findability) and `agent-ready check`.

### Structure and findability

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `audit.tasks` | string | | reader tasks file ([format](file-formats.md#tasks-file)). Flag: `--tasks` |
| `audit.query_log` | string | | search query log, CSV ([format](file-formats.md#query-log)). Flag: `--query-log` |
| `audit.required_metadata` | list | `[title, description]` | front matter every page must have |
| `audit.recommended_metadata` | list | `[tags, owner]` | front matter every page should have |
| `audit.max_clicks` | int | `3` | most clicks from the entry page before a page counts as hard to reach |
| `audit.search_top_k` | int | `3` | a search succeeds when an expected page is in the top K results |
| `audit.stale_days` | int | `365` | pages not changed in this many days count as stale |
| `audit.max_nav_children` | int | `15` | most entries in one navigation menu |
| `audit.max_nav_levels` | int | `3` | deepest navigation level |
| `audit.short_words` | int | `100` | pages under this many words are short (landing pages excepted) |
| `audit.long_words` | int | `3000` | pages over this many words are long |
| `audit.max_section_words` | int | `600` | sections over this many words need a subheading |
| `audit.templates` | map | see below | content type to template. Replaces the default for each type given |
| `audit.weights` | map | see below | dimension to weight. Merged with the defaults |

**`audit.templates`.** Each content type (`tutorial`, `how-to`, `reference`,
`explanation`, `landing`) can require:

| Key | Type | Description |
| --- | --- | --- |
| `required_headings` | list of regex | headings that must be present, matched case-insensitively |
| `steps` | bool | a numbered list or step headings |
| `structured` | bool | a table, definition list or code block |
| `min_links` | int | at least this many links to other pages |

The defaults:

```yaml
audit:
  templates:
    how-to: {steps: true}
    tutorial:
      steps: true
      required_headings: ["prerequisites|before you (begin|start)|requirements|what you('ll)? need"]
    reference: {structured: true}
    landing: {min_links: 3}
```

**`audit.weights`.** Defaults:

| Part | Dimension: weight |
| --- | --- |
| Structure | `content-types`: 1, `templates`: 1.5, `titles-headings`: 1, `page-shape`: 1, `metadata`: 1.5, `duplication`: 1, `terminology`: 1, `navigation`: 1, `ownership-freshness`: 0.5, `urls`: 0.5 |
| Findability | `click-paths`: 1.5, `search`: 2, `query-log`: 1, `discovery-metadata`: 1, `cross-linking`: 1 |

Set a weight to `0` to leave a dimension out of the score.

### Agent readiness

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `audit.afdocs` | string | `auto` | run AFDocs: `auto` (when `npx` is available), `on`, `off`. Flag: `--afdocs` |
| `audit.afdocs_cmd` | string | `npx -y afdocs@0.23` | command that runs AFDocs |
| `audit.afdocs_weight` | float | `0.6` | share of the overall score that comes from AFDocs, 0 to 1 |
| `audit.fail_under` | int | `0` | exit `1` when the overall score is lower. Flag: `--fail-under` |
| `audit.max_page_chars` | int | `50000` | pages longer than this are flagged as too large for agents |
| `audit.max_depth` | int | `4` | most clicks from the entry page for docsbot's click-depth check |

The entry page is the live start URL, the page at `/`, the page `/` or `/docs/` redirects
to, the first of `check.entry_pages` that exists, or the index page at the top of the
content. With none of these there is no entry page: click depth is skipped, and the report
says to set `check.entry_pages`.

## graph

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `graph.db` | string | `docsbot-graph.db` | SQLite file for the graph. Flag: `--db` |
| `graph.repository` | string | the repo folder name | repository name in the graph |
| `graph.commands` | list | detected from code blocks | your product's command-line names, for example `[lumen]` |
| `graph.content_types` | map | | glob to content type, when front matter and the heuristics are wrong |
| `graph.similarity` | bool | `true` | add inferred `related-to` and `overlaps-with` edges |
| `graph.related_threshold` | float | `0.35` | TF-IDF cosine similarity for `related-to` |
| `graph.overlap_threshold` | float | `0.5` | share of five-word sequences shared with another page for `overlaps-with` |
| `graph.max_related` | int | `3` | `related-to` edges per page |

## draft

Settings for `draft write` and the model used by `agent run` and `agent eval`.

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `draft.template` | string | built-in | Markdown template ([format](file-formats.md#draft-template)). Flag: `--template` |
| `draft.provider` | string | `none` | `none`, `ollama`, `openai` (any OpenAI-compatible server) or `anthropic`. Flag: `--provider` |
| `draft.model` | string | | model name. Required for `ollama` and `openai`; `anthropic` defaults to `claude-opus-5-5`. Flag: `--model` |
| `draft.endpoint` | string | `http://localhost:11434` for `ollama` | base URL. Required for `openai`, for example `http://localhost:8080/v1`. Flag: `--endpoint` |
| `draft.api_key_env` | string | | environment variable holding the API key. For `anthropic`, the SDK falls back to `ANTHROPIC_API_KEY` |
| `draft.allow_remote` | bool | `false` | must be `true` to send source passages to an endpoint off this machine. Always needed for `anthropic`. Flag: `--allow-remote` |
| `draft.timeout` | duration | `5m` | per request to the model |

## agent

Settings for `agent run`, `agent eval` and `agent approve`. The model is the `draft`
section's provider.

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `agent.out` | string | `drafts/agent` | run folder; never inside the docs. Flag: `--out` |
| `agent.max_drafts` | int | `3` | groups drafted per run, highest priority first. Flag: `--max-drafts` |
| `agent.min_score` | int | `80` | evaluation gate, 0–100. Flag: `--min-score` |
| `agent.judge` | bool | `false` | also score drafts with the model. Flag: `--judge` |
| `agent.min_judge` | int | `3` | lowest judge score allowed per criterion, 1–5 |
| `agent.mcp` | list | `[]` | MCP servers for product context; see below |

### agent.mcp

Each entry is one server, either stdio (`command`) or Streamable HTTP (`url`).

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `name` | string | | name used in citations |
| `command` | list | | stdio server: program and arguments |
| `url` | string | | Streamable HTTP server |
| `tool` | string | first tool whose name contains `search` | tool to call |
| `query_arg` | string | `query` | argument that takes the query |
| `args` | map | | fixed arguments sent with every call |
| `env` | map | | extra environment variables for a stdio server |
| `header_env` | map | | HTTP header name to the environment variable that holds its value |
| `allow_remote` | bool | `false` | needed for a server off this machine, because queries name your product's flags and settings |
| `max_results` | int | `5` | passages kept per query |

```yaml
agent:
  mcp:
    - name: product-kb
      command: [docsbot, mcp, serve, --no-repo, --kb, ../product-kb]
    - name: api-catalog
      url: https://mcp.example.com/mcp
      allow_remote: true
      header_env: {Authorization: CATALOG_TOKEN}
      tool: search
      query_arg: query
      max_results: 5
```
