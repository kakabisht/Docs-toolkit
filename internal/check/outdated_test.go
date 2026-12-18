package check

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

func TestReleaseOlder(t *testing.T) {
	r, err := NewRelease("lumen", "2.23.0", "")
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"tar -xzf lumen-1.39.0-darwin-amd64.tar.gz":                 "1.39.0",
		"docker run lumenhq/lumen:1.76.0":                           "1.76.0",
		"lumen v1.39.4":                                             "1.39.4",
		"https://github.com/lumenhq/lumen/releases/tag/v1.39.0":     "1.39.0",
		"https://github.com/lumenhq/lumen/releases/download/v1.9.1": "1.9.1",
		"docker run lumenhq/lumen:2.22.0":                           "", // in the supported major version
		"lumen-ui 1.39.0":                                           "", // another product
		"glumen-1.0.0":                                              "", // not the name
		"lumen 1.39":                                                "", // not a full version
	} {
		if got := r.older(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	zero, err := NewRelease("lumen", "0.120.0", "")
	if err != nil {
		t.Fatal(err)
	}
	if zero.older("lumen-0.119.0") != "0.119.0" || zero.older("lumen-0.120.0") != "" {
		t.Error("a 0.x product: versions before the latest are outdated by default")
	}
	if _, err := NewRelease("lumen", "latest", ""); err == nil {
		t.Error("a version that isn't x.y.z is accepted")
	}
}

// Old version folders describe old releases, so their examples aren't
// reported; current pages are, in code, inline code and links.
func TestVersionOutdated(t *testing.T) {
	dir := writeSite(t, map[string]string{
		"hugo.yaml":                 versionedHugo,
		"content/_index.md":         "# Lumen\n\n[Download](/download/) [Old](/docs/1.0/)\n",
		"content/docs/v2/_index.md": "---\ntitle: v2\n---\n",
		"content/download.md": "---\ntitle: Download\n---\n\nVerify [v1.39.0](https://github.com/lumenhq/lumen/releases/tag/v1.39.0):\n\n" +
			"- download `lumen-1.39.0-darwin-amd64.tar.gz`\n\n" +
			"```shell\n$ tar -xzf lumen-2.23.0-darwin-amd64.tar.gz\n$ gpg --verify lumen-1.39.4-darwin-amd64.tar.gz.asc\n```\n",
		"content/docs/v2/1.0/_index.md": "---\ntitle: One\n---\n\n`lumen-1.0.0-linux-amd64.tar.gz`\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true, Versions: crawl.NewVersions([]string{"docs/v2/*"}, []string{"2.23"})})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := NewRelease("lumen", "2.23.0", "")
	// one finding per page and release, on its first line: Jaeger's
	// download page uses 1.39.0 on eight lines
	var got []string
	msg := map[string]string{}
	for _, f := range Run(context.Background(), s, Options{Offline: true, Releases: []*Release{r}}) {
		if f.Rule == "version-outdated" {
			got = append(got, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Target))
			msg[f.Target] = f.Message
			if !strings.Contains(f.Message, "the latest release is 2.23.0") {
				t.Errorf("message: %s", f.Message)
			}
		}
	}
	if !strings.HasSuffix(msg["1.39.0"], " (also on line 7)") || strings.Contains(msg["1.39.4"], "also") {
		t.Errorf("messages don't list the other lines: %v", msg)
	}
	want := "content/download.md:5 1.39.0, content/download.md:11 1.39.4"
	if strings.Join(got, ", ") != want {
		t.Errorf("findings: %s\nwant:     %s", strings.Join(got, ", "), want)
	}
}
