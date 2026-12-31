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
	return File{GUI: GUI{URL: "https://f", User: "fu", Password: "fp"}, Scale: GUI{URL: "https://s", User: "su", Password: "sp"}, Filesystem: "fsfile"}
}

// The example file must list every key, and loading it with empty values must give the defaults.
func TestExampleFileHasEveryKeyAndEmptyMeansDefault(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "env.example.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Every json tag of File and its sections must appear in the example.
	for _, key := range []string{
		`"api"`, `"gui"`, `"scale"`, `"url"`, `"user"`, `"password"`, `"insecure_skip_verify"`, `"filesystem"`, `"nodeclass"`, `"manifest"`,
		`"filter"`, `"case_timeout"`, `"caps"`, `"output"`, `"quiet"`, `"debug"`, `"report_dir"`, `"no_report"`,
		`"responses_dir"`, `"record_responses"`, `"junit"`, `"json"`, `"mount_test"`, `"enabled"`, `"node"`, `"cos"`,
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
	if st.NodeClass != DefaultNodeClass || st.Manifest != DefaultManifest(APIGUI) || st.CaseTimeout != DefaultTimeout ||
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
	record := true
	f.Output = Output{Quiet: true, ReportDir: "out", ResponsesDir: "smp", RecordResponses: &record, JUnit: "j.xml", JSON: "s.json"}
	f.MountTest = MountTest{Enabled: true, Node: "n1", Filesystem: "fs9"}
	f.COS = COS{Enabled: true, Endpoint: "https://s3", Bucket: "b", AccessKey: "a", SecretKey: "s", GatewayNode: "gw", Mode: "sw"}
	st, err := Resolve(f, Flags{Set: map[string]bool{}}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if st.NodeClass != "myclass" || st.Manifest != "m.yaml" || st.Filter != "^fileset" || st.CaseTimeout != 90*time.Second ||
		st.ReportDir != "out" || st.ResponsesDir != "smp" || st.Junit != "j.xml" || st.JSON != "s.json" || !st.Quiet ||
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
	st, err := Resolve(f, Flags{ReportDir: "", ResponsesDir: "", Set: map[string]bool{"report-dir": true, "responses-dir": true}}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if st.ReportDir != "" || st.ResponsesDir != "" {
		t.Errorf("--report-dir \"\" and --responses-dir \"\" must turn the outputs off: %+v", st)
	}
}

func TestNoReportAndNoRecordingInFile(t *testing.T) {
	f := base()
	off := false
	f.Output.NoReport, f.Output.RecordResponses = true, &off
	st, _ := Resolve(f, Flags{Set: map[string]bool{}}, env(nil))
	if st.ReportDir != "" || st.ResponsesDir != "" {
		t.Errorf("no_report/record_responses=false must turn the outputs off: %+v", st)
	}
}

func TestResponsesAreNotRecordedByDefault(t *testing.T) {
	// key absent: record_responses defaults to false
	st, err := Resolve(base(), Flags{Set: map[string]bool{}}, env(nil))
	if err != nil || st.ResponsesDir != "" {
		t.Fatalf("GUI responses must not be recorded unless asked for: %v %q", err, st.ResponsesDir)
	}
	// a responses_dir alone does not switch recording on
	f := base()
	f.Output.ResponsesDir = "smp"
	if st, _ = Resolve(f, Flags{Set: map[string]bool{}}, env(nil)); st.ResponsesDir != "" {
		t.Errorf("responses_dir without record_responses=true must stay off, got %q", st.ResponsesDir)
	}
	// "record_responses": true switches recording on, in the default directory
	yes := true
	f = base()
	f.Output.RecordResponses = &yes
	if st, _ = Resolve(f, Flags{Set: map[string]bool{}}, env(nil)); st.ResponsesDir != DefaultResponsesDir(APIGUI) {
		t.Errorf("record_responses=true must record into %s, got %q", DefaultResponsesDir(APIGUI), st.ResponsesDir)
	}
	// a typed --responses-dir switches it on although the file leaves it off
	if st, _ = Resolve(base(), Flags{ResponsesDir: "mine", Set: map[string]bool{"responses-dir": true}}, env(nil)); st.ResponsesDir != "mine" {
		t.Errorf("--responses-dir must switch recording on, got %q", st.ResponsesDir)
	}
}

func TestRecordResponsesAcceptsNullAndAbsent(t *testing.T) {
	for _, body := range []string{`{"output":{}}`, `{"output":{"record_responses":null}}`} {
		c, err := Load(write(t, body, 0o600))
		if err != nil || c.Output.RecordResponses != nil {
			t.Errorf("%s: want nil (= default false), got %v %v", body, c, err)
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

func TestAPISelectsPerAPIDefaults(t *testing.T) {
	yes := true
	for _, c := range []struct{ file, flag, env, want string }{
		{"", "", "", APIGUI}, {"scale", "", "", APIScale}, {"scale", "gui", "", APIGUI}, {"gui", "", "scale", APIScale},
	} {
		f := base()
		f.API = c.file
		f.Output.RecordResponses = &yes
		st, err := Resolve(f, Flags{API: c.flag, Set: map[string]bool{}}, env(map[string]string{"TS_API": c.env}))
		if err != nil || st.API != c.want {
			t.Fatalf("%+v: api=%q err=%v", c, st.API, err)
		}
		if st.Manifest != "manifest/"+c.want+"-apis.yaml" || st.ResponsesDir != "testdata/"+c.want+"-apis/responses" {
			t.Errorf("%+v: wrong per-API defaults: %q %q", c, st.Manifest, st.ResponsesDir)
		}
	}
	f := base()
	f.API = "v3"
	if _, err := Resolve(f, Flags{Set: map[string]bool{}}, env(nil)); err == nil {
		t.Error("an unknown api must be rejected")
	}
}

// --api scale takes its address and credentials from TS_SCALE_* or the scale section, never from the GUI ones.
func TestScaleConnectionSettings(t *testing.T) {
	f := base()
	f.API = APIScale
	st, err := Resolve(f, Flags{Set: map[string]bool{}}, env(nil))
	if err != nil || st.URL != "https://s" || st.User != "su" || st.Password != "sp" || st.Source["url"] != "file" {
		t.Fatalf("scale section not used: %+v %v", st, err)
	}
	st, err = Resolve(f, Flags{Set: map[string]bool{}}, env(map[string]string{
		"TS_SCALE_URL": "https://e", "TS_SCALE_USER": "eu", "TS_SCALE_PASSWORD": "ep", "TS_URL": "https://g"}))
	if err != nil || st.URL != "https://e" || st.User != "eu" || st.Password != "ep" || st.Source["password"] != "env TS_SCALE_PASSWORD" {
		t.Fatalf("TS_SCALE_* must win: %+v %v", st, err)
	}
	f.Scale = GUI{}
	if _, err := Resolve(f, Flags{Set: map[string]bool{}}, env(map[string]string{"TS_URL": "https://g"})); err == nil ||
		!strings.Contains(err.Error(), "TS_SCALE_URL") {
		t.Errorf("the GUI settings must not satisfy --api scale, got %v", err)
	}
}
