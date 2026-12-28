---
title: Use docsbot as an agent skill
description: Install the docsbot skill in Claude, Codex, ChatGPT, Gemini CLI or Antigravity, so an assistant runs docsbot on your docs and explains the findings.
---

# Use docsbot as an agent skill

The skill in
[`skills/docsbot-check-docs`](https://github.com/kakabisht/Docs-toolkit/tree/main/skills/docsbot-check-docs)
tells an AI assistant how to run docsbot, read its results and suggest fixes. It uses the
[Agent Skills](https://agentskills.io) format, so one folder works in several assistants.

docsbot still finds the problems, with its own rules. The skill tells the assistant to
report only what docsbot printed, to stay off the network unless you ask, and not to edit
your pages. These are instructions, not a lock: the assistant's own permission settings
decide what it can do.

What the assistant reads, including docsbot's output and your pages, goes to the company
that runs its model.

## Before you begin

[Install docsbot](../getting-started.md#1-install-docsbot) on the machine where the
assistant runs commands, and get a copy of this repository:

```bash
go install github.com/kakabisht/Docs-toolkit/cmd/docsbot@latest
git clone https://github.com/kakabisht/Docs-toolkit.git
```

## Install the skill

Copy the folder to where your assistant looks for skills. These paths install it for one
docs repository, here `~/work/docs-repo`:

| Assistant | Folder in the repository |
| --- | --- |
| Claude Code | `.claude/skills/` |
| Codex, ChatGPT desktop app, Gemini CLI, Antigravity | `.agents/skills/` |

For Claude Code:

```bash
mkdir -p ~/work/docs-repo/.claude/skills
cp -R Docs-toolkit/skills/docsbot-check-docs ~/work/docs-repo/.claude/skills/
```

For the others:

```bash
mkdir -p ~/work/docs-repo/.agents/skills
cp -R Docs-toolkit/skills/docsbot-check-docs ~/work/docs-repo/.agents/skills/
```

Commit the folder to share the skill with your team. Start a new session if the assistant
doesn't find it.

### Claude on the web

Claude on the web runs commands in its own sandbox, not on your machine. The sandbox needs
a Linux build of docsbot, and you upload the docs to the chat.

1. Download the Linux archive from the
   [releases page](https://github.com/kakabisht/Docs-toolkit/releases) and unpack it.
2. Zip the `docsbot-check-docs` folder and
   [upload it as a skill](https://support.claude.com/en/articles/12512180-use-skills-in-claude).
3. In a chat, upload the `docsbot` binary and a ZIP file of your docs, and ask Claude to
   check them.

## Use it

Ask for what you want:

- "Check the docs with docsbot."
- "Find the broken links in `docs/guide`."
- "Audit the docs and tell me what to fix first."

If the assistant doesn't pick the skill, name it: `/docsbot-check-docs` in Claude Code,
`$docsbot-check-docs` in Codex, `@docsbot-check-docs` in ChatGPT.

## Let the assistant propose fixes

With the skill alone, the assistant shows fixes in its reply. To have docsbot check each fix
and save it for you to apply, also connect the MCP server. In Claude Code:

```bash
claude mcp add docs -- docsbot mcp serve ~/work/docs-repo --propose
```

Then review what it proposes with `docsbot proposals`. See
[Serve docs over MCP](mcp.md#propose-edits-from-claude-code).

## Other assistants

- **An assistant that runs local MCP servers** doesn't need the skill. Set it to start
  `docsbot mcp serve ~/work/docs-repo` over stdio.
- **A Gemini Gem or a custom GPT** has instructions and files, but can't run docsbot on your
  machine. The model would judge the docs itself, so there isn't a version for them.

## Related

- [Serve docs over MCP](mcp.md)
- [Check links, structure, front matter and examples](check.md)
- [Why the skill only runs docsbot](../decisions.md#d28-one-agent-skill-that-runs-docsbot)
