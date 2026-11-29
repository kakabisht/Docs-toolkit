---
title: "One command line for the jobs docs teams script by hand"
description: "docsbot is an open-source toolkit for documentation teams: checks, a knowledge graph, audits, agent readiness, AsciiDoc conversion, cited drafts, and a documentation agent that waits for a person to approve."
status: draft
author: "Hridyesh Bisht"
date: "[placeholder: publication date]"
---

# One command line for the jobs docs teams script by hand

Most documentation teams have a folder of scripts. One checks links before a release. One
turns AsciiDoc into Markdown for a migration that is always nearly finished. Another builds
an llms.txt file because someone asked whether the docs work with AI assistants. Each
script solves one problem for one repository, and each one quietly stops working when the
site generator changes.

docsbot is an attempt to put those jobs into one tool. It is a single Go binary, open
source under the Apache License 2.0, that reads a local docs repository or a live site.
It checks the docs, builds a knowledge graph of them, audits them, measures how well AI
agents can use them, converts AsciiDoc, and writes cited drafts. It also includes a
documentation agent that finds what the code defines and the docs miss, and drafts the
fix. This post explains what it does and, as importantly, what it refuses to do.

## Five rules

The tool is built around five rules, because documentation tooling fails in predictable
ways when it doesn't follow them.

**No silent edits.** Tools that "fix" content tend to fix it wrongly in a few places nobody
notices. docsbot never changes your source. The converter, the agent-file generator, the
drafting command and the agent all write to a separate folder and refuse to write into the
docs. Anything they could not carry over exactly goes into a report, with the file and line.

**No publishing.** Nothing is pushed, deployed or posted. A person decides what ships. Even
the agent can only add a new page after a person has verified every claim in it and
approved it, and it never overwrites a page that exists.

**Nothing leaves the machine unless you say so.** Only drafting and the agent can use a
language model. Both work without one, they use a local model when you configure one, and
they refuse to send passages from your repository anywhere else unless you set
`allow_remote`. The same goes for any remote server the agent asks for context.

**Evidence over opinion.** Every finding, graph edge and draft statement carries the file
and line it came from. Scores come with the method that produced them, and they are labelled
as indicators, not measurements of whether readers succeed.

**Rules, not models, for analysis.** Checks, entity extraction and scoring follow fixed
rules, so the same docs always give the same result. A model may write prose, but it never
decides whether something is correct.

## What it does

`check` covers the basics a docs CI job should catch: broken links and anchors, missing
images, orphan pages, skipped heading levels, invalid front matter and leftover TODOs.
There are 31 rules, each with a severity you can change. It understands how Hugo, MkDocs,
Docusaurus and friends turn files into URLs, so a link that works on the published site is
not reported as broken. In a pull request it can report on changed files only, as
annotations, through a GitHub Action that runs one command.

`graph` builds a knowledge graph: pages and sections, but also the commands, flags,
configuration keys, endpoints and terms the docs talk about. Each edge records whether it is
explicit (a link), extracted (found by a rule) or inferred (two pages look alike). That
makes questions such as "which pages mention this setting, and does any page define it?"
answerable with a file and line for each answer.

`audit` scores structure and findability against fixed rules and produces a fix-first list.
Give it the tasks your readers have, and a log of what they search for, and it tests
whether search finds the right page. The weights are starting values, and the report says
so.

`agent-ready` wraps [AFDocs](https://afdocs.dev), the agent-friendly documentation checks,
with a deterministic sample of pages so the same site gives the same result, and it leads
with the blocking problem when AFDocs caps a score. It works on a repository before anything
is deployed, through a local preview, and leaves out the checks only the real host can
answer. It can also generate llms.txt and Markdown copies of pages into a folder you review.

`convert` turns AsciiDoc into Markdown without Pandoc. Its main feature is the report: every
admonition title it had to approximate, every conditional it could not evaluate, every cross
reference it could not resolve. A content check afterwards lists source lines whose words
did not make it into the output. During development it was run over the public Asciidoctor
documentation (95 pages); the problems that run turned up are now regression tests.

`draft` writes a best-practice draft on a topic from the repository's own pages, in which
every statement cites the passage it came from. It then extracts the details a reviewer must
check (numbers, versions, flags, commands, defaults) and checks each against the cited
passage and against the repository itself: a default in the docs that differs from the
config schema is reported as a conflict. Interview transcripts can be added as an extra
source. A model can write the prose, but a model is not trusted: an invented number shows
up as "not found in the cited source", and a sentence without a real citation is marked
uncited. A reviewer works through the checklist with `draft verify`, and `check` fails the
page if it is marked ready while claims are still open.

## The documentation agent

The newest part, `agent`, puts those pieces together to answer a question every docs team
has: what has the product grown that the docs don't cover yet?

It runs five fixed steps on a repository. First it reads the code for command-line flags,
environment variables, HTTP endpoints and configuration keys, and looks for each one in the
docs. Given a git ref, it also reads what a branch changed: a default that changed while a
page still gives the old one is reported as outdated, and a flag that was removed while a
page still names it is reported as stale. The gaps are grouped into pages: a new reference
page, or an update to the page that already documents the neighbouring settings.

Code says what a flag is called and what its default is; it rarely says why anyone would use
it. So, second, the agent asks the servers you list for product context over the Model
Context Protocol, and cites what comes back. docsbot can be that server itself:
`docsbot mcp serve` turns a folder of product notes into a knowledge base, and the same
command gives Claude Code, or any MCP client, search over your docs.

Third, it drafts each page with `draft`, citing the code, the context and the existing docs.
Fourth, it validates the draft: examples must parse, every flag in a shell example must exist
in the code, links must resolve, and no fact may contradict the repository. Fifth, it scores
the draft out of 100 and applies a gate. A contradicted fact or an invented flag blocks a
draft whatever its score.

Then it stops. A person reads the draft, verifies each claim and approves it. Only then can
`agent approve --publish` add the new page to the docs. For pages that already exist, the
agent writes the proposed changes as a diff and leaves applying them to a person.

## What it isn't yet

It is not finished. The audit thresholds need tuning on real sites, and an information
architecture review is deferred until there is a rubric to apply. The agent-readiness
regression fixture still needs findings from a real site added. The agent reads the common
frameworks for Go, Python and Node, not every way a program can define a flag. Decisions and
their reasons are written down in the repository, so you can see why it works the way it
does and argue with it.

## Try it

With Go 1.26 or later:

```bash
go install github.com/kakabisht/Docs-toolkit/cmd/docsbot@latest
docsbot check docs --offline
```

The [getting started guide](https://hridyesh.dev/docsbot/getting-started/) goes from
installing to a check on every pull request in about ten minutes. The rest of the
documentation is at [hridyesh.dev/docsbot](https://hridyesh.dev/docsbot/), and the code is at
[github.com/kakabisht/Docs-toolkit](https://github.com/kakabisht/Docs-toolkit). Issues and
pull requests are welcome; the
[contributing guide](https://github.com/kakabisht/Docs-toolkit/blob/main/CONTRIBUTING.md)
explains how.
