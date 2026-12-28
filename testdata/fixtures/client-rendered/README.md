# Client-rendered fixture

A small lumen docs site where some pages are drawn in the browser. The test
server in `cmd/scripted_test.go` serves it:

- `/` and `/guide` have their text in the HTML.
- `/docs/lumen/player` has only a video: little text, but not an empty page.
- `/docs/lumen/api`, `/docs/lumen/cli` and `/docs/lumen/sdk` answer with
  `shell.html`: a header, an empty main region, and a script that draws the
  page.
- `/guide` links to `/docs/lumen/api#errors`. docsbot can't see that anchor, so
  it must not be reported missing.
- Only the shell's header links to `/docs/lumen/player`, so the player page
  isn't an orphan.
