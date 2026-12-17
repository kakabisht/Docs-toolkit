package collector

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/yamlkeys"
)

func refsOf(src string) []string {
	var out []string
	for _, r := range Refs(yamlkeys.Read(src)) {
		c := ""
		if r.Commented {
			c = " #"
		}
		out = append(out, fmt.Sprintf("%d %s %s %s%s", r.Line, r.Use, r.Kind, r.ID, c))
	}
	return out
}

func same(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestSettingIsNotAComponent(t *testing.T) {
	// protocol.otlp configures the load-balancing exporter: it is a setting
	same(t, refsOf(`exporters:
  loadbalancing:
    protocol:
      otlp:
        timeout: 1s
service:
  pipelines:
    traces:
      exporters: [loadbalancing]
`), []string{"2 defined exporter loadbalancing", "9 pipeline exporter loadbalancing"})
}

func TestPipelinesOverSeveralLines(t *testing.T) {
	same(t, refsOf(`receivers:
  otlp:
connectors:
  spanmetrics:
exporters:
  otlp/backend:
service:
  extensions: [health_check]
  pipelines:
    traces:
      receivers:
        - otlp
      exporters:
        - spanmetrics
        - otlp/backend
    metrics:
      receivers: [spanmetrics]
      exporters: [otlp/backend]
`), []string{
		"2 defined receiver otlp", "4 defined connector spanmetrics", "6 defined exporter otlp/backend",
		"8 pipeline extension health_check",
		"12 pipeline receiver otlp", "14 pipeline connector spanmetrics", "15 pipeline exporter otlp/backend",
		"17 pipeline connector spanmetrics", "18 pipeline exporter otlp/backend",
	})
}

func TestHelmValuesAndCommentedComponents(t *testing.T) {
	same(t, refsOf(`mode: deployment
config:
  exporters:
    # otlp:
    #   endpoint: backend:4317
    debug: {}
  service:
    pipelines:
      logs:
        exporters: [debug]
`), []string{"6 defined exporter debug", "4 defined exporter otlp #", "10 pipeline exporter debug"})
}

func TestBareSnippet(t *testing.T) {
	same(t, refsOf("k8sattributes:\n  auth_type: serviceAccount\n"), []string{"1 bare  k8sattributes"})
	// a section nested in some other key's settings is not a config section
	same(t, refsOf("routing:\n  table:\n    exporters:\n      otlp: {}\n"), []string{"1 bare  routing"})
}

func TestComponentList(t *testing.T) {
	// the output of otelcol components
	same(t, refsOf(`exporters:
  - name: otlp
    stability:
      logs: Beta
  - name: debug
`), []string{"2 listed exporter otlp", "5 listed exporter debug"})
}
