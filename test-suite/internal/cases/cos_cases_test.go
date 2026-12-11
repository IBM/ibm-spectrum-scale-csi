package cases

import (
	"strings"
	"testing"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

func env(k runner.COS) *runner.Env {
	return &runner.Env{FS: "fs1", RunID: "r1", COS: k, State: map[string]any{}}
}

func TestCOSReady(t *testing.T) {
	ok := runner.COS{Enabled: true, Endpoint: "https://s3.example.com:9000", Bucket: "b", AccessKey: "a", SecretKey: "s", GatewayNode: "gw1", Mode: "ro"}
	tests := []struct {
		name string
		mut  func(k *runner.COS)
		want string // substring of the skip reason; "" = ready
	}{
		{"ready", func(*runner.COS) {}, ""},
		{"off by default", func(k *runner.COS) { k.Enabled = false }, "is off"},
		{"no bucket", func(k *runner.COS) { k.Bucket = "" }, "endpoint or cos.bucket"},
		{"no keys", func(k *runner.COS) { k.SecretKey = "" }, "access key"},
		{"bad endpoint", func(k *runner.COS) { k.Endpoint = "s3.example.com" }, "must be a URL"},
		{"no gateway", func(k *runner.COS) { k.GatewayNode = "" }, "no gateway node"},
	}
	for _, tc := range tests {
		k := ok
		tc.mut(&k)
		got := cosReady(env(k))
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want it to contain %q", tc.name, got, tc.want)
		}
	}
}

func TestCOSGatewayFallsBackToGUINode(t *testing.T) {
	e := env(runner.COS{Enabled: true, Endpoint: "https://s3:443", Bucket: "b", AccessKey: "a", SecretKey: "s"})
	e.State["gatewayNode"] = "gw-from-gui"
	if cosReady(e) != "" || cosGateway(e) != "gw-from-gui" {
		t.Errorf("should use the gateway node the GUI reported, got %q", cosGateway(e))
	}
}

func TestCOSNamesAreSuiteOwned(t *testing.T) {
	e := env(runner.COS{Bucket: "b"})
	for _, n := range []string{cosMap(e), cosFset(e)} {
		if !strings.HasPrefix(n, "csits-") {
			t.Errorf("%s would not be recognised as a suite object by cleanup-stale", n)
		}
	}
	if cosKeyID(e) != "b:"+cosMap(e) {
		t.Errorf("bucket key id must be <bucket>:<export map> as the driver builds it, got %s", cosKeyID(e))
	}
}

func TestUnauthorizedCasesAreLast(t *testing.T) {
	all := All()
	seen := false
	n := 0
	for _, c := range all {
		bad := strings.HasSuffix(c.ID, "unauthorized")
		if bad {
			seen = true
			n++
		} else if seen {
			t.Errorf("%s comes after a wrong-password case; they must all be last", c.ID)
		}
	}
	if n < 20 {
		t.Errorf("expected the wrong-password cases to be present, found %d", n)
	}
}

func TestUnauthorizedLastKeepsOrder(t *testing.T) {
	in := []runner.Case{{ID: "a"}, {ID: "x.unauthorized"}, {ID: "b"}, {ID: "y.alt_unauthorized"}, {ID: "c"}}
	var got []string
	for _, c := range unauthorizedLast(in) {
		got = append(got, c.ID)
	}
	if strings.Join(got, ",") != "a,b,c,x.unauthorized,y.alt_unauthorized" {
		t.Errorf("got %v", got)
	}
}
