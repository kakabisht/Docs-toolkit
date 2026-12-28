# Decisions

Each entry records a choice, why it was made, and what would change it.
Entries marked **open** need a decision from the project owner.

## D1. Language: Go

Single static binary, fast enough to read thousands of pages in under a second,
easy to ship in a GitHub Action. Decided by the project owner.

## D2. Name and licence

Decided by the project owner: the repository is `Docs-toolkit` and the command
is `docsbot` (the requirements' `docsctl` is dropped). The licence is Apache
2.0, permissive with an explicit patent grant, as is usual for developer tools.

## D3. Includes and partials

Links inside a partial are reported at the partial's own file and line, so the
fix lands in one place. Inlined includes (Hugo include shortcodes, MkDocs
snippets, AsciiDoc `include::`) resolve relative links from the including page,
as the generators do. MDX imports resolve from the partial's folder.

## D4. Navigation sources

Navigation comes from, in order: `nav_file` in the config, `mkdocs.yml` nav,
`SUMMARY.md`, `sidebars.json` or a YAML/JSON list, and finally the folder
structure. A page in the folder-derived navigation is not an orphan, because
generators such as Hugo list section children automatically.

## D5. Graph storage: SQLite plus exports

The graph is one SQLite file (pure Go driver, no cgo) with generic `nodes`,
`edges` and `reviews` tables. Exports cover JSON (the golden format), GraphML,
CSV, JSON-LD, Cypher, Mermaid and DOT. A graph database server was not needed
for any query the CLI makes.

## D6. Entity extraction without a model

Deterministic rules only, each with a file, line and span:

- commands and flags from shell code blocks; a command counts as the product's
  when a page title or heading names it, or it appears on at least 30% as many
  pages as the most used one (override with `graph.commands`);
- configuration keys from YAML, TOML and JSON blocks, and from reference tables;
- API endpoints (`GET /path`) and error messages;
- glossary terms from glossary pages, and vocabulary terms and aliases in prose;
- definition-list terms only when they look like flags or keys, or name a known entity.

A page *defines* an entity when its title, a glossary entry or a reference row
names it, and *documents* it when its title or a heading names it. Names that
differ only in case or separators are listed for review, never merged. An
optional model extractor can add inferred edges, but each must cite a span from
the page and none can replace an explicit or extracted edge.

## D7. Similarity

`related-to` uses TF-IDF cosine over title and headings (weighted three times),
description and prose, top three per page at 0.35 or more. `overlaps-with` uses
shared five-word sequences relative to the shorter page, at 50% or more. Both
are labelled inferred with the score as confidence. Thresholds are configurable;
they are starting values, not measured ones.

## D8. Search: local BM25, site search later

Findability uses a local BM25 index (title x3, headings and definition terms x2,
description x2, tags x2, prose x1, code x0.5, light English stemming). It runs
offline and gives the same answer every time, so it can sit in CI. It is a
stand-in for the site's own search, and the report says so. A plug-in for a
real site search (Algolia, Typesense, Pagefind) can come later behind the same
`Search(query, n)` call if results need to match production.

## D9. Audit thresholds and weights (starting values)

Defaults: 3 clicks, navigation 3 levels and 15 entries per menu, pages of 100
to 3,000 words, sections up to 600 words, descriptions of 50 to 160
characters, titles up to 70 characters, 365 days for freshness, search success
in the top 3. Dimension weights favour search tasks (2), templates, metadata
and click paths (1.5). None of these is measured; all are configurable under
`audit`, and the report prints how each score is computed. Revisit once real
tasks and query logs are available.

## D10. `audit architecture` is deferred

An information architecture review needs a rubric of what good looks like for
the docs set in question. Until one is supplied, the command explains that and
exits 2 rather than inventing criteria.

## D11. Old commands moved

The phase-one readiness audit (afdocs plus graph checks) moved from `audit` to
`agent-ready check`, so `audit` can mean structure and findability as the
requirements describe. `links` stays as a shortcut for `check --only links,images`.

## D12. Agent readiness: wrap AFDocs, sample deterministically

`agent-ready check` runs AFDocs for delivery checks on a live URL (content
negotiation, Markdown URLs, rendering, caching) and adds docsbot's whole-site
checks, which also run on a local folder. AFDocs picks pages at random by
default; docsbot discovers pages itself (llms.txt, sitemap, crawl), takes a
sample spread across top-level sections with the home page always included,
and passes it with `--urls`, so the same site gives the same result.

Labels: **audit** when every discovered page was checked and discovery was not
cut off by `--max-pages`; **indicative** otherwise, or when the sample is under
30 pages, with a warning. When AFDocs caps its score (no llms.txt, mostly
client-side rendering, no viable content path), the report leads with the
blocking issue and the score before the cap; the capped number is never the
headline, because it says "blocked", not "how good".

The Juju 3.6 findings named in the requirements as a regression fixture are not
in the repository yet; `testdata/fixtures/agent-ready/juju-3.6/README.md` says
what to add. A synthetic capped report covers the same rules meanwhile.

## D13. Generated agent files go to a separate folder

`agent-ready generate` writes to `build/agent-ready` (or `--out`) and refuses a
folder inside the content root, so it can't create docs pages or change the
source. Page copies sit at the page URL plus `.md` (home page `index.md`),
which is the first place agents and AFDocs look. llms.txt follows llmstxt.org,
with navigation sections as headings; above 50,000 characters it becomes an
index of per-section files under `llms/`, as AFDocs recommends. Shortcodes and
JSX are kept as written and listed rather than guessed at.

## D14. Convert: native Go, not Pandoc

The earlier converter (Convert-ascii-md) ran a preprocess → Pandoc →
postprocess pipeline and needed Python and Pandoc installed. Pandoc reads
AsciiDoc only through DocBook or not at all, depending on the version, so the
old pipeline had to rewrite macros, conditionals and attributes before Pandoc
saw them and repair headings and links afterwards. Each repair was a place
where content could change without a record.

`docsbot convert` is native Go: preprocess (header, attributes, conditionals,
includes), a scan pass that records every section and block id with the
Markdown anchor it will get, then one renderer. Because one program sees every
step, every construct it can't carry over exactly is written to the report as
**approximated**, **dropped** or **review**, with file and line. It ships in the
same binary, with nothing else to install.

Carried over from the old tool: the content check. `compare_docs.py` checked
that the Markdown kept the source's content; here the same idea runs after
every conversion and lists source lines whose words are nowhere in the output,
unless the loss is already reported.

Defaults, all overridable:

- Output goes to `--out`, which must not be the source folder. A file is only
  rewritten when its content changes, so a second run changes nothing; files
  that replaced different content are counted in the report.
- The document title goes into front matter (`title:`); `--h1` also writes it
  as a heading. Description, keywords (as tags) and author go into front matter
  too.
- `--target gfm` (GitHub alerts for admonitions, bold-term lists for
  description lists). `mkdocs`, `docusaurus`, `hugo` and `commonmark` change
  admonition and definition-list syntax, and MkDocs gets four-space list
  indents.
- Includes are inlined, and files that other files include are not converted on
  their own. Conditionals that can't be decided are kept (`--unknown drop` to
  leave them out); either way they are reported.
