# AGENTS.md

This repository is docsbot, a Go command-line tool that checks docs. The rules
for contributors are in [CONTRIBUTING.md](CONTRIBUTING.md), and design
decisions and their reasons are in [docs/decisions.md](docs/decisions.md).
Read both before your first change. If this file and those disagree, they win.

## Build and check

- Build: `make build` (writes `./docsbot`)
- Test: `make test`. Tests never use the network; HTTP is faked.
- Lint: `make lint` (`gofmt` and `go vet`)
- CI also runs `go test -race ./...` and
  `./docsbot links testdata/site --offline --fail-level off -q`.

Run all of them before you say a change is done.

## Rules a change must keep

The five principles in CONTRIBUTING.md are not negotiable. In short: docsbot
never edits the user's content, never publishes, sends nothing off the machine
unless configured, gives the file and line for every finding, and uses rules,
not models, for analysis.

## Generated files

- Golden files in `testdata/` (`expected.json` and others) are generated.
  Don't edit them by hand. Run the package's tests with `-update`, then read
  the whole diff and explain every change in it.
- `docsbot`, `docsbot-graph.db` and `dist/` are build output. Don't commit them.

## Tests and fixtures

- Write or change a test before the code, and make every change come with one.
- Fixtures use the placeholder product **lumen**. Never add real company
  content, real names, or text copied from other docs.
- A new check rule is registered in `internal/finding/rules.go`, exercised in
  `testdata/fixtures/broken`, and documented in `docs/reference/rules.md`.

## Docs

The user docs are in `docs/`.

- Check them: `./docsbot check docs --offline`. Expect five findings that
  aren't problems: two `link-missing-file` errors for
  `../docsbot.example.yml`, which is outside `docs/`; `page-orphan` on
  `docs/blog/introducing-docsbot.md`; and two `content-todo-mention` in
  `docs/improvements.md`. Anything else is yours to fix.
- The reference pages follow the code. Change them in the same pull request,
  and take the details from the code, not from other pages:

  | Page | Source of truth |
  | --- | --- |
  | `docs/reference/cli.md` | the flags in `cmd/*.go` and `docsbot <command> --help` |
  | `docs/reference/configuration.md` | `internal/config/config.go` and `docsbot.example.yml` |
  | `docs/reference/rules.md` | `internal/finding/rules.go` and `docsbot rules` |

- `docs/improvements.md` is the changelog. Add to the section for the next
  release; don't change released sections.
- `docs/decisions.md`: add a new decision; don't rewrite old ones except to
  say which later decision replaces them.
- Posts in `docs/blog/` describe docsbot when they were published. Don't
  update their facts, such as the number of rules.
- Write plain British English: short sentences, active voice, no marketing
  words. Say what happens and what to do next. Examples use the placeholder
  product lumen and `docs.example.com`, except on pages about a real project,
  such as the OpenTelemetry Collector.

## What not to change without asking

- A decision in `docs/decisions.md`. If a change reverses one, say which and
  why, and record the new decision.
- Rule IDs and the JSON, SARIF and JUnit output. Scripts and CI depend on them.
  Add fields; don't rename or remove them.
- Anything that sends data off the machine, or makes `check` slower by
  default.

## Checking facts

- Take behaviour from the code and its tests, not from other docs pages.
- When you fix a false positive, add the real case it came from to a test,
  with the product renamed to lumen.
- When a change affects what docsbot reports on a real site, run it on that
  site and give the numbers before and after.

## Pull requests

- One change per pull request. File other bugs you find as issues.
- Describe what you checked, how, and with which version (`docsbot --version`).
- Say if an AI tool helped. A person reviews every change before it merges.
