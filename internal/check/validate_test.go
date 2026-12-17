package check

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/renames"
)

// TestHelperValidator is the fake validator the tests run: it rejects an
// example that contains "unknown_type", as a config validator would.
func TestHelperValidator(t *testing.T) {
	if os.Getenv("DOCSBOT_FAKE_VALIDATOR") != "1" {
		t.Skip("run as a validator by TestCodeValidators")
	}
	file := os.Args[len(os.Args)-1]
	b, err := os.ReadFile(file)
	if err != nil {
		fmt.Println("cannot read", file)
		os.Exit(3)
	}
	switch {
	case strings.Contains(string(b), "unknown_type"):
		fmt.Println("starting validation")
		fmt.Printf("Error: failed to get config: 'exporters' unknown type: \"unknown_type\" in %s\n", file)
		os.Exit(1)
	case strings.Contains(string(b), "bad_setting"):
		fmt.Println("Error: invalid configuration: '' has invalid keys: bad_setting")
		os.Exit(1)
	case strings.Contains(string(b), "lumen_http") && strings.Contains(string(b), "lumenhttp"):
		fmt.Println("Error: mixed old and new names")
		os.Exit(1)
	case strings.Contains(string(b), "lumen_http") && strings.Contains(string(b), "compression: zstd"):
		fmt.Println("Error: invalid configuration: exporters::lumen_http: zstd is not supported")
		os.Exit(1)
	case os.Getenv("DOCSBOT_FAKE_NEEDS_SERVICE") == "1" && !strings.Contains(string(b), "service:"):
		fmt.Println("Error: service must have at least one pipeline")
		os.Exit(1)
	}
	os.Exit(0)
}

