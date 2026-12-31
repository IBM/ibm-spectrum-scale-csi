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

func TestScaleManifestLoads(t *testing.T) {
	m, err := Load(filepath.Join("..", "..", "manifest", "scale-apis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if m.APIVersion != "v3" || m.BasePath != "/scalemgmt/v3" {
		t.Fatalf("unexpected scale manifest header: %q %q", m.APIVersion, m.BasePath)
	}
	if len(m.APIs) == 0 {
		t.Fatalf("expected at least one API definition, got none")
	}
	for _, a := range m.APIs {
		for _, c := range a.Calls {
			if m.Find(c) == nil {
				t.Errorf("api %s call %s is not an endpoint", a.ID, c)
			}
		}
	}
}

func TestAPIMappingIsChecked(t *testing.T) {
	head := "version: 1\napi_version: v3\nbase_path: /scalemgmt/v3\n"
	cases := map[string]string{
		"unknown call":   head + "apis:\n  - {id: api-1, calls: [scaleapi-9.9]}\nendpoints: []\n",
		"unknown status": head + "apis:\n  - {id: api-1, calls: [c], params: [{v2: a, call: c, status: maybe}]}\nendpoints:\n  - {id: c}\n",
		"param call not in calls": head + "apis:\n  - {id: api-1, calls: [c], params: [{v2: a, call: d, status: ok}]}\n" +
			"endpoints:\n  - {id: c}\n  - {id: d}\n",
		"endpoint of undefined api": head + "endpoints:\n  - {id: c, api: api-7}\n",
	}
	for name, body := range cases {
		p := filepath.Join(t.TempDir(), "m.yaml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil {
			t.Errorf("%s: must be rejected", name)
		}
	}
}
