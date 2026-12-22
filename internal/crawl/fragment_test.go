package crawl

import (
	"path/filepath"
	"testing"
)

// A text fragment (#:~:text=) asks the browser to highlight text; it names no
// id, so it is not checked as an anchor, on its own or after a heading id.
func TestTextFragments(t *testing.T) {
	s, err := LoadLocal(filepath.Join("..", "..", "testdata", "site"), LocalOptions{BaseURL: "https://docs.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	install := s.Page("/guide/install")
	for href, want := range map[string]string{
		"configure.md#:~:text=port":          "",
		"configure.md#options:~:text=port":   "options",
		"#:~:text=requirements":              "",
		"https://other.example.com/#:~:text": "",
	} {
		tg := s.Resolve(install, href)
		if tg.Fragment != want {
			t.Errorf("%s: fragment %q, want %q", href, tg.Fragment, want)
		}
	}
	if tg := s.Resolve(install, "#:~:text=requirements"); tg.Kind != KindOther {
		t.Errorf("a bare text fragment: %+v, want other", tg)
	}
}

// Cloudflare replaces an email address with a link to
// /cdn-cgi/l/email-protection, which a script turns back into mailto:.
func TestCloudflareEmailLinks(t *testing.T) {
	s, err := LoadLocal(filepath.Join("..", "..", "testdata", "site"), LocalOptions{BaseURL: "https://docs.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	install := s.Page("/guide/install")
	for _, href := range []string{"/cdn-cgi/l/email-protection#6b0a", "https://docs.example.com/cdn-cgi/l/email-protection", "../cdn-cgi/l/email-protection#1"} {
		if tg := s.Resolve(install, href); tg.Kind != KindOther {
			t.Errorf("%s: %+v, want other", href, tg)
		}
	}
}
