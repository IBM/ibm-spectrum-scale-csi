package config

import (
	"bytes"
	"strings"
	"testing"
)

func TestSummaryShowsSourcesAndHidesSecrets(t *testing.T) {
	f := base()
	f.Output.JUnit = "j.xml"
	f.COS = COS{Enabled: true, Endpoint: "https://s3", Bucket: "b", AccessKey: "AKIAX", SecretKey: "topsecret", GatewayNode: "gw"}
	st, err := Resolve(f, Flags{Filesystem: "fsflag", Set: map[string]bool{}}, env(map[string]string{"TS_USER": "envuser", "TS_PASSWORD": "pw-secret"}))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	st.WriteSummary(&b, "env.json")
	out := b.String()
	for _, secret := range []string{"pw-secret", "fp", "AKIAX", "topsecret"} {
		if strings.Contains(out, " "+secret+" ") || strings.Contains(out, secret+"\n") {
			t.Errorf("secret %q printed:\n%s", secret, out)
		}
	}
	for _, want := range []string{
		"input file: env.json",
		"api                gui", "[default]", // nothing set api
		"envuser", "[env TS_USER]",
		"fsflag", "[flag]",
		"manifest/gui-apis.yaml", "j.xml", "[file]",
		"reports", // default report dir
		"responses dir     ", "off", "default (recording is opt-in)",
		"set (hidden)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
