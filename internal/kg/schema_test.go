package kg

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/crawl"
)

const schemaPage = "# Configuration\n\n" +
	"```yaml\n" +
	"global:\n" +
	"  # How often to poll.\n" +
	"  [ poll_interval: <duration> | default = 1m ]\n" +
	"# The jobs to run.\n" +
	"jobs:\n" +
	"  [ - <job_config> ... ]\n" +
	"```\n\n" +
	"### `<job_config>`\n\n" +
	"```yaml\n" +
	"# The job's name.\n" +
	"name: <string>\n" +
	"[ enabled: <boolean> | default = true ]\n" +
	"targets:\n" +
	"  [ - <target> ... ]\n" +
	"```\n\n" +
	"Rules are read from files:\n\n" +
	"```yaml\n" +
	"rules:\n" +
	"  [ - <rule> ]\n" +
	"```\n\n" +
	"### `<rule>`\n\n" +
	"```yaml\n" +
	"expr: <string>\n" +
	"```\n\n" +
	"### `<target>`\n\n" +
	"```yaml\n" +
	"[ address: <host> ]\n" +
	"```\n"

const examplePage = "# Example\n\n" +
	"```yaml\n" +
	"global:\n" +
	"  poll_interval: 30s\n" +
	"jobs:\n" +
	"  - name: lumen\n" +
	"    enabled: true\n" +
	"    targets:\n" +
	"      - address: localhost:9000\n" +
	"```\n\nSet `name` and `poll_interval`. Use `true` or `false`, or `5`.\n"

// A configuration reference written as a schema ([ key: <type> | default ])
// defines its keys: a <type> heading's block defines the keys of that type,
// and a key of that type has them under it, so jobs.name is defined where
// <job_config> is. Values such as true, false and numbers are not keys.
func TestSchemaDefinitions(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "docs"), 0o755)
	os.WriteFile(filepath.Join(root, "docs", "configuration.md"), []byte(schemaPage), 0o644)
	os.WriteFile(filepath.Join(root, "docs", "example.md"), []byte(examplePage), 0o644)
	s, err := crawl.LoadLocal(root, crawl.LocalOptions{NoGit: true})
	if err != nil {
		t.Fatal(err)
	}
	g := Build(s, Options{})
	defined := map[string]bool{}
	for _, e := range g.Edges {
		if e.Type == EDefines && strings.HasPrefix(e.To, "entity:config-key:") {
			defined[strings.TrimPrefix(e.To, "entity:config-key:")] = true
		}
	}
	for _, k := range []string{"global", "global.poll_interval", "jobs", "jobs.name", "jobs.enabled", "jobs.targets", "jobs.targets.address", "name", "poll_interval", "rules.expr"} {
		if !defined[k] {
			t.Errorf("%s is not defined; defined: %v", k, keys(defined))
		}
	}
	for _, n := range g.Nodes {
		if n.Type == TEntity {
			if l := strings.ToLower(n.Label); l == "true" || l == "false" || l == "5" || strings.HasSuffix(l, ".true") {
				t.Errorf("entity %s", n.ID)
			}
		}
	}
	st := g.ComputeStats(50)
	for _, u := range st.Undefined {
		if strings.HasPrefix(u.ID, "entity:config-key:") {
			t.Errorf("%s is mentioned but not defined", u.ID)
		}
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
