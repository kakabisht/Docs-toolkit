---
title: Check rules reference
description: Every rule docsbot check applies, with its group and default severity.
---

# Check rules reference

`docsbot check` applies 37 rules in six groups. Run `docsbot rules` to print this list
from the version you have installed.

- Run only some groups with `--only links,images`.
- Change a rule's severity with `--rule page-orphan=off` or in `check.rules` in
  [`docsbot.yml`](configuration.md#check). Severities are `error`, `warning`, `info` and
  `off`.
- Findings at or above `--fail-level` (default `error`) make docsbot exit `1`.
- A link finding that repeats on at least half the pages (and on five or more) is reported
  once, on the first of them, with "(on N of M pages)". Such a link is in the site's header,
  footer or sidebar, so it is fixed once, in the template.
- markdownlint comments in a page turn off the matching rules, as they do for markdownlint:
  `disable`, `enable`, `disable-line`, `disable-next-line`, `disable-file`, `capture`,
  `restore` and `configure-file`. A comment with no rule names turns off all six
  rules below.

  | markdownlint rule | docsbot rule |
  | --- | --- |
  | `MD001`, `heading-increment` | `heading-skipped-level` |
  | `MD025`, `single-title`, `single-h1` | `heading-multiple-h1` |
  | `MD040`, `fenced-code-language` | `code-missing-language` |
  | `MD042`, `no-empty-links` | `link-empty` |
  | `MD045`, `no-alt-text` | `image-missing-alt` |
  | `MD051`, `link-fragments` | `link-missing-anchor` |

- Some link findings are reported as `info`, with the reason at the end of the message:
  - on pages the project's own link checker skips. See
    [`links.project_policy`](configuration.md#links).
  - for a link inside a template `{{ if }}` or `{{ with }}` block of an included file. docsbot
    doesn't evaluate the condition, so the link may not render on the page where it fails.
  - on pages older than an age you set, by their front matter `date`. See
    [`links.skip_older_than`](configuration.md#links).
- Findings you list in [`check.scope`](configuration.md#check), because the work is tracked
  elsewhere or needs a maintainer's decision, are `info`, with the reason at the end of the
  message. The text format lists them apart, after the findings in scope.
- An external link finding from docsbot's cache says so, with the date the URL was fetched.
  `--no-cache` fetches it again.
- Each finding has an `excerpt`: the source line it is on. A reference-style link
  (`[text][label]`) is reported on the line where its URL is written (`[label]: url`), which is
  where you fix it.

## links

| Rule | Default | Reported when |
| --- | --- | --- |
| `link-missing-file` | error | a link points to a page or file that does not exist |
| `link-missing-anchor` | error | a link points to a `#section` that does not exist on the target page |
| `link-case-mismatch` | error | a link only resolves on case-insensitive file systems (macOS, Windows), not on Linux |
| `link-empty` | warning | a link has an empty target |
| `link-malformed` | error | a link target is not a valid URL, such as `\https://…` with a stray backslash |
| `link-not-in-nav` | warning | a link points to a page that is not in the navigation |
| `link-redirect` | warning | a link goes through a redirect or alias; link to the canonical page. Redirects are read from front matter `aliases`, Netlify `_redirects` and `netlify.toml`, and `redirects` front matter (a list of `from` and `to` paths relative to the page, as opentelemetry.io writes them) |
| `link-external-broken` | error | an external URL returns 404 or 410 |
| `link-external-anchor` | warning | an external page exists but the `#anchor` was not found on it (needs `--external-anchors`). When the page loads a script that adds ids in the browser (AnchorJS, `anchorli.js`), or none of its headings has an id, the finding is `link-external-unverified` instead |
| `link-external-server-error` | warning | an external URL returns a server error (5xx) after a retry |
| `link-external-timeout` | warning | an external URL timed out or could not be reached |
| `link-external-redirect` | info | an external URL permanently redirects; update the link |
| `link-external-unverified` | info | an external site refused an automated check (401, 403 or 429), or an `#anchor` is missing from a page whose ids a script may add; verify by hand. Pages on the docs site's own host that need a login (401 or 403) are skipped |
| `link-cache-stale` | warning | a link fails live (404, 410 or unreachable), but the project's link cache (`link-cache.jsonc`, `link-cache.json` or `.lycheecache` at the repository root) records it as passing, so the project's own link check won't report it until the entry expires. The message gives both results |
| `markdown-copy-link-broken` | warning | on a live site: a link in a Markdown copy that `llms.txt` lists returns 404 or 410. Agents follow the copy's links as written, so a file link the source keeps (`page.md`) breaks there. The run summary counts inline and reference-style links |
| `nav-missing-target` | error | a navigation entry points to a page that does not exist |
| `page-duplicate-slug` | error | two files publish to the same URL |
| `page-orphan` | warning | no page or navigation entry links to this page (see `check.entry_pages`) |

## images

| Rule | Default | Reported when |
| --- | --- | --- |
| `image-missing` | error | an image file does not exist |
| `image-case-mismatch` | error | an image path only resolves on case-insensitive file systems |
| `image-missing-alt` | warning | an image has no alt text. An HTML image with `alt=""` is decorative, as WCAG allows, and is not reported |

## structure

| Rule | Default | Reported when |
| --- | --- | --- |
| `include-missing` | error | an included or imported file does not exist |
| `heading-empty` | error | a heading has no text |
| `heading-multiple-h1` | warning | a page has more than one H1 (the title counts as the H1) |
| `heading-skipped-level` | warning | a heading skips a level, for example H2 to H4 |
| `title-duplicate` | warning | other pages have the same title; reported once per group, on the first page, and the message says when only the H1s match and the `<title>` tags differ |
| `code-missing-language` | warning | a fenced code block, or an HTML `<pre>`, has no language; on a rendered HTML page, one finding per page with the count. The language is read from a `language-*` or `lang-*` class, or from `data-lang` or `data-language` |
| `content-todo` | warning | a leftover `TODO`, `FIXME` or placeholder marker is found (see `check.todo_patterns`). Text in a Hugo `comment` shortcode is not searched. A marker in an included file is reported once, in that file |
| `content-todo-mention` | info | running text mentions a marker rather than leaving one: it is quoted ("TODO"), or follows a word such as "the", "a" or "this" ("the TODO warned") |

## metadata

| Rule | Default | Reported when |
| --- | --- | --- |
| `frontmatter-invalid` | error | front matter does not parse |
| `frontmatter-schema` | error | front matter does not match the JSON Schema in `check.schema` |
| `frontmatter-missing-title` | warning | a page has no title in front matter or an H1 |
| `tag-alias` | warning | a tag is an alias; use the preferred term from the [vocabulary](file-formats.md#vocabulary) |
| `tag-not-in-vocabulary` | warning | a tag is not in the controlled vocabulary |

## examples

| Rule | Default | Reported when |
| --- | --- | --- |
| `deprecated-name` | warning | an example or inline code uses a component's old name from the [rename map](configuration.md#check) (`--renames`). A YAML key is a component only where its position says so: under `receivers`, `processors`, `exporters`, `connectors` or `extensions`, in a `service.pipelines` list, or a bare snippet whose name is unambiguous. Lists over several lines and commented-out YAML count. In text, inline code is a component where the words around it say its kind ("the `otlp` exporter", "`batch` and `otlp` exporters"); elsewhere only an unambiguous name counts. Mermaid diagram labels such as `otlp exporter` count too. With a code validator, the message says whether the example passes with the old names and with the new ones |
| `code-example-invalid` | warning | a code example fails the validator for its language (`check.code_validators`, run with `--validate-examples`), with the tool's error. With `prepare: collector`, docsbot validates a minimal OpenTelemetry Collector config built from the example, and reports Collector sections written beside a Helm chart's `config:` key instead of under it |

## drafts

| Rule | Default | Reported when |
| --- | --- | --- |
| `draft-unverified-claims` | error | a draft marked ready still has unverified claims in its `claims.json` (see [Draft cited pages](../solutions/draft.md)) |
