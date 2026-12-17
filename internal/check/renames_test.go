package check

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/renames"
)

// writeSite writes files (path -> content) under a temporary folder.
func writeSite(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, c := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestDeprecatedNameUsesPosition: only the exporter was renamed. The
// receiver of the same name and a setting of the same name are not
// reported; prose is reported where it says the exporter.
func TestDeprecatedNameUsesPosition(t *testing.T) {
	dir := writeSite(t, map[string]string{
		"renames.yaml": "renames:\n  exporter:\n    lumen: lumen_grpc\n",
		"docs/index.md": "# Lumen\n\n" +
			"```yaml\n" +
			"receivers:\n" + // 4
			"  lumen:\n" + // 5
			"exporters:\n" +
			"  lumen/backup:\n" + // 7
			"  balancer:\n" +
			"    protocol:\n" +
			"      lumen:\n" + // 10: a setting of the balancer exporter
			"        timeout: 1s\n" +
			"service:\n" +
			"  pipelines:\n" +
			"    traces:\n" +
			"      receivers: [lumen]\n" + // 15
			"      exporters:\n" +
			"        - lumen/backup\n" + // 17
			"        - balancer\n" +
			"```\n\n" +
			"The `lumen` receiver and the `lumen` exporter differ.\n", // 21: the second one
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := renames.Load(filepath.Join(dir, "renames.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true, Renames: m}) {
		if f.Rule == "deprecated-name" {
			got = append(got, f.Message+" @"+strconv.Itoa(f.Line))
		}
	}
	want := []string{
		"lumen/backup is the old name of the lumen_grpc exporter @7",
		"lumen/backup is the old name of the lumen_grpc exporter (in a pipeline) @17",
		"lumen is the old name of the lumen_grpc exporter (in text) @21",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// TestDeprecatedNameInProse reads the kind from the words around inline
// code and from diagram labels: "lumen" is still the receiver's name, so
// only the text can say it means the renamed exporter.
func TestDeprecatedNameInProse(t *testing.T) {
	dir := writeSite(t, map[string]string{
		"renames.yaml": "renames:\n  exporter:\n    lumen: lumen_grpc\ntypes:\n  receiver: [lumen]\n",
		"docs/index.md": "# Lumen\n\n" +
			"You can have two `lumen` exporters defined.\n\n" + // 3
			"Send it with the `lumen` and `debug`\nexporters.\n\n" + // 5
			"The `lumen` receiver takes data in.\n\n" + // 8: still its name
			"Read the [`lumen` exporter](https://lumen.example/x) docs, or set up the exporter `lumen/backup`.\n\n" + // 10, twice
			"The `lumen` setting is new.\n\n" + // 12: no kind, ambiguous
			"```mermaid\nflowchart LR\n  R1(\"`lumen Receiver`\") --> E1[[\"`#quot;lumen#quot; Exporter`\"]]\n```\n", // 16
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := renames.Load(filepath.Join(dir, "renames.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true, Renames: m}) {
		if f.Rule == "deprecated-name" {
			got = append(got, fmt.Sprintf("%d %s", f.Line, f.Message))
		}
	}
	want := []string{
		"3 lumen is the old name of the lumen_grpc exporter (in text)",
		"5 lumen is the old name of the lumen_grpc exporter (in text)",
		"10 lumen is the old name of the lumen_grpc exporter (in text)",
		"10 lumen/backup is the old name of the lumen_grpc exporter (in text)",
		"16 lumen is the old name of the lumen_grpc exporter (in a diagram label)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
