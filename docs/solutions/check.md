---
title: Check links, structure, front matter and examples
description: Find broken links and anchors, missing images, orphan pages, heading problems, invalid front matter, outdated or invalid code examples and unreviewed drafts, with file and line for each.
---

# Check links, structure, front matter and examples

`docsbot check` validates a docs set and reports each problem as a finding with its file,
line, severity and a hint. It never edits files.

Use it before a release, on every pull request, or after a migration, to catch:

- links to pages, files or `#sections` that do not exist, including links that only work on
  case-insensitive file systems (macOS, Windows) and break on Linux
- external URLs that return 404, redirect permanently or time out
- missing images and images without alt text
- pages nothing links to, navigation entries that point nowhere, two files publishing to
  the same URL
- skipped heading levels, empty headings, more than one H1, duplicate titles
- front matter that does not parse or does not match your JSON Schema
- tags outside your controlled vocabulary
- leftover `TODO`, `FIXME` and placeholder markers
- code examples and text that still use a component's old name after a rename
- configuration examples that the real tool rejects
- links the project's link cache records as passing that fail today
- drafts marked ready while their claims are still unverified

## Check a repository

```bash
docsbot check                  # the current folder
docsbot check docs             # a folder
docsbot check docs/guide/install.md     # one file
docsbot check https://docs.example.com  # a live site
```

On a local repository, links resolve the way readers follow them: relative to the file,
from the site root, as pretty URLs, and as full URLs to `base_url`. Navigation comes from
`mkdocs.yml`, `SUMMARY.md`, Docusaurus sidebars or the folder structure.

On a live site, docsbot reads `llms.txt`, then the sitemaps listed in `robots.txt`, then
follows internal links up to `--max-pages`. If there are more pages than that, the run
summary says that it stopped at the limit. docsbot waits 100 ms between requests to a host,
makes at most eight at a time and two to one host (`links.external_per_host`), honours
`Retry-After` on `429`, and caches responses on disk for six hours.

Some sites answer a page that needs sign-in with `200` and a sign-in page. docsbot doesn't
sign in. A page of at most 200 words that redirects to a sign-in address (such as
`/login`), asks the reader to sign in ("Please sign in to continue", a password field), or
has the same text about signing in as two or more other pages needs sign-in. docsbot
doesn't check it, and doesn't report links to it or to its anchors. The run summary says
how many pages need sign-in and lists the first few, for example
`5 pages need sign-in; not scored`; the JSON report lists them all in `need_sign_in`. To
check those pages, check the docs' source repository.

A Next.js site can answer a missing page with `200` and its not-found page, a soft 404.
docsbot treats it as missing: it isn't checked as a page, and a link to it is a
`link-missing-file` error, as a link to a page that returns `404` is. The run summary says
how many there are, and the JSON report lists them in `soft_not_found`.

docsbot doesn't run JavaScript. A page whose HTML has a script but no text, image or video
where its content goes is drawn in the browser, so docsbot can't check it. It doesn't report
links to that page or to its anchors. The run summary says
`3 pages have no content without JavaScript; not scored`, for example, and the JSON report
lists them in `needs_javascript`. To check those pages, check the docs' source repository.

## Hugo and Docsy sites

docsbot reads a Hugo site's configuration (`hugo.toml`, `hugo.yaml` or `hugo.json`, at the
root or in `config/_default/`) and checks the site Hugo builds, not only the content folder:

- **Module mounts.** Folders mounted into `content` are read at their published path,
  including folders outside the content root. When a mounted folder doesn't exist yet,
  because a build step creates it, docsbot says so, and neither its pages nor links into
  them are checked. Run the build step first to include them. Static mounts are searched for
  images.
- **Languages.** Mounts for other languages are left out, and links to other languages'
  pages, such as `/zh/`, resolve to them.
