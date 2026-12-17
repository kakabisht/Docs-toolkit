package cmd

import (
	"runtime/debug"
	"testing"
)

// A release build names its version with -ldflags. A build from go install
// has none, but Go records the module version in the binary, so the run
// summary still says which version ran.
func TestBuildVersion(t *testing.T) {
	mod := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	for _, c := range []struct {
		ldflags string
		info    *debug.BuildInfo
		want    string
	}{
		{"0.5.1", mod("v0.5.1"), "0.5.1"}, // GoReleaser
		{"dev", mod("v0.5.1"), "0.5.1"},   // go install …@v0.5.1
		{"dev", mod("v0.5.2-0.20261217120000-abcdef123456"), "0.5.2-0.20261217120000-abcdef123456"}, // go install …@main
		{"dev", mod("(devel)"), "dev"}, // go run in a checkout
		{"dev", mod(""), "dev"},
		{"dev", nil, "dev"},
	} {
		if got := buildVersion(c.ldflags, c.info); got != c.want {
			t.Errorf("buildVersion(%q, %v) = %q, want %q", c.ldflags, c.info, got, c.want)
		}
	}
}
