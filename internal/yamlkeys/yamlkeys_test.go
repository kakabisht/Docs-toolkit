package yamlkeys

import (
	"fmt"
	"strings"
	"testing"
)

func keysOf(s Snippet) []string {
	var out []string
	for _, k := range s.Keys {
		c := ""
		if k.Commented {
			c = " #"
		}
		out = append(out, fmt.Sprintf("%d %s%s", k.Line, strings.Join(k.Path, "."), c))
	}
	return out
}

func itemsOf(s Snippet) []string {
	var out []string
	for _, it := range s.Items {
		c := ""
		if it.Commented {
			c = " #"
		}
		out = append(out, fmt.Sprintf("%d %s=%s%s", it.Line, strings.Join(it.Path, "."), it.Value, c))
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\ngot\n  %s\nwant\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestValidYAMLKeepsLines(t *testing.T) {
	s := Read(`server:
  port: 8080
pipelines:
  traces:
    exporters: [lumen, debug]
    receivers:
      - otlp
      - lumen/2
`)
	if !s.Parsed {
		t.Fatal("valid YAML read line by line")
	}
	same(t, "keys", keysOf(s), []string{
		"1 server", "2 server.port", "3 pipelines", "4 pipelines.traces",
		"5 pipelines.traces.exporters", "6 pipelines.traces.receivers",
	})
	same(t, "items", itemsOf(s), []string{
		"5 pipelines.traces.exporters=lumen", "5 pipelines.traces.exporters=debug",
		"7 pipelines.traces.receivers=otlp", "8 pipelines.traces.receivers=lumen/2",
	})
}

func TestPlaceholdersFallBackToLines(t *testing.T) {
	// "..." between keys makes this invalid YAML
	s := Read(`receivers:
  lumen:
    endpoint: localhost:4317
  ...
exporters:
  lumen_http:
    ...
service:
  pipelines:
    logs:
      exporters:
      - lumen_http
`)
	if s.Parsed {
		t.Fatal("placeholder snippet parsed as YAML")
	}
	same(t, "keys", keysOf(s), []string{
		"1 receivers", "2 receivers.lumen", "3 receivers.lumen.endpoint",
		"5 exporters", "6 exporters.lumen_http",
		"8 service", "9 service.pipelines", "10 service.pipelines.logs", "11 service.pipelines.logs.exporters",
	})
	same(t, "items", itemsOf(s), []string{"12 service.pipelines.logs.exporters=lumen_http"})
}

func TestCommentedOutYAML(t *testing.T) {
	// Helm values: part of the config is commented out, and a prose comment
	// stays a comment
	s := Read(`config:
  exporters:
    # Note: replace the endpoint
    # lumen:
    #   endpoint: collector:4317
    debug: {}
  service:
    pipelines:
      traces:
        exporters: [debug]
        # exporters: [lumen, debug]
`)
	if !s.Parsed {
		t.Fatal("valid YAML with comments read line by line")
	}
	same(t, "keys", keysOf(s), []string{
		"1 config", "2 config.exporters", "6 config.exporters.debug",
		"7 config.service", "8 config.service.pipelines", "9 config.service.pipelines.traces",
		"10 config.service.pipelines.traces.exporters",
		"4 config.exporters.lumen #", "5 config.exporters.lumen.endpoint #",
		"11 config.service.pipelines.traces.exporters #",
	})
	same(t, "items", itemsOf(s), []string{
		"10 config.service.pipelines.traces.exporters=debug",
		"11 config.service.pipelines.traces.exporters=lumen #",
		"11 config.service.pipelines.traces.exporters=debug #",
	})
}

func TestMultiLineFlowListAndDocuments(t *testing.T) {
	s := Read(`a:
  list: [one,
    two]   # trailing comment
---
b: 1
`)
	same(t, "items", itemsOf(s), []string{"2 a.list=one", "3 a.list=two"})
	same(t, "keys", keysOf(s), []string{"1 a", "2 a.list", "5 b"})
}

func TestListOfMappingsByLines(t *testing.T) {
	// invalid because of the tab, so read by lines
	s := Read("routes:\n  - name: a\n    match: x\n  - name: b\n\tbad\n")
	same(t, "keys", keysOf(s), []string{"1 routes", "2 routes.name", "3 routes.match", "4 routes.name"})
}

// TestInListByLines marks keys inside list entries when the snippet doesn't
// parse and is read by indentation, so a component list's settings are not
// taken for components.
func TestInListByLines(t *testing.T) {
	s := Read("receivers:\n  - name: lumen\n    stability: beta\n  - name: lumen_logs\n  ...\nexporters:\n  lumen_http:\n")
	if s.Parsed {
		t.Fatal("parsed a snippet with a placeholder")
	}
	got := map[string]bool{}
	for _, k := range s.Keys {
		got[strings.Join(k.Path, ".")+"="+k.Value] = k.InList
	}
	for key, inList := range map[string]bool{
		"receivers.name=lumen":      true,
		"receivers.stability=beta":  true,
		"receivers.name=lumen_logs": true,
		"exporters.lumen_http=":     false,
	} {
		if v, ok := got[key]; !ok || v != inList {
			t.Errorf("%s: InList %v (found %v), want %v; keys %v", key, v, ok, inList, got)
		}
	}
}
