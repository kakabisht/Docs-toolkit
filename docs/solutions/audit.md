---
title: Audit structure and findability
description: Score a docs set on structure and findability, see how each score is computed, and get a ranked list of what to fix first.
---

# Audit structure and findability

`docsbot audit` scores a docs set out of 100 and writes a report that explains each score
and ends with a fix-first list. Use it to decide where to spend a docs sprint, or to track
a docs set over time.

Scores are indicators from fixed rules, not measurements of reader success. The defaults
are starting values; change them to match your style guide.

## Run an audit

```bash
docsbot audit docs -o audit.md
```

```text
**Score: 62/100** (structure 57, findability 71) across 8 pages.

## Fix first
1. `docs/configure.md:1` Missing required metadata: description _(metadata)_
2. `docs/configure.md:1` how-to page lacks numbered steps _(templates)_
...
```

Run one part only with `docsbot audit structure` or `docsbot audit findability`. Use
`-f json` for a machine-readable report, and `--items 0` to list every item instead of the
top ten per dimension.

Pages with `draft: true` aren't published, so the audit leaves them out. On a Hugo site
with the Docsy theme, docsbot follows the links Docsy writes:

- A section page (`_index.md`) lists its child pages, unless it sets `no_list`. Pages that
  set `hide_summary` are left out of the list. A page in a folder without an `_index.md`
  belongs to the nearest section above it, as in Hugo.
- Pages that set `toc_hide` are not in the sidebar.
- Without `params.ui.sidebar_menu_compact`, the sidebar shows the whole top-level section on
  each of its pages, so for click depth every page of the section is one click from the
  others.

These links count for click depth, orphans and dead ends, but not for `cross-linking`,
which is about links authors write.

## What is scored

Each dimension states its method and weight in the report.

**Structure**

| Dimension | Default weight | Checks |
| --- | --- | --- |
| `content-types` | 1 | every page has a recognisable type: tutorial, how-to, reference, explanation, landing. A type is inferred from whole URL path segments, the deepest one first, so `/tutorials/dictate/how-to/batch` is a how-to |
| `templates` | 1.5 | each type has what its template requires, for example numbered steps in a how-to |
| `titles-headings` | 1 | titles and heading structure |
| `page-shape` | 1 | pages under 100 words or over 3000, sections over 600 words without a subheading |
| `metadata` | 1.5 | required (`title`, `description`) and recommended (`tags`, `owner`) front matter |
| `duplication` | 1 | pages that overlap heavily. A page that links to the pages under its URL, or a landing page, is not counted for repeating their text, so a changelog index doesn't overlap its entries |
| `terminology` | 1 | aliases used instead of preferred terms (needs a vocabulary) |
| `navigation` | 1 | pages in the navigation, entries at most 3 levels deep, menus with at most 15 entries |
| `ownership-freshness` | 0.5 | pages with an owner, pages changed in the last 365 days |
| `urls` | 0.5 | URLs that are lower case, use hyphens, have no file extension, are at most 80 characters and 5 segments deep |

On a live site, pages carry no front matter, owners or git history. When no page has a
content type, the `content-types` dimension is not scored. Metadata fields that no page has
(other than `title` and `description`) are left out of the `metadata` score. Owners are left
out of `ownership-freshness`, and the dimension is not scored when nothing is left. The
report says so; audit the repository to score them.

Pages marked `noindex` in a robots meta tag are left out, and the notes say how many. If
every page is marked, as on a staging site, docsbot audits them all.

Pages that need sign-in, where the site served a sign-in page in their place, are not
scored. The report's notes say how many there are, and the JSON report lists them in
`need_sign_in`. See [`check`](check.md) for how docsbot tells a sign-in page from a docs
page.

URLs that answer `200` with the site's not-found page are not scored either. The report says
how many there are, and the JSON report lists them in `soft_not_found`.

Pages that have no content without JavaScript are not scored. The notes say how many there
are, and the JSON report lists them in `needs_javascript`.

**Findability**

| Dimension | Default weight | Checks |
| --- | --- | --- |
| `click-paths` | 1.5 | pages reachable within 3 clicks of the entry page |
| `search` | 2 | your reader tasks find the right page in the top 3 of a local search |
| `query-log` | 1 | real searches from your site find an answer |
| `discovery-metadata` | 1 | descriptions and other metadata search engines and agents use |
| `cross-linking` | 1 | pages link to related pages. Similar pages that overlap are not suggested as links: `duplication` lists them, and the fix is one copy |

## Test search with real reader tasks

Without a tasks file, search is scored with a proxy: each page is searched by its own
title. That finds titles that do not distinguish pages, but it is not a real test. Give
docsbot the tasks your readers have:

```yaml
# tasks.yaml
tasks:
  - task: Install on Windows
    queries: [install windows, windows installer]
    expect: [install/windows.md]      # route, file path or URL; any one answers it
  - task: Change the server port
    queries: [server port, change port]
    expect: [reference/config.md, configure.md]
```

And, if you have one, a log of real searches exported from your site search, as CSV with a
`query` column and an optional `count` column:

```bash
docsbot audit findability docs --tasks tasks.yaml --query-log searches.csv
```

Search uses a local BM25 index as a stand-in for your site's search.

## Fit the audit to your style guide

```yaml
audit:
  required_metadata: [title, description, owner]
  recommended_metadata: [tags]
  max_clicks: 3
  stale_days: 180
  templates:                    # replaces the defaults for these content types
    how-to: {steps: true, required_headings: ["prerequisites|before you begin"]}
    reference: {structured: true}
    landing: {min_links: 5}
  weights: {search: 3, urls: 0}
graph:
  content_types:                # when front matter and the heuristics get it wrong
    "reference/**": reference
```

See [`audit` settings](../reference/configuration.md#audit) for every key.

## Fail a build on a low score

```bash
docsbot audit docs --fail-under 70
```

Exit code `1` means the score is below the threshold.

## Related

- [`audit` in the CLI reference](../reference/cli.md#docsbot-audit)
- [Tasks and query log formats](../reference/file-formats.md)
- [Decision D9: audit thresholds and weights](../decisions.md#d9-audit-thresholds-and-weights-starting-values)
