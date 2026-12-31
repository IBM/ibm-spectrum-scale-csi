package runner

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
)

func TestWriteReports(t *testing.T) {
	dir := t.TempDir()
	results := []Result{
		{ID: "a.ok", Status: Pass, Seconds: 1, Exchanges: []gui.Exchange{{
			Method: "GET", Path: "/cluster", HTTP: 200,
			Response: []byte(`{"cluster":{"clusterName":"c1"},"accessKey":"***"}`),
		}}},
		{ID: "b.bad", Status: Fail, Message: "GET /x: <field> missing", Exchanges: []gui.Exchange{{
			Method: "POST", Path: "/y", Request: []byte(`{"n":1}`), HTTP: 400,
			Response: []byte(`{"status":{"code":400,"message":"nope"}}`),
		}}},
		{ID: "c.skip", Status: Skip, Message: "requires something"},
	}
	jp, hp, err := WriteReports(filepath.Join(dir, "nested"), Meta{RunID: "r1", GUI: "https://gui", User: "u", Filesystem: "fs1"}, results)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{jp, hp} {
		if !regexp.MustCompile(`csi-api-suite-\d{2}-\d{2}-\d{4}-\d{2}-\d{2}-\d{2}\.(json|html)$`).MatchString(p) {
			t.Errorf("report name has no timestamp: %s", p)
		}
	}
	js, _ := os.ReadFile(jp)
	h, _ := os.ReadFile(hp)
	for name, doc := range map[string]string{"json": string(js), "html": string(h)} {
		if !strings.Contains(doc, "clusterName") || !strings.Contains(doc, "nope") {
			t.Errorf("%s report lacks the GUI response body", name)
		}
		if strings.Contains(doc, "gui_password") {
			t.Errorf("%s report contains a password", name)
		}
	}
	if !strings.Contains(string(h), "&lt;field&gt;") {
		t.Error("html report did not escape the failure message")
	}
	if !strings.Contains(string(h), "<details class=\"fail\" open>") {
		t.Error("failed case should be expanded in the html report")
	}
}
