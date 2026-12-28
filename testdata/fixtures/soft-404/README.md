# Soft 404 fixture

A small lumen docs site built like a Next.js app that streams its pages. When a
page is missing, the app has already sent `200`, so the not-found page has that
status. The test server in `cmd/soft404_test.go` serves it:

- `/`, `/guide` and `/errors` are pages. `/errors` quotes the marker Next.js
  writes for a missing page, which doesn't make it one.
- `/docs/lumen/retired` answers `404`.
- Every other path under `/docs/` answers `200` with `not-found.html`: an empty
  main region, the marker in the page's data, and a `noindex` tag.
- `/guide` links to two of the soft 404s, one with an anchor, and to the `404`.
