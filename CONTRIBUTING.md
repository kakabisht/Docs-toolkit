# Contributing to docsbot

Thanks for helping. Bug reports, documentation fixes, new rules and pull requests are all
welcome. This guide covers how to report a problem, set up the code, make a change and get
it merged.

If you work with an AI coding agent, point it at [AGENTS.md](AGENTS.md). It sums up these
rules for agents and links back here.

## Ways to contribute

- **Report a bug.** Open an [issue](https://github.com/kakabisht/Docs-toolkit/issues) with
  the command you ran, what you expected and what happened. Include `docsbot --version`
  and, if you can, a small docs folder that reproduces it. Run with `-f json` if the text
  output hides the detail.
- **Propose a feature or a change in behaviour.** Open an issue first, so we can agree on
  the approach before you write code. Design decisions and their reasons are recorded in
  [docs/decisions.md](docs/decisions.md); if your change reverses one, say which.
- **Improve the docs.** The user docs are in [docs/](docs/). Small fixes can go straight
  to a pull request.
- **Try it on real docs.** Running docsbot on a public docs site and reporting false
  positives is one of the most useful things you can do.

## Principles every change must keep

These are what make docsbot safe to run on anyone's docs. A pull request that breaks one
will not be merged, however useful it is.

1. **No silent edits.** docsbot never changes the user's content. Commands that produce
   files write to a separate folder and refuse to write into the source. Whatever could not
   be carried over exactly is reported.
2. **No publishing.** Nothing is pushed, deployed or posted. `agent approve --publish`
   writes a new page only after a person has verified every claim, and never overwrites one
   without `--force`.
3. **Nothing leaves the machine unless configured.** Only `draft` and `agent` can use a
   model, only when one is configured, and only a local one unless `allow_remote` is set.
   The same goes for remote MCP servers.
4. **Evidence over opinion.** Every finding, graph edge and draft claim carries the file
   and line it comes from. Scores state their method.
5. **Rules, not models, for analysis.** Checks, entity extraction and scoring are
   deterministic: the same input gives the same output.

## Set up

You need:

- Go, the version in [`go.mod`](go.mod) (1.26 or later)
- `make`
- Node 22 or later, only to run `agent-ready check` against AFDocs for real

```bash
git clone https://github.com/kakabisht/Docs-toolkit.git
cd Docs-toolkit
make build          # ./docsbot
make test           # all tests; the network is faked
make lint           # gofmt and go vet
```

Try your build on the fixtures:

```bash
./docsbot check testdata/fixtures/broken --offline
./docsbot audit testdata/fixtures/graph
make serve-example  # serves testdata/site as a live site on :8484
```

## How the code is organised

| Path | What is there |
| --- | --- |
| `cmd/docsbot/` | `main`; nothing else |
| `cmd/` | one file per command: flags, help text, and wiring to the packages below |
| `internal/config/` | `docsbot.yml` loading and defaults |
| `internal/crawl/`, `internal/fetch/`, `internal/parse/` | reading local repos and live sites: content roots, navigation, front matter, links, the polite HTTP client and cache |
| `internal/check/`, `internal/finding/` | `check` and the rule registry (`finding/rules.go`) |
| `internal/kg/`, `internal/graph/` | the knowledge graph, its SQLite store, exports and viewer |
| `internal/audit/`, `internal/doctype/`, `internal/search/` | `audit`, content-type detection and the BM25 index |
| `internal/readiness/`, `internal/agentready/` | `agent-ready check` (AFDocs wrapper) and `generate` |
| `internal/convert/` | the AsciiDoc converter |
| `internal/draft/` | `draft`: sources, templates, the claim ledger, model providers and prompts |
| `internal/gaps/`, `internal/agent/`, `internal/mcpctx/` | the documentation agent, its evaluation, and the MCP client and server |
| `skills/` | the agent skill; `cmd/skill_test.go` checks the commands and tools it names |
| `testdata/` | fixtures and golden files |
| `docs/` | user documentation and design decisions |

## Make a change

1. Create a branch from `main`.
2. Write or update a test first. Every change needs one.
3. Make the change. Keep it to one thing.
4. Run `make test` and `make lint`.
5. Update the docs if behaviour, a flag, a config key or a rule changed (see below).
6. Open a pull request.

### Tests and fixtures

- Tests never touch the network; HTTP is faked. Keep it that way.
- Fixtures live in `testdata/fixtures/` and use the placeholder product **lumen** and
  synthetic transcripts. Never add real customer or company content, real names, or text
  copied from someone else's docs.
- Several packages compare output with golden files (`check`, `audit`, `kg`,
  `agentready`, `convert`, `draft`). After an intended change in output, regenerate them
  and review the diff before committing:

  ```bash
  go test ./internal/convert -update
  git diff testdata/
  ```

### Adding a check rule

1. Register it in [`internal/finding/rules.go`](internal/finding/rules.go) with an ID,
   group, default severity and a one-line summary. IDs are lower case, hyphenated, and
   start with what they are about (`link-`, `image-`, `heading-` …).
2. Emit findings from `internal/check/` with a file, line, message and a hint that says
   how to fix it.
3. Add a case to the `broken` fixture, and make sure the `clean` fixture still has no
   findings.
4. Add the rule to [docs/reference/rules.md](docs/reference/rules.md).

Prefer `warning` for a new rule unless it is certainly a defect.

### Adding a flag or a config key

- Add the key to `internal/config/config.go` with a comment, and to
  [`docsbot.example.yml`](docsbot.example.yml) with its default.
- Flags override the config; the config overrides the defaults.
- Document both in [docs/reference/cli.md](docs/reference/cli.md) and
  [docs/reference/configuration.md](docs/reference/configuration.md).

### Writing user-facing text

Help text, report text and docs are part of the product.

- Plain British English, short sentences, active voice.
- Say what happened and what to do next. Every finding has a hint.
- No marketing words. Scores are "indicators", not measurements.

## Pull requests

- One change per pull request, with a short description of what changed and why. Link the
  issue it closes.
- CI runs `gofmt`, `go vet`, the tests with the race detector, and docsbot's own link
  check on `testdata/site`. Run `make test` and `make lint` locally first.
- A maintainer will review it. Expect questions about tests, and about the principles
  above.

## Releases

Maintainers tag releases as `vX.Y.Z`. Pushing the tag runs GoReleaser, which builds
binaries for Linux, macOS and Windows (amd64 and arm64) and publishes them on the
[releases page](https://github.com/kakabisht/Docs-toolkit/releases).
Syft writes an SPDX SBOM for each archive. The release workflow then attests every file in
`checksums.txt` and attaches the Sigstore bundle and in-toto provenance to the release.

## Licence

By contributing, you agree that your contributions are licensed under the
[Apache License 2.0](LICENSE).
