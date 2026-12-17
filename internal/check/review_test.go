package check

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/renames"
)

// Code in an included file is reported where it is written, once, however
// many pages include it, and its example is validated once.
func TestCodeFromIncludes(t *testing.T) {
	t.Setenv("DOCSBOT_FAKE_VALIDATOR", "1")
	dir := writeSite(t, map[string]string{
		"hugo.yaml":                          "title: Lumen\n",
		"content/_index.md":                  "---\ntitle: Home\n---\n\n[A](docs/a/) and [B](docs/b/).\n",
		"content/docs/_index.md":             "---\ntitle: Docs\n---\n\n[A](a/) and [B](b/).\n",
		"content/docs/_includes/exporter.md": "Use the `lumenhttp` exporter.\n\n```yaml\nexporters:\n  lumenhttp:\n    unknown_type: 1\n```\n\n```\nno language\n```\n",
		"content/docs/a.md":                  "---\ntitle: A\n---\n\n# A\n\n{{% include exporter.md %}}\n",
		"content/docs/b.md":                  "---\ntitle: B\n---\n\n# B\n\nIntro.\n\n```yaml\nexporters:\n  lumen_http:\n```\n\n{{% include exporter.md %}}\n",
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
	var st Stats
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true, Renames: m, Validators: []CodeValidator{v}, Stats: &st}) {
		switch f.Rule {
		case "deprecated-name", "code-example-invalid", "code-missing-language":
			got = append(got, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Rule))
		}
	}
	sort.Strings(got)
	want := []string{
		"content/docs/_includes/exporter.md:1 deprecated-name",       // in text
		"content/docs/_includes/exporter.md:4 code-example-invalid",  // the example's first line
		"content/docs/_includes/exporter.md:5 deprecated-name",       // the key
		"content/docs/_includes/exporter.md:9 code-missing-language", // the fence
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	// the partial's example once, and b.md's own example at the same line
	if st.Validated != 2 {
		t.Errorf("validated %d examples, want 2", st.Validated)
	}
}

// A markdownlint comment by a reference-style link's text turns the rule
// off, although the finding is reported where the URL is written. When
// another link uses the same URL where the rule is on, it is still reported.
func TestSuppressedReferenceLinks(t *testing.T) {
	dir := writeSite(t, map[string]string{"docs/index.md": "# Lumen\n\n" +
		"<!-- markdownlint-disable-next-line MD051 -->\nSee [x][r] and [y](#nope).\n\n" + // line 4
		"Also [z][q].\n\n" + // line 6
		"<!-- markdownlint-disable-next-line MD051 -->\nAnd [w][q].\n\n" + // line 9
		"[r]: #missing\n[q]: #gone\n", // lines 11 and 12
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true}) {
		if f.Rule == "link-missing-anchor" {
			got = append(got, fmt.Sprintf("%d %s", f.Line, f.Target))
		}
	}
	if want := "12 #gone"; strings.Join(got, ", ") != want {
		t.Errorf("got %v, want [%s]", got, want)
	}
}

