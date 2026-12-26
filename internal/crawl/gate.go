package crawl

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/model"
	"github.com/kakabisht/Docs-toolkit/internal/parse"
)

// A sign-in wall is a short page a site serves in place of the page asked
// for, often with status 200. docsbot reads it, but it isn't the docs: its
// text, links and anchors say nothing about the page behind it.

// minWallCopies is how many pages must share a text for the text alone,
// with a mention of signing in, to make them a wall.
const minWallCopies = 3

// signInPath matches the path of a sign-in page: /login, /sign-in,
// /users/sign_in, /oauth/authorize.
var signInPath = regexp.MustCompile(`(?i)(^|/)(log[-_]?in|log[-_]?on|sign[-_]?in)(/|\.|$)|(^|/)oauth2?/authori[sz]e(/|$)`)

// signInHost matches a host that only serves sign-in: login.example.com.
var signInHost = regexp.MustCompile(`(?i)^(login|signin|sso|auth|accounts)\.`)

// signInWords put the ways of saying "sign in" in one form, so the phrases
// below list each once.
var signInWords = strings.NewReplacer(
	"log in", "sign in", "log-in", "sign in", "login", "sign in", "sign-in", "sign in", "signin", "sign in",
	"logged in", "signed in", "logged-in", "signed in",
)

// askPhrases ask the reader to sign in before they can read on. Any one of
// them makes a short page a wall.
var askPhrases = []string{
	"sign in to continue", "sign in to view", "sign in to access", "sign in to read", "sign in to see",
	"please sign in", "must be signed in", "need to sign in", "sign in required", "requires sign in",
}

// mentionPhrases mention signing in without asking for it: on one page they
// may be about the product, so they count only when pages share their text.
var mentionPhrases = []string{"sign in", "requires authentication", "authentication required", "authentication is required"}

// wallText is the text of a short page, lower case, with the ways of saying
// "sign in" in one form, or "" when the page isn't short.
func wallText(p *model.Page) string {
	if p.Words > parse.ShortTextWords || p.Err != "" {
		return ""
	}
	t := strings.ToLower(strings.Join(strings.Fields(p.Title+" "+p.Text), " "))
	return signInWords.Replace(t)
}

// fingerprint is a page's text without what changes from one URL to the
// next (paths, URLs, numbers), so copies of one wall that name the page
// they hide are still the same.
func fingerprint(text string) string {
	var keep []string
	for _, w := range strings.Fields(text) {
		if strings.ContainsAny(w, "/0123456789") {
			continue
		}
		keep = append(keep, w)
	}
	return strings.Join(keep, " ")
}

func containsAny(s string, phrases []string) bool {
	for _, p := range phrases {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// isSignInURL reports whether u is a sign-in page's address.
func isSignInURL(u string) bool {
	pu, err := url.Parse(u)
	if err != nil {
		return false
	}
	return signInPath.MatchString(pu.Path) || signInHost.MatchString(pu.Host)
}

// wallReason says why p is a sign-in wall, or "" when it isn't. copies is
// how many short pages have p's text.
func wallReason(p *model.Page, text string, copies int) string {
	if text == "" {
		return ""
	}
	if p.Redirected() && isSignInURL(p.FinalURL) {
		return "redirects to the sign-in page " + p.FinalURL
	}
	if containsAny(text, askPhrases) || p.PasswordField {
		return "asks the reader to sign in"
	}
	if copies >= minWallCopies && containsAny(text, mentionPhrases) {
		return fmt.Sprintf("shares its text with %d other pages, and the text asks the reader to sign in", copies-1)
	}
	return ""
}

// splitWalls takes the sign-in walls out of pages: they become link targets
// that aren't checked, as pages a run leaves out are (D24), and are listed in
// s.Gated. The site's own sign-in page is left out the same way, but isn't a
// page that needs sign-in. It returns the pages that are left, in order.
func (s *Site) splitWalls(pages []*model.Page) []*model.Page {
	texts := make([]string, len(pages))
	copies := map[string]int{}
	for i, p := range pages {
		if texts[i] = wallText(p); texts[i] != "" {
			copies[fingerprint(texts[i])]++
		}
	}
	var rest []*model.Page
	for i, p := range pages {
		signInPage := !p.Redirected() && isSignInURL(p.URL)
		why := wallReason(p, texts[i], copies[fingerprint(texts[i])])
		switch {
		case why == "":
			rest = append(rest, p)
			continue
		case signInPage:
			p.NotChecked = "the site's sign-in page"
		default:
			p.NotChecked = "needs sign-in: the page " + why
			s.Gated = append(s.Gated, model.Gated{URL: p.URL, Why: why})
			if p.Redirected() {
				// keyed by the page asked for, so walls that redirect to
				// the sign-in page don't fold into one page
				p.Key = NormalizeURL(mustParse(p.URL))
				p.Aliases = nil
			}
		}
		p.Anchors = nil // the wall's anchors aren't the page's
		s.targets = append(s.targets, p)
	}
	return rest
}

// GatedNote says how many pages need sign-in and so aren't scored, with the
// first few, or "" when none do.
func (s *Site) GatedNote() string {
	var urls []string
	for _, g := range s.Gated {
		urls = append(urls, g.URL)
	}
	return finding.GatedNote(urls)
}
