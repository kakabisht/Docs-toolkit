---
title: Check links, structure and front matter
description: Find broken links and anchors, missing images, orphan pages, heading problems, invalid front matter and unreviewed drafts, with file and line for each.
---

# Check links, structure and front matter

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
follows internal links up to `--max-pages`. It waits 100 ms between requests to a host,
makes at most eight at a time and two to one host (`links.external_per_host`), honours
`Retry-After` on `429`, and caches responses on disk for six hours.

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

## Narrow the run

| To | Use |
| --- | --- |
| Skip external URLs | `--offline` |
| Run only some rule groups | `--only links,images` (groups: `links`, `images`, `structure`, `metadata`, `drafts`) |
| Check links and images only | `docsbot links docs` (the same as `--only links,images`) |
| Report only files a branch changed | `--changed-only --base origin/main` |
| Skip pages | `--exclude "drafts/**"` or `exclude` in the config |
| Check `#fragments` on external pages too | `--external-anchors` |

`--changed-only` still reads the whole site, so a changed page that links to an unchanged
one is checked correctly; it only filters what is reported.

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

```bash
docsbot check -f sarif -o docsbot.sarif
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
