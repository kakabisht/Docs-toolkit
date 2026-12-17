package collector

import (
	"errors"
	"strings"
	"testing"
)

func kinds(m map[string]string) func(string) string {
	return func(t string) string { return m[t] }
}

func TestMinimal(t *testing.T) {
	cases := []struct {
		name, src, want string
		commented       bool
	}{{
		name: "pipelines drop what the example leaves out",
		src: `exporters:
  otlp:
    endpoint: lumen:4317
service:
  pipelines:
    traces:
      receivers: [zipkin]
      processors: [memory_limiter]
      exporters: [otlp]
`,
		want: `exporters:
  otlp:
    endpoint: lumen:4317
service:
  pipelines:
    traces:
      receivers: [nop/docsbot]
      processors: []
      exporters: [otlp]
receivers:
  nop/docsbot: {}
`,
	}, {
		name: "a bare snippet goes under its section",
		src: `lumen_attributes:
  auth_type: serviceAccount
`,
		want: `processors:
  lumen_attributes:
    auth_type: serviceAccount
service:
  pipelines:
    traces:
      receivers: [nop/docsbot]
      processors: []
      exporters: [nop/docsbot]
receivers:
  nop/docsbot: {}
exporters:
  nop/docsbot: {}
`,
	}, {
		name: "commented-out Helm values",
		src: `mode: daemonset
# config:
#   exporters:
#     lumen:
#       endpoint: "<SOME BACKEND>"
#   service:
#     pipelines:
#       traces:
#         exporters: [ lumen ]
`,
		want: `exporters:
  lumen:
    endpoint: "<SOME BACKEND>"
service:
  pipelines:
    traces:
      exporters: [lumen]
      receivers: [nop/docsbot]
      processors: []
receivers:
  nop/docsbot: {}
`,
		commented: true,
	}, {
		name: "operator resource with the config as a string",
		src: `apiVersion: opentelemetry.io/v1beta1
kind: OpenTelemetryCollector
spec:
  config: |
    receivers:
      lumen:
    exporters:
      debug:
    service:
      pipelines:
        logs:
          receivers: [lumen]
          exporters: [debug]
`,
		want: `receivers:
  lumen:
exporters:
  debug:
service:
  pipelines:
    logs:
      receivers: [lumen]
      exporters: [debug]
      processors: []
`,
	}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Minimal(c.src, kinds(map[string]string{"lumen_attributes": "processor"}))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.String(); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
			if cfg.Commented != c.commented {
				t.Errorf("Commented = %v, want %v", cfg.Commented, c.commented)
			}
		})
	}
}

func TestMinimalMisplacedSections(t *testing.T) {
	src := `mode: deployment
## configure an exporter
# config:
# exporters:
#   lumen:
#     endpoint: "<SOME BACKEND>"
# service:
#   pipelines:
#     traces:
#       exporters: [ lumen ]
`
	_, err := Minimal(src, nil)
	var se *StructureError
	if !errors.As(err, &se) {
		t.Fatalf("got %v, want a StructureError", err)
	}
	if se.Line != 3 || !strings.Contains(se.Msg, "exporters and service are beside config:") {
		t.Errorf("got line %d %q", se.Line, se.Msg)
	}
}

func TestMinimalNotConfig(t *testing.T) {
	for _, src := range []string{
		"apiVersion: apps/v1\nkind: Deployment\nspec:\n  replicas: 1\n",
		"receivers:\n  lumen:\n    ...\n  - broken\n",
		"endpoint: lumen:4317\n", // a setting, not a component
		// serverless.yml: service is the app's name
		"service: lumen-app\nprovider:\n  name: aws\nfunctions:\n  hello:\n    handler: handler.hello\n",
		// otelcol components output and builder manifests: sections are lists
		"buildinfo:\n  command: otelcol\nreceivers:\n  - name: lumen\nprocessors:\n  - memory_limiter\n",
		"dist:\n  name: otelcol-lumen\nreceivers:\n  - gomod: example.com/lumen v1.0.0\nexporters:\n  - gomod: example.com/debug v1.0.0\n",
		// SDK declarative configuration, with an extension of its own
		"file_format: '1.0'\nextensions:\n  lumen:\n    version: '2.0'\n",
	} {
		if _, err := Minimal(src, kinds(map[string]string{"lumen": "receiver"})); !errors.Is(err, ErrNotConfig) {
			t.Errorf("%q: got %v, want ErrNotConfig", src, err)
		}
	}
}

func TestRename(t *testing.T) {
	cfg, err := Minimal(`receivers:
  lumen:
exporters:
  lumen:
  lumen/backup:
connectors:
  lumencount:
service:
  pipelines:
    traces:
      receivers: [lumen]
      exporters: [lumen, lumen/backup, lumencount]
    metrics:
      receivers: [lumencount]
      exporters: [lumen]
`, nil)
	if err != nil {
		t.Fatal(err)
	}
	renamed, changed := cfg.Rename(func(kind, typ string) string {
		return map[string]string{"exporter/lumen": "lumen_grpc", "connector/lumencount": "lumen_count"}[kind+"/"+typ]
	})
	if !changed {
		t.Fatal("nothing renamed")
	}
	want := `receivers:
  lumen:
exporters:
  lumen_grpc:
  lumen_grpc/backup:
connectors:
  lumen_count:
service:
  pipelines:
    traces:
      receivers: [lumen]
      exporters: [lumen_grpc, lumen_grpc/backup, lumen_count]
      processors: []
    metrics:
      receivers: [lumen_count]
      exporters: [lumen_grpc]
      processors: []
`
	if got := renamed.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(cfg.String(), "  lumen/backup:") {
		t.Error("Rename changed the original")
	}
}

// A top-level key the Collector doesn't know means another format, unless
// it is a misspelling of one of the Collector's own keys, which is the
// mistake to report.
func TestMinimalTypoStaysConfig(t *testing.T) {
	src := "processors:\n  batch: {}\nservices:\n  pipelines:\n    logs:\n      processors: [batch]\n"
	c, err := Minimal(src, nil)
	if err != nil {
		t.Fatalf("got %v, want a config that keeps services: for the validator to reject", err)
	}
	if !strings.Contains(c.String(), "services:") {
		t.Errorf("services: was dropped:\n%s", c.String())
	}
}

// In Helm chart values, null removes one of the chart's defaults: the
// component or pipeline is not in the config, so it isn't validated.
func TestMinimalHelmNulls(t *testing.T) {
	src := "config:\n  receivers:\n    jaeger: null\n    prometheus: null\n    otlp:\n      protocols:\n        grpc: {}\n  service:\n    pipelines:\n      traces:\n        receivers: [otlp]\n      metrics: null\n"
	c, err := Minimal(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := c.String()
	for _, gone := range []string{"jaeger", "prometheus", "metrics"} {
		if strings.Contains(got, gone) {
			t.Errorf("%s: null removes it, but it is in\n%s", gone, got)
		}
	}
	if !strings.Contains(got, "otlp:") {
		t.Errorf("otlp is missing from\n%s", got)
	}
}
