---
title: Serve docs over MCP
description: Serve your docs and knowledge-base folders over the Model Context Protocol, as documentation search and checked edit proposals for Claude Code or any MCP client, and as a context source for the documentation agent.
---

# Serve docs over MCP

`docsbot mcp serve` runs a Model Context Protocol server over your docs. Use it to:

- give Claude Code, or any MCP client, search over your docs repository
- let an assistant find the problems in your docs: broken links, audit items, orphan pages,
  what the code defines that the docs miss, what keeps agents from using them
- let an assistant propose edits to your pages, checked by DocsBot, for a person to apply
- turn a folder of product notes into a knowledge base the
  [documentation agent](agent.md) can cite

No tool changes a page. The server fetches nothing from the network unless you start it with
`--network` (see [Use the network](#use-the-network)).

## Tools

| Tool | Arguments | Returns |
| --- | --- | --- |
| `search_docs` | `query`, `limit` | the best passages, each starting with `Source: file, lines` |
| `get_passage` | `file`, `line` | one passage |

Ranking is BM25, the same as `draft write` uses.

When the server reads a repository (that is, without `--no-repo`), it adds tools that find
problems, one for each of docsbot's commands that finds them. Each one reads the repository
again when it's called, so results include applied proposals.

| Tool | Command | Arguments | Returns |
| --- | --- | --- | --- |
| `check` | `check` | `file`, `rule`, `severity`, `base`, `external`, `limit` | counts by severity and rule, a run summary (version, commit, the matching `docsbot check` command, pages read), then findings with file, line, rule and hint, errors first |
| `links` | `links` | the same | the same, for the `links` and `images` rule groups only |
| `audit` | `audit` | `part`, `dimension`, `limit` | the structure and findability scores, each dimension's summary, and the items to fix first, or one dimension's items |
| `agent_ready` | `agent-ready check` | `afdocs`, `sample` | the agent-readiness score, each check's result, and the fixes in priority order with example pages |
| `graph_stats` | `graph stats` | `top` | orphan pages, dead ends, hubs, clusters, click depth and entity naming problems, with files |
| `graph_explain` | `graph explain` | `entity`, `limit` | where a command, flag, config key or term is defined, documented and mentioned, each with file and line |
| `doc_gaps` | `agent gaps` | `since`, `limit` | flags, environment variables, endpoints and config keys the code defines and no page mentions, each with the file and line that defines it |

- `file` takes a page path or a folder such as `docs/guide/`.
- `rule` takes a rule id or a group (`links`, `images`, `structure`, `metadata`, `examples`, `drafts`).
  The `examples` group uses the rename map in `check.renames`. Code validators never run
  from a tool: they run local commands, so they run only with `docsbot check
  --validate-examples`.
- `severity` is the lowest severity to list.
- `base` takes a git ref such as `origin/main` and keeps findings in the files changed
  against it, like `check --changed-only`.
- `since` takes a git ref and adds code items changed or removed since then, with the pages
  that still describe them.
- `base` and `since` must name a commit. docsbot gives git the commit's id, not the text the
  assistant sent, and refuses a value that starts with `-`, which git would read as an
  option.

The commands that make files aren't tools: `graph build`, `graph view` and `graph export`,
`agent-ready generate`, `convert` and `draft`. Run those from the command line.

It also adds page tools for its Markdown pages:

| Tool | Arguments | Returns |
| --- | --- | --- |
| `outline` | `file` | the page's `rev` and its blocks, each with an id, kind, lines, hash and first line |
| `read_block` | `file`, `blocks` | the blocks as Markdown |
| `check_page` | `file` | DocsBot's findings on the page, without fetching external links |
| `guide` | `topic` | how the page tools work: `index`, `edits` or `refusals` |
| `propose_edit` | `file`, `rev`, `summary`, `ops` | with `--propose` only: saves a checked edit as a proposal |

An outline looks like this:

```text
file: docs/guide/install.md
rev: ce07b2a8faba
blocks: 6

b1 frontmatter L1-4 h=fb404075  front matter: title: Install
b2 heading2 L6 h=98c33b0a  ## Requirements
b3 paragraph L8 h=a3a47f7b  A Linux or macOS machine.
b4 heading2 L10 h=42d854b6  ## Download
```

## Search your docs from Claude Code

```bash
claude mcp add docs -- docsbot mcp serve ~/work/docs-repo
```

## Use the network

By default the server doesn't use the network: `check` and `links` don't fetch external
URLs, and `agent_ready` gives docsbot's checks without AFDocs. Start the server with
`--network` to let a call ask for them:

```bash
claude mcp add docs -- docsbot mcp serve ~/work/docs-repo --propose --network
```

- `check` and `links` with `external` fetch every external URL the pages link to, as
  `docsbot links` does.
- `agent_ready` with `afdocs` runs `npx afdocs` (Node 22 or later), against `base_url` when it
  is set and otherwise against a local preview of the repository. It takes a minute or more.

On a server started without `--network`, those calls are refused with `network_off`.

## Find and fix problems from Claude Code

```bash
claude mcp add docs -- docsbot mcp serve ~/work/docs-repo --propose
```

Then ask, for example, "Fix the broken anchors in docs/guide/". The assistant calls `links`
with that folder, reads each page with `outline` and `read_block`, and proposes one edit per
page. Some findings can't be fixed in a page: a link in the site's header (reported "on N of
M pages"), the navigation file, or a missing `llms.txt`. The tool guide tells the assistant
to report those instead.

## Propose edits from Claude Code

With `--propose`, an assistant can propose edits but not make them:

```bash
claude mcp add docs -- docsbot mcp serve ~/work/docs-repo --propose
```

An edit names the page's `rev` and, for each block it replaces or deletes, the block's hash
from the outline. The server reads the page again and refuses the edit if either has changed
since, so an edit can't land on text the assistant didn't read. An edit can also replace or
delete exact words (`find`), or insert a block before or after another.

The server then runs DocsBot's checks, offline, across the whole repository with the edit in
place. It refuses the edit if it adds an error, on this page or on another one. Renaming a
heading that another page links to is refused, because that page's link would break.
Warnings the edit adds are listed with the proposal.

If an edit passes, it's saved in `.docsbot/proposals`: `0001.json` holds the edit and its
findings, and `0001.patch` is a unified diff that `git apply` also accepts. The page itself
doesn't change.

Add `.docsbot/` to `.gitignore` unless you want proposals in version control.

The proposals folder is inside the repository, so a branch can commit files there, symlinks
included. docsbot reads and writes proposals only as regular files in real folders, never
through a symlink. If `.docsbot`, `.docsbot/proposals` or its `applied` or `rejected` folder
is a symlink, saving and reviewing proposals stop with an error that names it. A new proposal
never replaces a file that's already there. `apply` writes a page only inside the
repository, so it refuses a page that's a symlink to a file outside it.

## Review proposals

```bash
docsbot proposals list            # open proposals; [stale] if the page changed since
docsbot proposals show 0001       # summary, new warnings and the diff
docsbot proposals apply 0001      # write the page
docsbot proposals reject 0002     # close it without changing the page
```

`apply` refuses a proposal whose page changed after it was made. Reject it and ask for a new
one. Applied and rejected proposals move to `.docsbot/proposals/applied` and `rejected`.

## Refusals

A refused call changes nothing. It returns `refused: CODE`, what happened, and a fix the
assistant can follow:

| Code | Meaning |
| --- | --- |
| `missing_rev`, `stale_rev` | no `rev`, or the page changed since the outline |
| `block_none` | no block with that id |
| `missing_guard`, `guard_mismatch` | a block replace or delete without the block's hash, or with an old one |
| `find_none`, `find_ambiguous` | the words aren't on the page, or appear more than once without `nth` |
| `overlap` | two operations change the same text |
| `bad_op` | an operation is malformed: unknown `op`, both `block` and `find`, or neither |
| `empty_text`, `no_change` | a replace or insert with no text, or operations that change nothing |
| `new_errors` | the edit adds error-level findings, which are listed |
| `not_a_page` | the path isn't a Markdown page of the repository |
| `network_off` | the call asks for external URLs or AFDocs, and the server was started without `--network` |
| `ref_none` | git doesn't know the ref given as `base` or `since` as a commit, or the ref starts with `-` |
| `missing_summary` | `summary` is empty |

## Serve a knowledge base for the agent

Serve only a folder of notes, not a repository's pages:

```bash
docsbot mcp serve --no-repo --kb ../product-kb
```

`--kb` takes folders or files of Markdown, AsciiDoc, reST or text, and can be repeated.
Then list it in the agent's configuration:

```yaml
agent:
  mcp:
    - name: product-kb
      command: [docsbot, mcp, serve, --no-repo, --kb, ../product-kb]
```

## Serve over HTTP

The server speaks stdio by default. For Streamable HTTP on a local address:

```bash
docsbot mcp serve ./docs-repo --http 127.0.0.1:8765
```

## Related

- [Use docsbot as an agent skill](skill.md)
- [`mcp serve` in the CLI reference](../reference/cli.md#docsbot-mcp-serve)
- [`proposals` in the CLI reference](../reference/cli.md#docsbot-proposals)
- [Why edits are proposals](../decisions.md#d19-edits-over-mcp-are-proposals)
- [MCP server settings for the agent](../reference/configuration.md#agentmcp)