- Antora: attributes from the governing `antora.yml` apply, the document may
  override them (soft and hard sets are treated alike), and resource ids
  resolve within the component. References to other components are reported,
  because their pages are not in the source.
- Tables with merged cells or block content become HTML; others become pipe
  tables. Callouts become `(n)` in a code comment for the block's language.
- `--check` runs the offline link and image checks on the output.

Tested against the fixture in `testdata/fixtures/convert` (golden output for all
five targets) and dogfooded on the public Asciidoctor documentation (95 pages);
cases found there are regression tests.

## D15. Drafts: cite everything, check facts without a model

`draft write` builds a best-practice page from the repository by default
(decided by the project owner): every page under the content root is a source,
except pages that are themselves drafts. `--kb` adds other local folders and
`--transcript` adds interview transcripts (WebVTT, SRT, plain text with
optional `[hh:mm:ss]` stamps and `Name:` speakers); both are optional. URLs
are refused, so nothing is fetched. Sources are cut into passages (paragraphs,
list items, code blocks; transcript cues by the same speaker up to about 80
words) and each template section gets the best passages by BM25.

- **Without a model (the default)** the draft is extractive: up to three
  sentences per passage, as written, each with its citation; code blocks with
  a `Source:` line. Transcript fillers ("um", "you know") and doubled words are
  removed and the first letter is capitalised; that is the only change to the
  text, and the draft says it must be rewritten.
