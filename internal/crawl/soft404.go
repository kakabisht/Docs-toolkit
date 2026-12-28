package crawl

import (
	"regexp"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// nextNotFound matches the digest Next.js writes in a page's data when the
// page called notFound(): NEXT_NOT_FOUND before version 15.
var nextNotFound = regexp.MustCompile(`digest\\*":\\*"NEXT_(HTTP_ERROR_FALLBACK;404|NOT_FOUND)\\*"`)

// softNotFound returns the page r holds when it is a soft 404: a not-found
// page answered with a 2xx status. It is nil for any other response. Next.js
// does this when it has sent the status before it knows the page is missing.
// The digest alone isn't proof, since a page can quote it: Next.js also marks
// the page noindex, and there is little or no text where the content goes.
func softNotFound(r *fetch.Response) *model.Page {
	if !r.OK() || !looksHTML(r) || !nextNotFound.Match(r.Body) {
		return nil
	}
	p := parse.HTML(r.Body)
	if !p.NoIndex || p.Words > parse.ShortTextWords {
		return nil
	}
	p.SoftNotFound = true
	p.Err = "not found, but answered with a success status"
	return p
}

// SoftNotFound are the URLs that answered 200 with a not-found page (live
// mode), in order.
func (s *Site) SoftNotFound() []string {
	var urls []string
	for _, p := range s.Pages {
		if p.SoftNotFound {
			urls = append(urls, p.URL)
		}
	}
	return urls
}

// SoftNotFoundNote says how many URLs answered 200 with a not-found page and
// so aren't scored, with the first few, or "" when none did.
func (s *Site) SoftNotFoundNote() string { return finding.SoftNotFoundNote(s.SoftNotFound()) }
