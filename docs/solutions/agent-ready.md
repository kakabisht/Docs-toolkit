---
title: Make docs agent-ready
description: Score how well AI agents can discover, navigate and read your docs, and generate llms.txt, Markdown copies of pages and the snippets that help agents find them.
---

# Make docs agent-ready

More and more readers reach your docs through an AI assistant. `docsbot agent-ready` has
two parts:

- `check` scores how well agents can discover, navigate and read the docs.
- `generate` writes the files that help: `llms.txt`, `llms-full.txt` and a Markdown copy of
  every page.

## Score agent readiness

```bash
docsbot agent-ready check https://docs.example.com          # a published site
docsbot agent-ready check . --site https://docs.example.com  # a repository and its published site
docsbot agent-ready check .                                   # a repository, through a local preview
```

The score combines two sets of checks:

- **AFDocs**, the [Agent-Friendly Documentation Spec](https://afdocs.dev) checks:
  `llms.txt`, Markdown availability, page size, content negotiation and more. docsbot runs
  them with `npx afdocs`, so this part needs Node 22 or later. By default 60% of the score
  comes from AFDocs (`audit.afdocs_weight`).
- **docsbot's whole-site checks**: `llms.txt` coverage, orphan pages, click depth, broken
  internal links, titles, descriptions, heading structure, page size, code block languages
  and link text. On a live site, `markdown-copy-links` also checks the links in each Markdown
  copy `llms.txt` lists: agents follow them as written, so a link to `page.md` that the HTML
  rewrites can break in the copy.

On a live site, docsbot follows the `llms.txt` files that the top-level one links to on the
same host, up to three levels and 200 files. Coverage counts the pages listed in all of
them, and the `llms-txt` check counts distinct pages, nested indexes and links to other
sites separately. A page and its `.md` copy count once. Page size is the text of the page's
main content, not its HTML bytes. Only code blocks that can declare a language are counted:
fenced blocks and `<pre>` elements, the same ones `check` reports. URLs that answer with
JSON, XML, a PDF or an image are left out of the pages.

Pages that need sign-in, where the site served a sign-in page in their place, are left out
of the sample and the checks, and a warning says how many there are. AFDocs reads such a
sign-in page as the page itself, so its `auth-` checks say the docs are public. On a site
with these pages, those checks are skipped and left out of the score. See
[`check`](check.md) for how docsbot tells a sign-in page from a docs page.

URLs that answer `200` with the site's not-found page are not scored either. The report says
how many there are, and the JSON report lists them in `soft_not_found`.

Many agents don't run JavaScript, so a page that is drawn in the browser is empty to them. If
a live site has such pages, the `content-without-javascript` check scores the share of pages
that can be read without it, and the JSON report lists the others in `needs_javascript`. The
other checks, and AFDocs' sample, leave them out.

Some sites generate `llms.txt` at build time, so the repository has none. When you check a
repository with `--site` and it has no `llms.txt`, docsbot reads the one the live site serves
at `/llms.txt` and adds a warning that says so. A response that is HTML, such as a site that
answers every path with its app, doesn't count as an `llms.txt`.

Without Node, run with `--afdocs off` to get docsbot's checks alone.

AFDocs' `markdown-partially-discoverable` diagnostic can say that HTML pages carry no
`llms.txt` directive even when AFDocs' own `llms-txt-directive-html` check found one on most
pages. docsbot leaves that diagnostic out and says so in the report's warnings.

### Sampling

AFDocs' page-level checks run on a sample of pages spread across the top-level sections,
50 by default. Sections get slots in proportion to their size first; leftover slots go to
sections that have none, so many one-page sections can't crowd out the big ones. The same site always gives the same sample, so scores are comparable between
runs. A report is labelled **audit** when every page was checked and **indicative** when it
used a sample. To check every page:

```bash
docsbot agent-ready check https://docs.example.com --sample 0
```

### When the score is capped

AFDocs caps its score when a critical check fails, for example when there is no
`llms.txt`. A capped number means "blocked", not "how good", so the report leads with the
blocking issue and gives the score before the cap. Fix that issue first.

### Checking a repository without a published site

Without `--site` (or `base_url`), docsbot serves the repository on a local port and AFDocs
checks that preview. The preview only serves the `llms.txt` the repository ships, and
cannot reproduce your host, so checks that depend on it (HTML size, content negotiation,
status codes, caching, rendering, authentication) are left out of the score and listed in
the report.

## Generate the files agents use

```bash
docsbot agent-ready generate docs --base-url https://docs.example.com
```

This writes to `build/agent-ready` (change it with `--out`; it must be outside the content
root):

| File | What it is |
| --- | --- |
| `llms.txt` | an index built from your navigation and page descriptions, split by section when large |
| `llms-full.txt` | every page in one Markdown file |
| `<page>.md` | a Markdown copy of each page at its URL with `.md` added: front matter removed, includes inlined, internal links pointing at the `.md` copies |
| `copy-as-markdown.js` | a "Copy page as Markdown" button for your theme |
| `discovery-snippet.html` | template additions so agents find `llms.txt` and the copies |

Nothing is published and your docs are not changed. Copy the files into your site build
yourself, for example as a step after the site generator runs.

Pages without a `description` are listed: their `llms.txt` entries have no summary, so add
one. Shortcodes and JSX are kept as written and listed, because docsbot cannot render them.

Preview first with `--dry-run`. Set the `llms.txt` heading and summary with `--title` and
`--summary`; by default they come from the home page.

## Gate a build on the score

```bash
docsbot agent-ready check . --site https://docs.example.com --fail-under 70
```

In GitHub Actions, set the action's `node` input to `"true"` so AFDocs can run. See
[Run docsbot in CI](ci.md).

## Related

- [`agent-ready` in the CLI reference](../reference/cli.md#docsbot-agent-ready)
- [Agent readiness settings](../reference/configuration.md#audit)
- [Decision D12: wrap AFDocs, sample deterministically](../decisions.md#d12-agent-readiness-wrap-afdocs-sample-deterministically)
- [Decision D17: agent-ready check on a local repository](../decisions.md#d17-agent-ready-check-on-a-local-repository)
