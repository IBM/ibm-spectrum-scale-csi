package manifest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGUIManifestLoads(t *testing.T) {
	m, err := Load(filepath.Join("..", "..", "manifest", "gui-apis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if m.APIVersion != "v2" || m.BasePath != "/scalemgmt/v2" || len(m.Endpoints) == 0 {
		t.Fatalf("unexpected GUI manifest header: %q %q, %d endpoints", m.APIVersion, m.BasePath, len(m.Endpoints))
	}
}

func TestBasePathIsRequired(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.yaml")
	if err := os.WriteFile(p, []byte("version: 1\nendpoints: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Error("a manifest without base_path must be rejected")
	}
}
