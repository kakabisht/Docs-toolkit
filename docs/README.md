---
title: docsbot documentation
description: Guides and reference for docsbot, a command-line toolkit for documentation teams.
---

# docsbot documentation

docsbot is a command-line toolkit for documentation teams: one Go binary that checks,
maps, audits, converts and drafts docs, without editing your content or sending it
anywhere you have not configured.

## Start here

- [Get started](getting-started.md): install docsbot, run your first check, add a
  configuration file and run it on every pull request.

## Solutions

| Guide | Use it to |
| --- | --- |
| [Check links, structure, front matter and examples](solutions/check.md) | catch broken links, missing images, orphan pages, invalid front matter and outdated examples before they ship |
| [Explore the knowledge graph](solutions/graph.md) | see which pages document which commands, flags and settings, and where they disagree |
| [Audit structure and findability](solutions/audit.md) | score a docs set and get a ranked list of what to fix first |
| [Make docs agent-ready](solutions/agent-ready.md) | score how well AI agents can use the docs, and generate `llms.txt` and Markdown copies |
| [Convert AsciiDoc to Markdown](solutions/convert.md) | migrate with a report of everything that did not convert exactly |
| [Draft cited pages](solutions/draft.md) | start a page from your repository and transcripts, with a citation on every statement |
| [Run the documentation agent](solutions/agent.md) | find what the code defines that the docs miss, draft the fix, and approve it |
| [Serve docs over MCP](solutions/mcp.md) | let Claude Code or any MCP client search your docs, find problems in them and propose fixes |
| [Use docsbot as an agent skill](solutions/skill.md) | have Claude, Codex, ChatGPT or Gemini CLI run docsbot and explain the findings |
| [Run docsbot in CI](solutions/ci.md) | gate pull requests with the GitHub Action, SARIF or JUnit |

## Reference

- [Command-line reference](reference/cli.md): every command and flag
- [Configuration reference](reference/configuration.md): every key in `docsbot.yml`
- [Check rules](reference/rules.md): the 41 rules, their groups and severities
- [File formats](reference/file-formats.md): vocabulary, tasks, query log, templates and
  the files docsbot writes

## Background

- [Changelog](improvements.md): what changed in each release, from v0.6.3 back to v0.4.0
- [Design decisions](decisions.md): what was decided and why
- [Contributing](https://github.com/kakabisht/Docs-toolkit/blob/main/CONTRIBUTING.md): how to report a bug, propose a change or send a pull
  request
