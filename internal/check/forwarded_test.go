package check

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/fetch"
)

// A docs site that moved its sections forwards old anchors with a script. An
// anchor in the script's map leads to the new address: the link can be
// updated. An anchor the map doesn't list lands on the script's fallback
// page, which is a lost section, not a working link.
func TestForwardedExternalAnchors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/documentation/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><body><h1 id="docs">Docs</h1><script>(function(){var o={"#security_authz":"security/authorization"},n=window.location.hash;if(n&&o[n])window.location.replace("/44/"+o[n]);else window.location.replace("/44/getting-started/introduction")})()</script></body></html>`))
	})
	mux.HandleFunc("/router/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><body><h1 id="docs">Docs</h1><script>route(location.hash); location.replace(target)</script></body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "docs"), 0o755)
	os.WriteFile(filepath.Join(dir, "docs", "index.md"), []byte("---\ntitle: Lumen\n---\n\n"+
		"- [authz]("+srv.URL+"/documentation/#security_authz)\n"+
		"- [topics]("+srv.URL+"/documentation/#quickstart_createtopic)\n"+
		"- [routed]("+srv.URL+"/router/#anything)\n"), 0o644)
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	client := fetch.New(fetch.Options{Timeout: time.Second, Retries: 1, Backoff: 10 * time.Millisecond})
	got := map[string]string{}
	msgs := map[string]string{}
	for _, f := range Run(context.Background(), s, Options{Client: client, ExternalAnchor: true, CheckLocalhost: true}) {
		k := f.Target[strings.Index(f.Target, "#")+1:]
		got[k], msgs[k] = f.Rule, f.Message
	}
	want := map[string]string{
		"security_authz":         "link-external-redirect",
		"quickstart_createtopic": "link-external-anchor",
		"anything":               "link-external-unverified",
	}
	for k, rule := range want {
		if got[k] != rule {
			t.Errorf("#%s: %s (%s), want %s", k, got[k], msgs[k], rule)
		}
	}
	if !strings.Contains(msgs["security_authz"], "security/authorization") {
		t.Errorf("the redirect doesn't say where the anchor leads: %s", msgs["security_authz"])
	}
	if !strings.Contains(msgs["quickstart_createtopic"], "doesn't list") {
		t.Errorf("the lost anchor's message: %s", msgs["quickstart_createtopic"])
	}
}
