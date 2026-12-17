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
