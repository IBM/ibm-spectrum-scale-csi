package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func base() File {
	return File{GUI: GUI{URL: "https://f", User: "fu", Password: "fp"}, Filesystem: "fsfile"}
}

// The example file must list every key, and loading it with empty values must give the defaults.
func TestExampleFileHasEveryKeyAndEmptyMeansDefault(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "env.example.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Every json tag of File and its sections must appear in the example.
	for _, key := range []string{
		`"gui"`, `"url"`, `"user"`, `"password"`, `"insecure_skip_verify"`, `"filesystem"`, `"nodeclass"`, `"manifest"`,
		`"filter"`, `"case_timeout"`, `"caps"`, `"output"`, `"quiet"`, `"debug"`, `"report_dir"`, `"no_report"`,
		`"samples_dir"`, `"no_samples"`, `"junit"`, `"json"`, `"mount_test"`, `"enabled"`, `"node"`, `"cos"`,
		`"endpoint"`, `"bucket"`, `"access_key"`, `"secret_key"`, `"gateway_node"`, `"mode"`,
	} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("env.example.json lacks the key %s", key)
		}
	}
	c, err := Load(filepath.Join("..", "..", "env.example.json"))
	if err != nil {
		t.Fatalf("the example file must load: %v", err)
	}
	st, err := Resolve(*c, Flags{Set: map[string]bool{}}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if st.NodeClass != DefaultNodeClass || st.Manifest != DefaultManifest || st.CaseTimeout != DefaultTimeout ||
		st.ReportDir != DefaultReportDir || st.COS.Mode != DefaultCOSMode {
		t.Errorf("empty values must fall back to the defaults: %+v", st)
	}
	if st.MountTest || st.COS.Enabled || st.Quiet || st.Debug || st.Insecure || st.Filter != "" {
		t.Errorf("opt-in and switch settings must be off when the file leaves them at their zero value: %+v", st)
	}
}

func TestNonEmptyFileValuesAreUsed(t *testing.T) {
	f := base()
	f.NodeClass, f.Manifest, f.Filter, f.CaseTimeout = "myclass", "m.yaml", "^fileset", "90s"
	f.Caps = []string{"auth_negative"}
	record := false
	f.Output = Output{Quiet: true, ReportDir: "out", SamplesDir: "smp", NoSamples: &record, JUnit: "j.xml", JSON: "s.json"}
	f.MountTest = MountTest{Enabled: true, Node: "n1", Filesystem: "fs9"}
	f.COS = COS{Enabled: true, Endpoint: "https://s3", Bucket: "b", AccessKey: "a", SecretKey: "s", GatewayNode: "gw", Mode: "sw"}
	st, err := Resolve(f, Flags{Set: map[string]bool{}}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if st.NodeClass != "myclass" || st.Manifest != "m.yaml" || st.Filter != "^fileset" || st.CaseTimeout != 90*time.Second ||
		st.ReportDir != "out" || st.SamplesDir != "smp" || st.Junit != "j.xml" || st.JSON != "s.json" || !st.Quiet ||
		!st.MountTest || st.MountNode != "n1" || st.MountFS != "fs9" ||
		!st.COS.Enabled || st.COS.Endpoint != "https://s3" || st.COS.Mode != "sw" || st.COS.GatewayNode != "gw" ||
		len(st.Caps) != 1 || st.Caps[0] != "auth_negative" {
		t.Errorf("non-empty file values were not used: %+v", st)
	}
}

func TestPrecedenceFlagThenEnvThenFile(t *testing.T) {
	f := base()
	f.NodeClass = "file"
	e := env(map[string]string{"TS_URL": "https://env", "TS_FS": "fsenv", "TS_NODECLASS": "env"})
	st, err := Resolve(f, Flags{NodeClass: "flag", Set: map[string]bool{}}, e)
	if err != nil {
		t.Fatal(err)
	}
	if st.NodeClass != "flag" || st.URL != "https://env" || st.User != "fu" || st.Filesystem != "fsenv" {
		t.Errorf("want flag > env > file: %+v", st)
	}
}

func TestEmptyFlagSwitchesOutputOff(t *testing.T) {
	f := base()
	f.Output.ReportDir = "out"
	st, err := Resolve(f, Flags{ReportDir: "", SamplesDir: "", Set: map[string]bool{"report-dir": true, "samples-dir": true}}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if st.ReportDir != "" || st.SamplesDir != "" {
		t.Errorf("--report-dir \"\" and --samples-dir \"\" must turn the outputs off: %+v", st)
	}
}

func TestNoReportAndNoSamplesInFile(t *testing.T) {
	f := base()
	off := true
	f.Output.NoReport, f.Output.NoSamples = true, &off
	st, _ := Resolve(f, Flags{Set: map[string]bool{}}, env(nil))
	if st.ReportDir != "" || st.SamplesDir != "" {
		t.Errorf("no_report/no_samples must turn the outputs off: %+v", st)
	}
}

func TestSamplesAreOffByDefault(t *testing.T) {
	// key absent: no_samples defaults to true
	st, err := Resolve(base(), Flags{Set: map[string]bool{}}, env(nil))
	if err != nil || st.SamplesDir != "" {
		t.Fatalf("samples must not be recorded unless asked for: %v %q", err, st.SamplesDir)
	}
	// a samples_dir alone does not switch recording on
	f := base()
	f.Output.SamplesDir = "smp"
	if st, _ = Resolve(f, Flags{Set: map[string]bool{}}, env(nil)); st.SamplesDir != "" {
		t.Errorf("samples_dir without no_samples=false must stay off, got %q", st.SamplesDir)
	}
	// "no_samples": false switches recording on, in the default directory
	no := false
	f = base()
	f.Output.NoSamples = &no
	if st, _ = Resolve(f, Flags{Set: map[string]bool{}}, env(nil)); st.SamplesDir != DefaultSamplesDir {
		t.Errorf("no_samples=false must record into %s, got %q", DefaultSamplesDir, st.SamplesDir)
	}
	// a typed --samples-dir switches it on although the file leaves it off
	if st, _ = Resolve(base(), Flags{SamplesDir: "mine", Set: map[string]bool{"samples-dir": true}}, env(nil)); st.SamplesDir != "mine" {
		t.Errorf("--samples-dir must switch recording on, got %q", st.SamplesDir)
	}
}

func TestNoSamplesAcceptsNullAndAbsent(t *testing.T) {
	for _, body := range []string{`{"output":{}}`, `{"output":{"no_samples":null}}`} {
		c, err := Load(write(t, body, 0o600))
		if err != nil || c.Output.NoSamples != nil {
			t.Errorf("%s: want nil (= default true), got %v %v", body, c, err)
		}
	}
}

func TestResolveErrors(t *testing.T) {
	if _, err := Resolve(File{Filesystem: "fs1"}, Flags{Set: map[string]bool{}}, env(nil)); err == nil || !strings.Contains(err.Error(), "password") {
		t.Errorf("missing GUI settings must be an error, got %v", err)
	}
	f := base()
	f.Filesystem = ""
	if _, err := Resolve(f, Flags{Set: map[string]bool{}}, env(nil)); err == nil || !strings.Contains(err.Error(), "filesystem") {
		t.Errorf("missing filesystem must be an error, got %v", err)
	}
	f = base()
	f.CaseTimeout = "soon"
	if _, err := Resolve(f, Flags{Set: map[string]bool{}}, env(nil)); err == nil || !strings.Contains(err.Error(), "case_timeout") {
		t.Errorf("a malformed timeout must be an error, got %v", err)
	}
}