// Validators run only when a finding can come of them: not with the rules
// off, nor on pages --changed-only leaves out.
func TestValidatorsRunOnlyWhenNeeded(t *testing.T) {
	t.Setenv("DOCSBOT_FAKE_VALIDATOR", "1")
	dir := writeSite(t, map[string]string{
		"docs/index.md": "# Lumen\n\n[Other](other.md)\n\n```yaml\nexporters:\n  lumenhttp:\n```\n",
		"docs/other.md": "# Other\n\n```yaml\nreceivers:\n  lumen:\n```\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := SplitCommand(fmt.Sprintf("%q -test.run=^TestHelperValidator$ -- {file}", os.Args[0]))
	if err != nil {
		t.Fatal(err)
	}
	v := CodeValidator{Langs: map[string]bool{"yaml": true}, Command: cmd, Timeout: time.Minute}
	m := &renames.Map{Renames: map[string]map[string]string{"exporter": {"lumenhttp": "lumen_http"}}}
	for name, tc := range map[string]struct {
		opt  Options
		want int
	}{
		"every rule":                {Options{}, 2},
		"--only links":              {Options{Policy: finding.Policy{Only: map[finding.Category]bool{finding.Links: true}}}, 0},
		"--changed-only":            {Options{Filter: map[string]bool{"docs/other.md": true}}, 1},
		"invalid off, no renames":   {Options{Policy: finding.Policy{Overrides: map[string]finding.Severity{"code-example-invalid": finding.Off}}}, 0},
		"invalid off, with renames": {Options{Renames: m, Policy: finding.Policy{Overrides: map[string]finding.Severity{"code-example-invalid": finding.Off}}}, 1},
	} {
		var st Stats
		opt := tc.opt
		opt.Offline, opt.Validators, opt.Stats = true, []CodeValidator{v}, &st
		Run(context.Background(), s, opt)
		if st.Validated != tc.want {
			t.Errorf("%s: validated %d examples, want %d", name, st.Validated, tc.want)
		}
	}
}

// The detail a tool prints after a line that ends with a colon is the error
// a person needs; the list of every valid value is not.
func TestErrorLinesKeepDetails(t *testing.T) {
	out := "Error: failed to get config: cannot unmarshal the configuration: decoding failed due to the following error(s):\n\n" +
		"'exporters' unknown type: \"lumen\" for id: \"lumen\" (valid values: [debug nop otlp_grpc otlp_http zipkin])\n"
	want := `Error: failed to get config: cannot unmarshal the configuration: decoding failed due to the following error(s): 'exporters' unknown type: "lumen" for id: "lumen"`
	if got := errorLines(out); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A snippet of one component's settings is validated only where its page
// configures that component, so another tool's YAML with a key that happens
// to name a component is left out.
func TestSnippetsReadInTheirPage(t *testing.T) {
	t.Setenv("DOCSBOT_FAKE_VALIDATOR", "1")
	dir := writeSite(t, map[string]string{
		"docs/index.md": "# Lumen\n\n[Other](other.md)\n\n```yaml\nprocessors:\n  attributes:\n    actions: []\nservice:\n  pipelines:\n    traces:\n      processors: [attributes]\n```\n\n```yaml\nattributes:\n  actions: []\n```\n",
		"docs/other.md": "# Other tool\n\n```yaml\nattributes:\n  select:\n    lumen_bytes:\n      include: ['*']\n```\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := SplitCommand(fmt.Sprintf("%q -test.run=^TestHelperValidator$ -- {file}", os.Args[0]))
	if err != nil {
		t.Fatal(err)
	}
	v := CodeValidator{Langs: map[string]bool{"yaml": true}, Command: cmd, Timeout: time.Minute, Prepare: PrepareCollector}
	var st Stats
	Run(context.Background(), s, Options{Offline: true, Validators: []CodeValidator{v}, Stats: &st})
	if st.Validated != 2 || st.Unvalidated != 1 {
		t.Errorf("validated %d, left out %d; want 2 (the config and its page's snippet) and 1 (the other tool's YAML)", st.Validated, st.Unvalidated)
	}
}

// A nested error keeps the line that names the cause, however deep it is.
func TestErrorLinesNested(t *testing.T) {
	out := "Error: failed to get config: cannot unmarshal the configuration: decoding failed due to the following error(s):\n\n" +
		"'exporters' error reading configuration for \"lumen_write\": decoding failed due to the following error(s):\n\n" +
		"'' decoding failed due to the following error(s):\n\n" +
		"'lumenexporter.Config' has invalid keys: sending_queue\n"
	got := errorLines(out)
	for _, want := range []string{"Error: failed to get config", `"lumen_write"`, "has invalid keys: sending_queue"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from\n%s", want, got)
		}
	}
}

// An example that fails while it reads environment variables that aren't set
// says so: the failure may be the empty values, not the example.
func TestUnsetVariablesAreNamed(t *testing.T) {
	t.Setenv("DOCSBOT_FAKE_VALIDATOR", "1")
	t.Setenv("LUMEN_SET", "x")
	dir := writeSite(t, map[string]string{"docs/index.md": "# Lumen\n\n" +
		"```yaml\nexporters:\n  unknown_type:\n    key: ${env:LUMEN_UNSET_KEY}\n    site: ${LUMEN_UNSET_SITE}\n    other: ${env:LUMEN_SET}\n    port: ${env:LUMEN_PORT:-4317}\n```\n",
	})
	s, err := crawl.LoadLocal(dir, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := SplitCommand(fmt.Sprintf("%q -test.run=^TestHelperValidator$ -- {file}", os.Args[0]))
	if err != nil {
		t.Fatal(err)
	}
	v := CodeValidator{Langs: map[string]bool{"yaml": true}, Command: cmd, Timeout: time.Minute}
	var got []string
	for _, f := range Run(context.Background(), s, Options{Offline: true, Validators: []CodeValidator{v}}) {
		if f.Rule == "code-example-invalid" {
			got = append(got, f.Message)
		}
	}
	want := "(it reads environment variables that weren't set when docsbot ran: LUMEN_UNSET_KEY, LUMEN_UNSET_SITE)"
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Errorf("got %q, want a message with %q", got, want)
	}
}
