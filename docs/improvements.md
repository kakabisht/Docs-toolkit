---
title: Changelog
description: What changed in docsbot v0.4.0, since v0.3.0.
---

# Changelog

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
