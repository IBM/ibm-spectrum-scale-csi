package cases

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/manifest"
)

// TestEveryConnectorFunctionIsCovered reads the SpectrumScaleConnector interface of the driver and requires
// that each function is either tested by a manifest endpoint (csi_functions) or reported by
// scaleapi-function.* (scale_functions.go), and never both. A new connector function therefore breaks
// this test until it is mapped to a v3 call or listed as having none.
func TestEveryConnectorFunctionIsCovered(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "driver", "csiplugin", "connectors", "connectors.go"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	start := strings.Index(body, "type SpectrumScaleConnector interface")
	if start < 0 {
		t.Fatal("SpectrumScaleConnector interface not found in connectors.go")
	}
	end := strings.Index(body[start:], "\n}")
	fnRe := regexp.MustCompile(`(?m)^\s+([A-Z][A-Za-z0-9]*)\(`)
	var iface []string
	for _, m := range fnRe.FindAllStringSubmatch(body[start:start+end], -1) {
		iface = append(iface, m[1])
	}
	if len(iface) == 0 {
		t.Fatal("no functions found in the connector interface")
	}

	m, err := manifest.Load(filepath.Join("..", "..", "manifest", "scale-apis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	tested := map[string]bool{}
	for _, ep := range m.Endpoints {
		for _, f := range ep.CSIFunctions {
			tested[f] = true
		}
	}
	listed := map[string]bool{}
	for _, f := range scaleFunctions {
		listed[f.name] = true
	}
	for _, f := range iface {
		switch {
		case tested[f] && listed[f]:
			t.Errorf("%s is tested by a manifest endpoint and also listed in scale_functions.go", f)
		case !tested[f] && !listed[f]:
			t.Errorf("%s is a connector function with no manifest endpoint and not listed in scale_functions.go", f)
		}
	}
}