- **With a model** one interface covers Ollama, any OpenAI-compatible server
  (llama.cpp, LM Studio, vLLM, hosted services) and Anthropic (official Go SDK,
  default model `claude-opus-5-5`, server-side refusal fallback on). The prompt
  is versioned (`internal/draft/prompts/draft-v1.md`); its version and hash are
  in the front matter and the ledger. Temperature 0 where the API allows it.
- **Nothing leaves the machine unless configured.** Endpoints that are not
  loopback are refused unless `draft.allow_remote: true` or `--allow-remote`;
  Anthropic always needs it.
- **Citations are checked, not trusted.** After writing, every sentence and
  code block of `draft.md` becomes a claim. A claim citing nothing, or only ids
  that are not sources, is uncited and marked **[uncited]** in the draft. The
  ledger extracts numbers, versions, flags, commands, parameters, fields and
  defaults with fixed patterns and records whether each appears word for word
  in a cited passage; those that don't are listed first in `review.md`. This
  catches invented values; it does not prove a statement true, which is why a
  person verifies every claim.
- **Facts are checked against the repository.** Code, configuration, schemas
  and the table rows of reference pages are read line by line. Flags are looked
  for in flag definitions and tables, fields and parameters as keys, versions
  as text, and a default or number next to a setting is compared with the
  value or `default:` the repository gives for that key. A different value is
  reported as a conflict at the top of the claim in `review.md`. The page a
  claim cites never counts as its own confirmation. These are text matches: a
  confirmation means "found", not "proved".
- **The knowledge graph links claims to pages.** Commands, flags and settings a
  claim names are listed with the pages that define or document them.
- **Review survives edits.** Claims are matched to `draft.md` by a hash of
  their text. `draft verify` and `check` match again first: edited and new
  statements become unverified claims, deleted ones are marked removed.
- **No publishing.** Output goes to `drafts/<topic>` (or `--out`), never inside
  a knowledge-base folder, with `status: draft` and `review: required`. An
  existing draft is only replaced with `--force`. `check` (rule
  `draft-unverified-claims`) fails a page whose status is ready, approved,
  final, published or done while its `claims:` ledger has claims that are not
  verified, or rejected or needing change.

Tests use synthetic transcripts about the placeholder product and a fake model;
the HTTP providers are tested against local servers.

## D16. The GitHub Action runs one command