func TestCodeValidators(t *testing.T) {
	t.Setenv("DOCSBOT_FAKE_VALIDATOR", "1")
	dir := writeSite(t, map[string]string{"docs/index.md": "# Lumen\n\n" +
		"```yaml\nreceivers:\n  lumen:\nexporters:\n  unknown_type:\n```\n\n" + // fence at line 3, reported at its first line: invalid
		"```yaml\nreceivers:\n  lumen:\n```\n\n" + // valid
		"```yaml\nreceivers:\n  unknown_type:\n  ...\n```\n\n" + // a fragment the skip pattern leaves out
		"```yaml\nkind: Deployment\nunknown_type: 1\n```\n", // not a config: match leaves it out
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := SplitCommand(fmt.Sprintf("%q -test.run=^TestHelperValidator$ -- {file}", os.Args[0]))
	if err != nil {
		t.Fatal(err)
	}
	v := CodeValidator{Name: "lumen-validate", Langs: map[string]bool{"yaml": true}, Command: cmd, Timeout: time.Minute,
		Match: regexp.MustCompile(`(?m)^receivers:`), Skip: regexp.MustCompile(`(?m)^\s*\.\.\.$`)}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true, Validators: []CodeValidator{v}}) {
		if f.Rule == "code-example-invalid" {
			got = append(got, fmt.Sprintf("%d %s", f.Line, f.Message))
		}
	}
	want := []string{`4 The yaml example fails lumen-validate: Error: failed to get config: 'exporters' unknown type: "unknown_type" in <example>`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestSplitCommand(t *testing.T) {
	got, err := SplitCommand(`otelcol-contrib validate "--config=file:{file}" 'a b'`)
	if err != nil || strings.Join(got, "|") != "otelcol-contrib|validate|--config=file:{file}|a b" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := SplitCommand(`tool "open`); err == nil {
		t.Error("unclosed quote accepted")
	}
}

// TestCodeValidatorsCollector validates minimal configs built from the
// examples, with the old and the new component names side by side.
func TestCodeValidatorsCollector(t *testing.T) {
	t.Setenv("DOCSBOT_FAKE_VALIDATOR", "1")
	t.Setenv("DOCSBOT_FAKE_NEEDS_SERVICE", "1")
	dir := writeSite(t, map[string]string{"docs/index.md": "# Lumen\n\n" +
		"```yaml\nexporters:\n  lumenhttp:\n    bad_setting: 1\n```\n\n" + // 3: fails with both names
		"```yaml\nexporters:\n  lumenhttp:\n    endpoint: lumen:4318\n```\n\n" + // 9: passes with both
		"```yaml\nexporters:\n  lumenhttp:\n    compression: zstd\n```\n\n" + // 15: the new name fails
		"```yaml\nprocessors:\n  lumen_attributes:\n```\n\n" + // 21: passes, and says lumen_attributes is a processor
		"```yaml\nlumen_attributes:\n  bad_setting: true\n```\n\n" + // 26: a bare snippet that fails
		"```yaml\nmode: daemonset\n# config:\n# exporters:\n#   lumen_http:\n```\n\n" + // 31: misplaced sections
		"```yaml\nreceivers:\n  lumen:\n    ...\n  - x\n```\n", // 38: a fragment: not validated
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := SplitCommand(fmt.Sprintf("%q -test.run=^TestHelperValidator$ -- {file}", os.Args[0]))
	if err != nil {
		t.Fatal(err)
	}
	m := &renames.Map{Renames: map[string]map[string]string{"exporter": {"lumenhttp": "lumen_http"}}}
	v := CodeValidator{Name: "lumen-validate", Langs: map[string]bool{"yaml": true}, Command: cmd, Timeout: time.Minute, Prepare: PrepareCollector}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true, Validators: []CodeValidator{v}, Renames: m}) {
		if f.Rule == "code-example-invalid" || f.Rule == "deprecated-name" {
			got = append(got, fmt.Sprintf("%d %s: %s", f.Line, f.Rule, f.Message))
			if strings.HasPrefix(f.Hint, "Check before you rename") {
				got = append(got, "   hint: "+f.Hint)
			}
		}
	}
	want := []string{
		"4 code-example-invalid: The yaml example fails lumen-validate with the old and the new component names alike: Error: invalid configuration: '' has invalid keys: bad_setting",
		"5 deprecated-name: lumenhttp is the old name of the lumen_http exporter. lumen-validate: old names fail, new names fail",
		"11 deprecated-name: lumenhttp is the old name of the lumen_http exporter. lumen-validate: old names pass, new names pass",
		"17 deprecated-name: lumenhttp is the old name of the lumen_http exporter. lumen-validate: old names pass, new names fail",
		"   hint: Check before you rename: with the new names the example fails lumen-validate: Error: invalid configuration: exporters::lumen_http: zstd is not supported",
		"27 code-example-invalid: The yaml example fails lumen-validate: Error: invalid configuration: '' has invalid keys: bad_setting",
		"33 code-example-invalid: The yaml example is laid out wrong: exporters is beside config:, not under it, so what reads config: gets none of it",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// TestCodeValidatorsRenameInPlace: a validator without prepare gets the
// example with its old names replaced where they are written, and the
// deprecated-name findings say how each version did.
func TestCodeValidatorsRenameInPlace(t *testing.T) {
	t.Setenv("DOCSBOT_FAKE_VALIDATOR", "1")
	dir := writeSite(t, map[string]string{"docs/index.md": "# Lumen\n\n" +
		"```yaml\nexporters:\n  lumenhttp/backup:\n    compression: zstd\nservice:\n  pipelines:\n    traces:\n      exporters: [lumenhttp/backup, debug]\n```\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := SplitCommand(fmt.Sprintf("%q -test.run=^TestHelperValidator$ -- {file}", os.Args[0]))
	if err != nil {
		t.Fatal(err)
	}
	m := &renames.Map{Renames: map[string]map[string]string{"exporter": {"lumenhttp": "lumen_http"}}}
	v := CodeValidator{Name: "lumen-validate", Langs: map[string]bool{"yaml": true}, Command: cmd, Timeout: time.Minute}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true, Validators: []CodeValidator{v}, Renames: m}) {
		if f.Rule == "deprecated-name" {
			got = append(got, fmt.Sprintf("%d %s | %s", f.Line, f.Message, f.Hint))
		}
	}
	want := []string{
		"5 lumenhttp/backup is the old name of the lumen_http exporter. lumen-validate: old names pass, new names fail | Check before you rename: with the new names the example fails lumen-validate: Error: invalid configuration: exporters::lumen_http: zstd is not supported",
		"10 lumenhttp/backup is the old name of the lumen_http exporter (in a pipeline). lumen-validate: old names pass, new names fail | Check before you rename: with the new names the example fails lumen-validate: Error: invalid configuration: exporters::lumen_http: zstd is not supported",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
