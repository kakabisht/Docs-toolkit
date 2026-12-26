# Sign-in wall fixture

A small lumen docs site whose product pages are behind a sign-in wall. The
test server in `cmd/signin_test.go` serves it like the site the case came
from:

- `/`, `/guide` and `/tokens` are public pages. Every page has a "Sign in"
  link in its header, and `/tokens` is a short page about authentication:
  neither makes a page a wall.
- `/docs/lumen/install`, `/docs/lumen/quickstart`, `/docs/lumen/configure`
  and `/docs/lumen/api` answer with `200` and the same small page,
  `wall.html`, whatever the path.
- `/docs/lumen/release-notes` redirects to `/login`, the sign-in page
  (`login.html`).
- `/guide` links to `/docs/lumen/install#configure`: the anchor is on a page
  docsbot can't read, so it must not be reported missing.

Every URL is in `sitemap.xml`.