- **Redirects.** A link to a path that a redirect serves is a `link-redirect`, not a missing
  page. See [`link-redirect`](../reference/rules.md#links) for where redirects are read
  from.
- **Relative links.** Hugo publishes `page.md` at `page/`. A relative image that isn't next
  to the file is looked up from the page's URL. For relative page links, see
  [`links.relative`](../reference/configuration.md#links).
- **Includes.** Included files are read into the page, from the `_includes` folders above
  it too. See [Includes](../reference/configuration.md#includes).
- **Comments.** Text in a `{{< comment >}}` or `{{% comment %}}` shortcode is not checked.
- **Docsy.** The child-page list Docsy writes on a section page counts as links to those
  pages, so they aren't orphans.

docsbot also follows the project's own link-check settings: links that the lychee
configuration excludes are not checked, and link findings on pages it skips (lychee
`exclude_path`, `link_check_exclude_path` front matter) are `info`. See
[`links.project_policy`](../reference/configuration.md#links).

It reads the project's link cache too (`link-cache.jsonc`, `link-cache.json` or
`.lycheecache`). A link that fails live but that the cache records as passing is reported as
`link-cache-stale`: the project's own check won't catch it until the entry expires.

If the project doesn't update old blog posts, say so with
[`links.skip_older_than`](../reference/configuration.md#links): link findings on pages older
than the age you set, by their front matter `date`, are `info`.

## Narrow the run

| To | Use |
| --- | --- |
| Skip external URLs | `--offline` |
| Run only some rule groups | `--only links,images` (groups: `links`, `images`, `structure`, `metadata`, `examples`, `drafts`) |
| Check links and images only | `docsbot links docs` (the same as `--only links,images`) |
| Report only files a branch changed | `--changed-only --base origin/main` |
| Skip pages | `--exclude "drafts/**"` or `exclude` in the config |
| Check `#fragments` on external pages too | `--external-anchors` |

`--changed-only` still reads the whole site, so a changed page that links to an unchanged
one is checked correctly; it only filters what is reported.

## Start with a baseline

Docs that were never checked can have hundreds of findings. To stop new ones without fixing
the old ones first, record what is there, and commit the file:

```bash
docsbot check docs --offline --write-baseline docsbot-baseline.json
```

Then set it in `docsbot.yml`, or pass `--baseline docsbot-baseline.json`:

```yaml
check:
  baseline: docsbot-baseline.json
```

A run now reports, and fails on, only the findings that aren't in the file. The run summary
says how many are, and `-f json` lists them under `baseline`. When you fix some, the summary
says so: write the baseline again to drop them.

Write the baseline with the flags your CI uses. One written with `--offline` has no external
links, so a run without `--offline` reports those as new.

docsbot compares a finding's rule, page and link target or line text, not its line number. So
editing a page doesn't bring old findings back, but changing the line a finding is on does. A
finding that covers several pages, such as `title-duplicate`, stays known when another page
joins them.

## Change severities and the fail level

Every rule has a default severity: `error`, `warning` or `info`. Change one for a run:

```bash
docsbot check --rule page-orphan=off --rule content-todo=info
```

Or for the project, in `docsbot.yml`:

```yaml
check:
  fail_level: warning    # exit 1 on warnings too
  rules:
    page-orphan: off
    link-not-in-nav: info
```

`--fail-level` (or `check.fail_level`) is the lowest severity that makes docsbot exit `1`.
Set it to `off` to report without ever failing. The [rules reference](../reference/rules.md)
lists every rule.

## Check code examples after a rename

When a project renames components, as the OpenTelemetry Collector did with `otlp` to
`otlp_grpc`, its docs keep the old names in examples and in text. Build a rename map from the
components' `metadata.yaml` files and check with it:

```bash
docsbot renames build ../opentelemetry-collector ../opentelemetry-collector-contrib -o renames.yaml
docsbot check --only examples --renames renames.yaml
```

A YAML key is reported as `deprecated-name` only where its position makes it a component:
under `receivers`, `exporters` and the other sections, or in a pipeline. `protocols: otlp:`
under a receiver is a setting, not the `otlp` exporter, and isn't reported. In text, inline
code is reported where the words around it say its kind ("the `otlp` exporter"), and so are
Mermaid diagram labels.

To find out whether an example works, with its old names or its new ones, add a code
validator that runs the real tool:

```yaml
check:
  renames: renames.yaml
  code_validators:
    - name: otelcol-contrib 0.167.0
      prepare: collector
      command: otelcol-contrib validate --config=file:{file}
```

```bash
docsbot check --only examples --validate-examples
```

An example the tool rejects is reported as `code-example-invalid`, with the tool's error. Each
`deprecated-name` finding then says whether the old names pass and whether the new ones do, so
you know which examples are safe to rename. Validators run local commands, so they run only
with `--validate-examples`, never from a config file alone. See
[`check.code_validators`](../reference/configuration.md#check).

## Validate front matter

Point `check.schema` at a JSON Schema (written in JSON or YAML) and every page's front
matter is validated against it; failures are reported as `frontmatter-schema`:

```yaml
check:
  schema: frontmatter.schema.yaml
```

```yaml
# frontmatter.schema.yaml
type: object
required: [title, description]
properties:
  title: {type: string, minLength: 5}
  description: {type: string, maxLength: 160}
  tags: {type: array, items: {type: string}}
```

To keep tags consistent, add a [vocabulary file](../reference/file-formats.md#vocabulary)
and set `vocabulary: vocab.yaml`. Tags that are aliases (`k8s` for `Kubernetes`) or not in
the list are reported.

## Output formats

| Format | Use it for |
| --- | --- |
| `text` (default) | reading in a terminal |
| `json` | scripts and dashboards |
| `github` | annotations on pull request lines in GitHub Actions |
| `sarif` | GitHub code scanning and other SARIF viewers |
| `junit` | CI systems that show test reports |
| `issue` | GitHub issues, with the fields of the repository's docs issue form |

```bash
docsbot check -f sarif -o docsbot.sarif
docsbot check --only links -f issue -o issues.md
```

Every format says what was checked: the docsbot version, the commit, the command, the pages
read, and how many external URLs were fetched live, came from docsbot's cache or were skipped,
and why. Each finding carries an excerpt of the line it is on. Someone who reads the report
later can reproduce it.

## Keep findings out of scope

Some findings are real but are not the change you are making: the work is tracked in another
issue, or a maintainer has to decide. List them in
[`check.scope`](../reference/configuration.md#check) and they are reported as `info`, under
headings of their own, so they don't fail the run or end up in the issues `-f issue` writes:

```yaml
check:
  scope:
    tracked:
      - pages: [docs/zero-code/obi/**]
        issue: https://github.com/example/docs/issues/123
    decide:
      - pages: [community/end-users/**]
        reason: the page describes a real organisation
```

## Common problems

**Too many external link failures.** Some sites refuse automated requests (LinkedIn,
some CDNs). Those are reported as `link-external-unverified` at `info` severity. Skip them
entirely with `links.exclude_urls`.

**Links that a site generator rewrites.** Render hooks and shortcodes sometimes use
shorthand hrefs. Skip them with `links.ignore_hrefs`, a list of regular expressions
matched against the raw href.

**Pages reported as orphans that are meant to be entry points.** List their routes in
`check.entry_pages`.

**Anchors a script adds.** Some anchors exist only after a script runs in the browser.
List them in `links.ignore_fragments`, for example `^type-`. External fragments that aren't
element ids are never checked: line and comment links (`#L10`, `#issuecomment-…`,
`#diff-…`), text fragments (`#:~:text=…`), app state (fragments with `=` or `&`, or that
start with `/` or `!`) and GitHub's `#readme`.

**Anchors on GitHub.** GitHub adds heading ids to repository pages in the browser. With
`--external-anchors`, docsbot reads the anchors of a repository's home page, a Markdown file
under `/blob/` or a folder under `/tree/` from the raw Markdown instead.

## Related

- [Rules reference](../reference/rules.md)
- [`check` in the CLI reference](../reference/cli.md#docsbot-check)
- [Run docsbot in CI](ci.md)
