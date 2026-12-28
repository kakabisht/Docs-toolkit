---
name: docsbot-check-docs
description: Check a documentation folder with docsbot, a command-line tool that reports broken links and anchors, missing images, orphan pages, invalid front matter and weak structure, each with a file and line. Use when asked to check, lint, audit or score Markdown, MDX or HTML docs, find broken links, or fix docsbot findings. Not for proofreading or rewriting prose.
compatibility: Needs the docsbot command on the PATH and a shell to run it, or a connected docsbot MCP server.
---

# Check docs with docsbot

docsbot finds the problems. You run it, explain what it found and suggest fixes.

## Rules

- Report only what docsbot printed. Don't add findings from your own reading, and don't
  guess a file or line. If you notice something else, say that it's yours, not docsbot's.
- If docsbot can't run, say so and stop. Don't check the docs yourself instead.
- Don't edit pages. Suggest a fix, or propose it as described in [Fix findings](#fix-findings).
- Stay off the network unless the person asks: keep `--offline`.

## Before you start

Run `docsbot --version`. If the command isn't found, ask before you install it. It needs
Go 1.26 or later:

```bash
go install github.com/kakabisht/Docs-toolkit/cmd/docsbot@latest
```

Binaries are at <https://github.com/kakabisht/Docs-toolkit/releases>.

If docsbot's MCP tools are connected, use them instead of the commands below.

## Find problems

Replace `docs` with the docs folder. Run commands from the repository's root, where
`docsbot.yml` is.

```bash
docsbot check docs --offline -q -f json                 # every rule
docsbot links docs --offline -q -f json                 # links and images only
docsbot check docs --offline -q -f json --changed-only  # files changed against origin/main
docsbot audit docs -q -f json                           # structure and findability scores
docsbot rules                                           # what each rule means
```

- On a large site the JSON is long. Add `-o FILE` with a temporary file outside the
  repository, then read the parts you need.
- `audit` has no `--offline`. If `docsbot.yml` has a mount with `repo`, or published
  versions with `sitemap`, `audit` fetches them. Ask first.
- To check external links, the person must agree to docsbot requesting each URL. Then run
  `docsbot links docs` without `--offline`.

Exit codes: `0` means no finding at or above the fail level, `1` means there are some, and
`2` means docsbot couldn't run. `1` is a normal result. On `2`, show the error.

## Read the results

`check` and `links` give:

- `summary`: counts for `error`, `warning`, `info` and `total`
- `findings`: each has `rule`, `severity`, `message` and usually `file`, `line`, `hint`,
  `target` and `excerpt`
- `run`: what was read, including `pages`, and `not_fetched` for the URLs that were skipped

`audit` gives a `score`, `part_scores`, `fix_first` (start there) and `dimensions`, whose
`items` have a `file`, `message` and `hint`. Scores are indicators for deciding what to fix first, not
measurements of reader success.

When you report:

1. Give the counts and the number of pages read.
2. List errors first, then warnings, each with file, line, message and hint. Group findings
   that share a cause.
3. Say what wasn't checked, such as external links with `--offline`.
4. If you think a finding is a false positive, still list it and say why.

## Fix findings

With the `propose_edit` tool, call `guide` first, then `outline` and `read_block` for the
page, then `propose_edit`. docsbot checks the edit and saves it as a proposal. The page
doesn't change. Tell the person to review it:

```bash
docsbot proposals list
docsbot proposals show 0001
docsbot proposals apply 0001
```

Never apply a proposal yourself. That's the person's decision.

Without that tool, show each fix as a diff in your reply. To set the tool up in Claude Code,
the person can run:

```bash
claude mcp add docs -- docsbot mcp serve . --propose
```

## MCP tools

| Tool | Use it to |
| --- | --- |
| `check` | list findings, by file, rule or severity |
| `links` | list link and image findings only |
| `check_page` | check one page |
| `audit` | get structure and findability scores, and what to fix first |
| `agent_ready` | score how well AI agents can use the docs |
| `graph_stats` | find orphan pages, dead ends and naming problems |
| `graph_explain` | see where a command, flag or term is documented |
| `doc_gaps` | find what the code defines and no page mentions |
| `outline` | list a page's blocks before an edit |
| `read_block` | read blocks of a page |
| `guide` | learn how edits and refusals work |
| `propose_edit` | save a checked edit for a person to apply |
