package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/fetch"
)

// upstream makes a repository with a docs folder and a file outside it, on a
// branch and a tag, and returns its file:// URL.
func upstream(t *testing.T) (string, func(msg string)) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=lumen", "-c", "user.email=lumen@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	os.MkdirAll(filepath.Join(dir, "docs"), 0o755)
	os.WriteFile(filepath.Join(dir, "docs", "install.md"), []byte("# Install\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "docs")
	git("tag", "v1.0.0")
	commit := func(msg string) {
		os.WriteFile(filepath.Join(dir, "docs", "new.md"), []byte("# "+msg+"\n"), 0o644)
		git("add", ".")
		git("commit", "-q", "-m", msg)
	}
	return "file://" + dir, commit
}

func TestFetchFolder(t *testing.T) {
	repo, commit := upstream(t)
	cache := t.TempDir()
	ctx := context.Background()
	opt := Options{CacheDir: cache, TTL: time.Hour}
	r, err := Folder(ctx, Source{Repo: repo, Ref: "v1.0.0", Path: "docs"}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Fetched || len(r.Commit) != 40 {
		t.Errorf("first run: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "install.md")); err != nil {
		t.Errorf("docs folder not there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(r.Dir), "main.go")); err == nil {
		t.Error("files outside the folder were checked out")
	}
	// within the TTL the cache is used
	again, err := Folder(ctx, Source{Repo: repo, Ref: "v1.0.0", Path: "docs"}, opt)
	if err != nil || again.Fetched || again.Commit != r.Commit || again.Dir != r.Dir {
		t.Errorf("second run: %+v, %v", again, err)
	}
	// a branch that moved is fetched again with Refresh (--no-cache)
	main1, _ := Folder(ctx, Source{Repo: repo, Ref: "main", Path: "docs"}, opt)
	commit("Upgrade")
	opt.Refresh = true
	main2, err := Folder(ctx, Source{Repo: repo, Ref: "main", Path: "docs"}, opt)
	if err != nil || !main2.Fetched || main2.Commit == main1.Commit {
		t.Errorf("refresh: %+v then %+v, %v", main1, main2, err)
	}
	if _, err := os.Stat(filepath.Join(main2.Dir, "new.md")); err != nil {
		t.Errorf("refreshed folder lacks the new file: %v", err)
	}
	// offline: the cache, or an error that says how to fill it
	off := Options{CacheDir: cache, TTL: time.Hour, Offline: true}
	if r, err := Folder(ctx, Source{Repo: repo, Ref: "v1.0.0", Path: "docs"}, off); err != nil || r.Fetched {
		t.Errorf("offline with a cache: %+v, %v", r, err)
	}
	if _, err := Folder(ctx, Source{Repo: repo, Ref: "v9.9.9", Path: "docs"}, off); err == nil || !strings.Contains(err.Error(), "--offline") {
		t.Errorf("offline without a cache: %v", err)
	}
}

func TestFolderRefusesOptions(t *testing.T) {
	opt := Options{CacheDir: t.TempDir(), TTL: time.Hour}
	for _, s := range []Source{
		{Repo: "--upload-pack=touch /tmp/x", Ref: "main"},
		{Repo: "https://example.com/lumen.git", Ref: "--output=x"},
		{Repo: "https://example.com/lumen.git", Ref: "main", Path: "../outside"},
		{Repo: "ext::sh -c touch% /tmp/x", Ref: "main"},
		{Repo: "https://example.com/lumen.git"},
	} {
		if _, err := Folder(context.Background(), s, opt); err == nil {
			t.Errorf("%+v: accepted", s)
		}
	}
}

func TestSitemapVersions(t *testing.T) {
	hits := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write([]byte(`<sitemapindex><sitemap><loc>` + "http://" + r.Host + `/docs.xml</loc></sitemap></sitemapindex>`))
	})
	mux.HandleFunc("/docs.xml", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Write([]byte(`<urlset>` +
			`<url><loc>` + base + `/docs/agent/latest/install/</loc></url>` +
			`<url><loc>` + base + `/docs/agent/3.17/install/</loc></url>` +
			`<url><loc>` + base + `/docs/agent/2.55/install/</loc></url>` +
			`<url><loc>` + base + `/docs/agent/</loc></url>` +
			`<url><loc>` + base + `/blog/2024/</loc></url>` +
			`</urlset>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := fetch.New(fetch.Options{Timeout: time.Second})
	opt := Options{CacheDir: t.TempDir(), TTL: time.Hour, Client: client}
	got, _, fetched, err := SitemapVersions(context.Background(), srv.URL+"/sitemap.xml", "/docs/agent/:version/", opt)
	if err != nil || !fetched || strings.Join(got, ",") != "latest,3.17,2.55" {
		t.Errorf("versions %v, fetched %v, %v", got, fetched, err)
	}
	opt.Offline = true
	got, _, fetched, err = SitemapVersions(context.Background(), srv.URL+"/sitemap.xml", "/docs/agent/:version/", opt)
	if err != nil || fetched || len(got) != 3 || hits != 1 {
		t.Errorf("offline: versions %v, fetched %v, %v, %d requests", got, fetched, err, hits)
	}
	if _, _, _, err := SitemapVersions(context.Background(), srv.URL+"/other.xml", "/docs/agent/:version/", opt); err == nil {
		t.Error("offline without a cache: no error")
	}
}
