package renames

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildFromMetadata(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "exporter/lumengrpc/metadata.yaml"), "type: lumen_grpc\ndeprecated_type: lumen\nstatus:\n  class: exporter\n")
	write(t, filepath.Join(dir, "receiver/lumen/metadata.yaml"), "type: lumen\nstatus:\n  class: receiver\n")
	write(t, filepath.Join(dir, "processor/batcher/metadata.yaml"), "type: batch_lumen\ndeprecated_type: [batchlumen, lumenbatch]\nstatus:\n  class: processor\n")
	write(t, filepath.Join(dir, "pkg/x/metadata.yaml"), "type: helper\ndeprecated_type: old\nstatus:\n  class: pkg\n")
	write(t, filepath.Join(dir, "testdata/metadata.yaml"), "type: fake\ndeprecated_type: f\nstatus:\n  class: exporter\n")
	m, files, err := Build(dir)
	if err != nil {
		t.Fatal(err)
	}
	if files != 3 {
		t.Errorf("read %d component files, want 3 (pkg and testdata skipped)", files)
	}
	if m.New("exporter", "lumen") != "lumen_grpc" || m.New("receiver", "lumen") != "" {
		t.Errorf("exporter lumen -> %q, receiver lumen -> %q", m.New("exporter", "lumen"), m.New("receiver", "lumen"))
	}
	if m.New("processor", "lumenbatch") != "batch_lumen" || m.Count() != 3 {
		t.Errorf("list of deprecated types: %v", m.Renames)
	}
	if !m.Current("receiver", "lumen") || m.Current("exporter", "lumen") {
		t.Error("current types wrong")
	}
	// the written map loads back the same
	b, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "renames.yaml")
	write(t, p, string(b))
	back, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if back.New("exporter", "lumen") != "lumen_grpc" || !back.Current("receiver", "lumen") {
		t.Errorf("round trip lost data:\n%s", b)
	}
}