[D32](#d32-the-action-installs-the-released-binary) replaces how the action installs docsbot.

`action.yml` installs docsbot with Go and runs the command it is given, so
every feature is available in CI without a separate interface to maintain.
Node is only set up when `node: true`, for `agent-ready check`. For pull
requests, `check --changed-only -f github` reports on changed files as
annotations; `-f sarif` suits code scanning. The repository is github.com/kakabisht/Docs-toolkit.

## D17. `agent-ready check` on a local repository

Without `--site`, docsbot serves the repository on a local port and runs
AFDocs against that preview, so the whole check works before anything is
deployed (decided by the project owner). The preview serves only the
`llms.txt` and `llms-full.txt` the repository ships; it does not generate
them, so a missing file is reported as missing. Checks whose answer depends on
the host, the theme or the server (HTML size, content negotiation, status
codes, redirects, caching, rendering, authentication, Markdown URLs) are
marked skipped, left out of the score, can't cap it, and are listed by name.
The checks that count are the llms.txt checks and those on the pages'
Markdown. When the generator configuration shows an llms.txt plugin, the
report says the file may be made at build time. Checks AFDocs adds later count
as host checks until they are reviewed.

## D18. The documentation agent: fixed steps, human approval

`docsbot agent` is an agent with a fixed plan, not one where a model picks its next
tool. The five steps (gaps, MCP context, draft, validate, evaluate) always run in
that order for every draft, so no draft can skip validation, and approval is a
separate command a person runs. A model, when configured, writes the prose and
can judge it; it cannot publish or pass its own work. Without a model the agent
still runs end to end, with extractive drafts and the deterministic checks.

- **Gaps are text matches.** Flags, environment variables, endpoints and config
  keys are read from code with fixed patterns per language, each with file and
  line, and looked for on the pages. "Documented" means the name was found, not
  that the page is right. Config keys match by full path or by leaf name on lines
  that show keys (code spans, YAML, tables), so common leaf names can hide a gap.
  Test files, dependencies and `.env` (which may hold secrets) are never read.
- **Changes come from `git diff`.** Items are extracted from added and removed
  lines; a name on both sides with a different default is *changed*, a removed
  name no longer anywhere in the code is *removed*. YAML keys on a diff line are
  read without their parents, so nested keys are matched by their leaf.
- **Context is MCP, cited like any source.** Each server is queried twice per
  group (the items; their examples). Passages that don't name an item are
  dropped unless nothing else came back. Remote servers need `allow_remote`,
  because the queries name the product's flags and settings. `docsbot mcp serve`
  is the reference server, so the whole agent runs offline.
- **Out-of-date docs are not sources for their own fix.** For changed or removed
  items the repository's pages are left out of the draft's sources.
- **The gate.** Score weights (citations 30, grounded facts 30, gap items 25,
  sections 15) and the threshold of 80 are starting values. Contradicted facts,
  invalid citations, flags or endpoints the code does not define, examples that
  fail validation and broken links block whatever the score. The judge prompt is
  versioned (`judge-v1`); its scores are recorded and can only block.
- **Approval is tied to a version.** `eval.json` and `approval.json` hold the
  SHA-256 of `draft.md`; an edit after evaluation needs a new evaluation, and an
  edit after approval a new approval. Publishing writes new pages only and never
  overwrites one; changes to existing pages are proposed, not applied.

## D19. Edits over MCP are proposals

`docsbot mcp serve --propose` lets an assistant edit pages the way it would edit
a shared document, with every change checked first. It never writes a page: an
accepted edit is saved as a proposal (`ID.json` and a unified diff `ID.patch`) in
`.docsbot/proposals`, and a person applies it with `docsbot proposals apply`
(decided by the project owner). This keeps D18's rule that changes to existing
pages are proposed, not applied.

- **Edits name what was read.** `outline` gives each block an id (`b4`, by
  position) and a hash of its text, and the page a `rev` (a hash of the file).
  An edit passes the `rev`, and each block replace or delete passes the block's
  hash. If either differs when the server reads the page again, the edit is
  refused, so it can't change text the assistant didn't see. All of a call's
  operations are judged against the page at `rev`, not against each other's
  results, so ids from one outline hold for the whole call.
- **Checked against the whole repository.** The edited page is put in place of
  the file in memory and DocsBot's checks run offline over the repository.
  Findings are compared before and after by file, rule and message, because an
  edit moves lines. New errors anywhere refuse the edit, so renaming a heading
  that another page links to is caught; new warnings are listed with the
  proposal. External links are not fetched.
- **Refusals say what to do.** A refused call changes nothing and returns a code,
  what happened and a fix, and the `guide` tool documents the operations and every
  code. An assistant can recover without a person explaining the error.
- **Apply is guarded too.** `apply` refuses when the page changed after the
  proposal was made. Applied and rejected proposals are kept, so the record of
  what was proposed and decided stays with the repository.

- **Finding comes before fixing.** Every command that finds problems has a
  tool: `check`, `links`, `audit`, `agent_ready`, `graph_stats`, `graph_explain`
  and `doc_gaps` (the agent's `gaps`). They run on the repository as it is on
  disk and read it again on each call. Results are text with file and line,
  errors first and capped by `limit`, so an assistant can go from a finding to
  `outline` and `propose_edit` without a person in between. Commands that make
  files (`graph build`, `view`, `export`, `agent-ready generate`, `convert`,
  `draft`) are not tools.
- **The network is the person's choice.** External links and AFDocs reach other
  hosts, and AFDocs runs `npx`. A call can ask for them only on a server started
  with `--network`; otherwise it is refused with `network_off`, so an assistant
  can't widen what the server does.

What would change it: a review step that already exists for the repository (for
example, opening a pull request per proposal) could replace `proposals apply`.

## D20. Check the site the generator builds

A Hugo site is more than its content folder: module mounts add pages from other
folders, redirects keep old paths working, and shortcodes include shared text. A
check that reads only the content folder reports links that work for readers as
broken. On opentelemetry.io, most of a run's errors were of this kind.

- **Read what the build reads.** Mounts, languages, static folders, redirects,
  includes and Docsy's generated section lists are read from the files the
  build uses. When a mounted folder doesn't exist because a build step creates
  it, docsbot says so and doesn't check links into it, rather than report them
  as broken.
- **Follow the project's own rules.** A project's link-check configuration
  (lychee `exclude` and `exclude_path`, `link_check_exclude_path`) and its
  markdownlint comments record decisions its maintainers made. docsbot follows
  them. Findings on pages the project doesn't link-check are reported as `info`
  instead of dropped, so they stay visible without failing a run.
- **Settings where the files don't decide.** How a relative link resolves
  depends on the site's link render hook, which docsbot doesn't run, so it is a
  setting (`links.relative`), not a guess. The same goes for project shortcodes
  that include a file (`include_shortcodes`). A link inside a template
  conditional of an included file may not render, so its findings are `info`.
- **Reused text is not duplication.** Text that pages share through an include
  is written once, so it doesn't count as overlap in `audit` and `graph`.

What would change it: running the generator itself (for example, Hugo rendering
to memory) and checking its output would replace most of this modelling, at the
cost of needing the generator and its build steps installed.

## D21. Config examples: position decides, the real tool validates

Three fixes on opentelemetry.io showed where name matching goes wrong. A
setting called `protocol.otlp` inside the load-balancing exporter was reported
as the renamed OTLP exporter, and renaming it would have broken those configs.
Examples in lists over several lines, commented-out YAML and bare snippets were
missed.

- **A key's position says what it is.** A key is a component only directly
  under `receivers`, `processors`, `exporters`, `connectors` or `extensions`, or
  in a `service.pipelines` list. A bare snippet or inline code counts only when
  the name is an old name in exactly one kind and no other kind's current name,
  or, in text, when the words around it name the kind ("the `otlp` exporter").
  The same goes for Mermaid diagram labels. YAML that doesn't parse is read by
  indentation, so placeholders such as `...` don't hide an example.
- **Renames come from the source of truth.** The rename map is built from each
  component's `metadata.yaml` (`deprecated_type`), at the version the docs
  describe, not from a list docsbot ships.
- **Validate with the tool readers use.** A validator such as `otelcol-contrib
  validate` decides whether an example is valid, not docsbot. With a rename map,
  an example is validated with its old names and with the new ones, so a rename
  finding says whether the change is safe and existing bugs are reported apart.
  Any validator gets both versions: the new names go only where the example's
  structure puts a component, never by search and replace.
- **Commands run only when asked.** A `docsbot.yml` read from the repository
  being checked could name any command, so validators run only with
  `--validate-examples`. Without the flag, docsbot says they are configured.

What would change it: a Collector that can validate a single component's config
would replace the minimal-config wrapping.

## D22. Evidence with every report

Each report had to be rechecked by hand before it could be filed: a count with
no counting method, a cached `206` taken for a pass, a line number that pointed
at the link text instead of the URL.

- **Say what was checked.** Every report format carries a run summary: version,
  commit, command, pages read, and external URLs fetched live, served from
  docsbot's cache, or not fetched, with the reason. JSON lists every URL.
- **A cached pass is not a pass.** When a link fails live but the project's link
  cache records it as passing, the finding (`link-cache-stale`) gives both
  results, because the project's own check won't see it until the entry
  expires. A finding from docsbot's own cache gives the date it was fetched.
- **Point at what to fix.** Findings quote their source line. A reference-style
  link is reported where its URL is written.
- **Unverified is not broken.** An anchor missing from a page whose ids a script
  adds in the browser is reported as unverified, not broken.
- **Fit the project's workflow.** `-f issue` fills the repository's own issue
  form, one issue per rule, and leaves checkboxes for a person to tick.
- **Keep scope apart, not hidden.** Findings tracked in another issue or waiting
  for a maintainer's decision (`check.scope`) are still reported, as `info` and
  in lists of their own, so a reviewer sees them without filing them again.

## D23. Versioned docs: one problem, one finding, where readers are

The Jaeger docs keep a copy of the docs for each release: 26 copies. A broken
link in a page that every copy has was reported 26 times, so the findings that
needed work were hard to find, and old copies that nobody maintains failed the
run.

- **The project says which versions count.** `versions.folders` names the
  folders that hold one version each, and `versions.current` the versions
  readers use now. docsbot doesn't guess from folder names or from the
  generator's menus, because the policy differs between projects.
- **Report a problem once.** Findings with the same rule, target and message,
  once the version is taken out, are one finding. It is reported in a current
  version, or in the newest one if none is current, and lists the others, so
  the fix can be made in each copy that has it.
- **Old versions are visible, not failing.** A finding only in versions that
  aren't current is `info` and out of scope, as in D20 and D22: it is still
  listed, with the version, but it doesn't fail a run.
- **Measures describe the current docs.** `audit`, `graph` and the
  `agent-ready` sample leave out the old versions and pages marked `noindex`.
  Readers and agents aren't meant to land on them.

What would change it: a generator setting that lists a site's versions and its
current one, read from the files the build uses, would replace the settings.

## D24. A page the run doesn't check is still a page

`include`, `exclude` and `max_pages` choose what a run checks, not what the
site publishes. Links into old versions that a run left out were reported as
broken, and so were links to Hugo pages that have `render: link`.

- **Targets come from the site, not the run.** Pages left out of a run, and
  Hugo pages that aren't rendered as pages, are still link targets. Their own
  links aren't checked, and links to their anchors aren't judged.
- **Read repository files as GitHub shows them.** `CONTRIBUTING.md` and
  `AGENTS.md` are read on GitHub, so their links resolve from the file's folder
  and may name folders. Paths in their inline code must exist, because agents
  follow them. Only paths whose first folder exists are checked, so a path on
  the reader's machine isn't reported.
- **Don't fetch more by default.** These files' external links aren't
  fetched: that would send requests from runs that sent none before.

What would change it: running the generator (D20) would give the list of
published pages directly.

## D25. Judge a redirect by where it lands

A permanent redirect was always `link-external-redirect`, with the advice to
update the link. On the Jaeger docs that advice was wrong both ways. Uber's
blog adds a region to the path (`/in/en/blog/`), which needs no change, and
was reported 28 times. A guide that now redirects to a company's blog front
page was one of 593 redirect findings, although the page it pointed to is
gone.

- **A harmless redirect isn't reported.** A redirect on the same host to the
  home page, or to the same path with a language or region added, needs no
  change.
- **A lost page is a warning.** A deep link that lands on the home page or the
  top of a section, once languages are taken out, is `link-external-lost`.
  The page it pointed to is gone, and readers don't get it.
- **Scripts that forward anchors are read, not run.** A page that maps old
  anchors to new pages in an inline script is read for the map. docsbot
  doesn't run JavaScript, as D20 doesn't run the generator.

What would change it: comparing the content of the old and new pages would
tell a moved page from a lost one more precisely, at the cost of more fetches.

## D26. Read what another repository's build step copies in, from where it is

prometheus.io copies the docs of two other repositories into its site when it
builds, and rewrites their links that start with `/` to GitHub. On the
repository alone, 137 of 138 errors were links into pages docsbot hadn't
read. Running the build (D20) would mean cloning those repositories at a
release.

- **Fetch what the build fetches, only when asked.** A checkout you make by
  hand can be on another ref than the one the site builds from, and nothing
  says so: Alertmanager's `main` had fixed links its release still had. So a
  mount can name `repo` and `ref`, and docsbot fetches that folder at that
  ref. It does so only for a mount that says so, keeps it for `cache_ttl`,
  and fetches nothing offline (D24), and the run summary names the commit.
  The same goes for the versions a sitemap lists.
- **A component's route is a target, not a page.** The routes Next.js page
  components publish are link targets that aren't checked, as D24 treats
  pages a run leaves out. A route that takes a `[segment]` from data is left
  to the pages that fill it in, so a link to a post that doesn't exist is
  still broken.
- **Don't guess the entry page.** The shortest route says nothing about where
  readers start. With no page at `/`, no redirect from `/` or `/docs/` and no
  `check.entry_pages`, there is no entry page, and click depth isn't scored.
- **Served versions the run doesn't read are not broken.** A link to a
  version listed in `versions.published` is info, not an error, because the
  site serves it. A version it doesn't list is broken.

What would change it: reading the site's own build configuration (such as
prometheus.io's `docs-config.ts`) would remove the need to repeat its mounts
in `docsbot.yml`, but each site writes it differently. A sitemap doesn't list
every version a site serves, so it can't on its own say a version is gone.

## D27. A sign-in page is not the page it hides

On a docs site behind a login, every product page answered `200` with the
same small sign-in page. docsbot read 48 copies of it as docs: the audit gave
44 / 100 and agent readiness 66, and a link to an anchor on one of the pages
was reported missing, because the sign-in page doesn't have it. AFDocs said
every docs page was public.

- **Tell a wall by what it says and where it goes.** A page of at most 200
  words is a sign-in wall when it redirects to a sign-in address (`/login`,
  `/sign-in`, a `login.` host), asks the reader to sign in ("sign in to
  continue", a password field), or has the same text as at least two other
  short pages and that text mentions signing in or authentication. Text
  that differs only in paths and numbers counts as the same.
- **Similar short pages alone are not a wall.** Three "Coming soon" stubs
  don't need sign-in, and a short page that says the API requires
  authentication is about the product. Calling them walls would hide real
  pages behind a false reason.
- **A wall is a target, not a page.** As in D24, links to it resolve, its
  anchors aren't judged, and it isn't checked or scored. The site's own
  sign-in page is left out the same way but isn't counted.
- **Say what was left out.** `check`, `audit` and `agent-ready check` say
  how many pages need sign-in and list them. A site where every page needs
  sign-in has nothing to score, and the run stops and says so.
- **Don't trust AFDocs' authentication checks on such a site.** AFDocs reads
  the wall as the page, so its `auth-` checks are left out of the score, the
  way D17 leaves out host checks on a local preview.

What would change it: signing in. docsbot sends no credentials, and reading
private docs would need a way to hold them that keeps principle 3. Until
then, check the docs' source repository.

## D28. One agent skill that runs docsbot

People asked for docsbot as a Claude skill, a ChatGPT skill and a Gemini Gem.
`skills/docsbot-check-docs` is one folder in the Agent Skills format
(agentskills.io), which Claude, Codex, the ChatGPT desktop app, Gemini CLI and
Antigravity read.

- **The skill runs docsbot; it doesn't replace it.** An assistant that judges
  docs from a copy of the rules gives different findings each time, with lines
  it guessed. That breaks principles 4 and 5. So the skill says to report only
  what docsbot printed, and to stop if docsbot can't run.
- **No Gem and no custom GPT.** Neither can run docsbot on the reader's
  machine, so the model would do the checking. `mcp serve --http` stays on
  local addresses: opening it to a hosted assistant would send the docs off
  the machine.
- **MCP for everything else.** An assistant without skills can use
  `docsbot mcp serve`. That is one interface to keep, not one per vendor.
- **Offline, and no edits.** The skill's `check` and `links` commands use
  `--offline`. Fixes go through `propose_edit` (D19) or are shown as a diff,
  and only a person applies a proposal.
- **The name says what it does.** Codex CLI lists skills to its model by name,
  without the description, so `docsbot` alone wouldn't be chosen for "check
  the docs".
- **Tests keep it true.** The skill is text that can fall behind the code. A
  test checks that each command, flag and MCP tool it names exists.

What would change it: a Gem or custom GPT that can run a local program or a
local MCP server.

## D29. A not-found page is a missing page, whatever its status

On a Next.js docs site, about 670 of 1,800 URLs answered `200` with the app's
not-found page. Next.js had sent the status before it knew that the page was
missing. docsbot scored each one as a page, and reported their shared title.
Links to pages that did return `404` weren't reported by `check` either, when
the crawl had already read the page.

- **Believe the page, not the status.** A page is a soft 404 when its data
  has the digest Next.js writes for a missing page, it is marked `noindex`,
  and its content has at most 200 words. All three are needed: a page can
  quote the digest, and drafts are `noindex` too.
- **An empty page isn't proof.** An app that draws its content in the browser
  also sends an empty page. Without the digest, docsbot doesn't say that the
  page is missing.
- **A link to it is broken.** Readers who follow it don't get a page, so it is
  `link-missing-file`, the same as a link to a page that returns `404` or
  `410`. This differs from D27: the page behind a sign-in wall exists.
- **It isn't scored, and the report says so.** `check`, `audit` and
  `agent-ready check` say how many there are and list them.

What would change it: evidence from sites built with other frameworks. Each
needs a mark as clear as this digest.

## D30. A page drawn in the browser isn't an empty page

docsbot doesn't run JavaScript (D25). A page that a script draws has a title
and a menu in its HTML, and no text. docsbot took it for an empty page: its
title was a duplicate, its anchors were missing, and its score was low for
reasons that no reader sees.

- **Say what docsbot can't see.** Such a page is a link target that isn't
  checked, as in D24, and `check` and `audit` say how many there are.
- **It counts for agents.** Many agents don't run JavaScript either, so for
  them the page is empty. `agent-ready check` scores the share of pages that
  can be read without it. The check is there only when a site has such pages,
  so other sites' scores don't change. AFDocs isn't given these pages.
- **Flag only what is clearly empty.** The page must have a script. Its
  content region must have no text, or only "Loading", and no code, image,
  video or embedded page. There must be at most 20 words outside the header,
  the footer and menus, because some sites stream the text in after an empty
  region. A page that forwards readers isn't flagged.

What would change it: running a browser. It would see these pages as readers
do, but would need a browser installed and make a crawl much slower.

## D31. A baseline keeps known findings apart

A project that starts to use docsbot can have hundreds of findings, and a
check that always fails gets turned off. `--changed-only` works by file, so
one edit to an old page brings all of its findings into the pull request.

- **New findings fail, known ones don't.** A baseline file records the
  findings a project has. A run with it reports the others.
- **Apart, not hidden.** As in D22, every format says how many findings are in
  the baseline, and JSON lists them with their own severity. The run also says
  when an entry matches nothing, so the file gets shorter as docs get fixed.
- **No line numbers.** A finding is known by its rule, its page, and its link
  target or line text. An edit above it doesn't make it new. A second link to
  the same missing page does count as new, because entries are counted.
- **docsbot writes the file only when told to.** `--write-baseline` replaces
  an older baseline and refuses to replace any other file. It refuses a
  partial run, which would drop entries for what it didn't check.

What would change it: findings with an identity of their own that survives an
edit to their line.

## D32. The action installs the released binary

The action compiled docsbot with `go install` on every run (D16), which took
most of the time of a short check. Releases already have binaries.

- **Download the release, and check it.** The archive must match the
  release's `checksums.txt`. If it doesn't, the step fails: building from
  source instead would hide the problem.
- **Build from source only when there is no binary.** A branch, a commit, a
  tag without release files or a system without a build still works, with Go.
- **Pin what the action uses.** `setup-go` and `setup-node` are pinned to
  commits, as in this repository's own workflows, and CI checks the pins.

The checksum shows that the download is what the release holds. It comes from
the same place as the binary, so it doesn't show who built it. The release's
attestation does: check it with `gh attestation verify`.

What would change it: verifying the attestation in the action, if it can be
done on every runner without asking for a token.
