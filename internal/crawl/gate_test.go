package crawl

import (
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// short is a fetched page with little text, as parse.HTML leaves it.
func short(u, text string) *model.Page {
	return &model.Page{URL: u, FinalURL: u, Key: RouteKey(strings.TrimPrefix(u, "https://docs.example.com")), Text: text, Words: len(strings.Fields(text)), Anchors: map[string]bool{}}
}

func TestSplitWalls(t *testing.T) {
	const wall = "Access to the lumen documentation requires authentication. Please sign in to continue. Sign in"
	redirected := short("https://docs.example.com/docs/lumen/release-notes", "Sign in Email Password")
	redirected.FinalURL = "https://docs.example.com/login?next=%2Fdocs%2Flumen%2Frelease-notes"
	signIn := short("https://docs.example.com/login", "Sign in Email Password")
	signIn.PasswordField = true
	renamed := short("https://docs.example.com/docs/lumen/sso-setup", "Set up single sign-on for lumen with your identity provider. See the steps.")
	renamed.FinalURL = "https://docs.example.com/docs/lumen/sso/"
	long := short("https://docs.example.com/docs/lumen/accounts", "Log in to view your keys. "+strings.Repeat("Each key has a name and a scope. ", 60))

	pages := []*model.Page{
		short("https://docs.example.com/docs/lumen/install", wall),
		short("https://docs.example.com/docs/lumen/configure", wall),
		// a wall that names the page it hides is still the same wall
		short("https://docs.example.com/docs/lumen/api", "Members only. The page /docs/lumen/api needs an account. Log in"),
		short("https://docs.example.com/docs/lumen/cli", "Members only. The page /docs/lumen/cli needs an account. Log in"),
		short("https://docs.example.com/docs/lumen/sdk", "Members only. The page /docs/lumen/sdk needs an account. Log in"),
		redirected,
		signIn,
		// not walls: stubs that mention no sign-in, a short page about
		// authentication, a renamed page about single sign-on, a long page
		short("https://docs.example.com/docs/lumen/a", "Coming soon."),
		short("https://docs.example.com/docs/lumen/b", "Coming soon."),
		short("https://docs.example.com/docs/lumen/c", "Coming soon."),
		short("https://docs.example.com/docs/lumen/tokens", "The lumen API requires authentication. Create a token in the console and send it in the Authorization header."),
		renamed,
		long,
	}
	s := &Site{}
	rest := s.splitWalls(pages)

	got := map[string]string{}
	for _, g := range s.Gated {
		got[strings.TrimPrefix(g.URL, "https://docs.example.com")] = g.Why
	}
	want := map[string]string{
		"/docs/lumen/install":       "asks the reader to sign in",
		"/docs/lumen/configure":     "asks the reader to sign in",
		"/docs/lumen/api":           "shares its text with 2 other pages, and the text asks the reader to sign in",
		"/docs/lumen/cli":           "shares its text with 2 other pages, and the text asks the reader to sign in",
		"/docs/lumen/sdk":           "shares its text with 2 other pages, and the text asks the reader to sign in",
		"/docs/lumen/release-notes": "redirects to the sign-in page https://docs.example.com/login?next=%2Fdocs%2Flumen%2Frelease-notes",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %q, want %q", k, got[k], w)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s marked as needing sign-in: %s", k, got[k])
		}
	}

	// the walls and the sign-in page leave the pages, and stay link targets
	var keys []string
	for _, p := range rest {
		keys = append(keys, p.Key)
	}
	if strings.Join(keys, " ") != "/docs/lumen/a /docs/lumen/b /docs/lumen/c /docs/lumen/tokens /docs/lumen/sso-setup /docs/lumen/accounts" {
		t.Errorf("pages left: %v", keys)
	}
	targets := map[string]string{}
	for _, p := range s.Targets() {
		targets[strings.TrimPrefix(p.Key, "docs.example.com")] = p.NotChecked
	}
	if len(targets) != 7 {
		t.Errorf("targets: %v", targets)
	}
	if why := targets["/docs/lumen/release-notes"]; !strings.HasPrefix(why, "needs sign-in:") {
		t.Errorf("redirected wall keyed by the URL asked for: %v", targets)
	}
	if why := targets["/login"]; why != "the site's sign-in page" {
		t.Errorf("sign-in page: %q", why)
	}
}

// A site with no walls is left as it is.
func TestSplitWallsNone(t *testing.T) {
	s := &Site{}
	pages := []*model.Page{short("https://docs.example.com/docs/lumen/install", "Install lumen with the installer.")}
	if rest := s.splitWalls(pages); len(rest) != 1 || len(s.Gated) != 0 || len(s.Targets()) != 0 {
		t.Errorf("rest %d, gated %v, targets %d", len(rest), s.Gated, len(s.Targets()))
	}
}
