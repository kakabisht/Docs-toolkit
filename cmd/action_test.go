package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The GitHub Action installs a release only when its checksum matches, and
// builds from source only when there is no release to install.
func TestInstallRelease(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not found")
		}
	}
	if (runtime.GOOS != "linux" && runtime.GOOS != "darwin") || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("no fake release for this system")
	}
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	bin := "#!/bin/sh\necho fake docsbot\n"
	tw.WriteHeader(&tar.Header{Name: "docsbot", Mode: 0o755, Size: int64(len(bin))})
	tw.Write([]byte(bin))
	tw.Close()
	gz.Close()
	file := func(v string) string { return fmt.Sprintf("docsbot_%s_%s_%s.tar.gz", v, runtime.GOOS, runtime.GOARCH) }
	sum := fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
	files := map[string]string{
		"/download/v1.2.3/checksums.txt":    sum + "  " + file("1.2.3") + "\n",
		"/download/v1.2.3/" + file("1.2.3"): archive.String(),
		"/download/v1.2.4/checksums.txt":    strings.Repeat("0", 64) + "  " + file("1.2.4") + "\n",
		"/download/v1.2.4/" + file("1.2.4"): archive.String(),
		"/download/v1.2.5/checksums.txt":    sum + "  another.tar.gz\n",
		"/download/v1.2.5/" + file("1.2.5"): archive.String(),
		"/tag/v1.2.3":                       "release page",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			http.Redirect(w, r, "/tag/v1.2.3", http.StatusFound)
			return
		}
		body, ok := files[r.URL.Path]
		if r.URL.Path == "/download/v1.2.6/checksums.txt" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()

	for _, c := range []struct {
		version string
		code    int
		says    string
	}{
		{"v1.2.3", 0, "installed docsbot v1.2.3"},
		{"latest", 0, "installed docsbot v1.2.3"},
		{"v1.2.4", 1, "doesn't match checksums.txt"},
		{"v1.2.5", 1, "doesn't match checksums.txt"},
		{"v1.2.6", 1, "HTTP 403"},
		{"v0.0.1", 3, "has no release files"},
		{"main", 3, "building it from source"},
		{"v1.2.3/../v1.2.4", 3, "building it from source"},
	} {
		dir := filepath.Join(t.TempDir(), "bin")
		cmd := exec.Command("bash", "../scripts/install-release.sh", c.version, dir)
		cmd.Env = append(os.Environ(), "DOCSBOT_RELEASES="+srv.URL, "DOCSBOT_ARCH="+runtime.GOARCH)
		out, _ := cmd.CombinedOutput()
		if code := cmd.ProcessState.ExitCode(); code != c.code || !strings.Contains(string(out), c.says) {
			t.Errorf("%s: exit %d, want %d with %q:\n%s", c.version, code, c.code, c.says, out)
		}
		_, err := os.Stat(filepath.Join(dir, "docsbot"))
		if installed := err == nil; installed != (c.code == 0) {
			t.Errorf("%s: installed %v with exit %d", c.version, installed, c.code)
		}
	}
}
