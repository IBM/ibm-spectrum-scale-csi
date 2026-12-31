package config

import (
	"fmt"
	"strings"
	"time"
)

// The two REST APIs the suite can test. Each has its own manifest (manifest/<api>-apis.yaml) and its
// own recorded responses (testdata/<api>-apis/responses), so the same runner serves both.
const (
	APIGUI   = "gui"   // IBM Storage Scale GUI REST API v2, /scalemgmt/v2
	APIScale = "scale" // Scale REST API v3; endpoints differ from v2
)

// ParseAPI validates an api name; empty means the GUI API.
func ParseAPI(s string) (string, error) {
	switch s {
	case "", APIGUI:
		return APIGUI, nil
	case APIScale:
		return APIScale, nil
	}
	return "", fmt.Errorf("api %q is not supported: use %q or %q", s, APIGUI, APIScale)
}

// DefaultManifest is the contract file of an API.
func DefaultManifest(api string) string { return "manifest/" + api + "-apis.yaml" }

// DefaultResponsesDir is where the recorded real responses of an API go.
func DefaultResponsesDir(api string) string { return "testdata/" + api + "-apis/responses" }

// Default values used when neither a flag, an environment variable nor the file gives one.
const (
	DefaultNodeClass = "gatewayNodes"
	DefaultReportDir = "reports"
	DefaultTimeout   = 5 * time.Minute
	DefaultCOSMode   = "ro"
)

// Flags are the command-line values. Set records which flags the user actually typed, so that an
// explicit empty --report-dir "" can switch the report off, and a typed --responses-dir DIR switches
// response recording on even though the file leaves it off.
type Flags struct {
	API, Filesystem, Manifest, Filter, NodeClass, Caps, CaseTimeout string
	Junit, JSON, ReportDir, ResponsesDir, MountNode                 string
	Insecure, Quiet, Debug, MountTest, COSTest                      bool
	Set                                                             map[string]bool
}

// Settings is everything the run needs, after flags, environment, file and defaults are merged.
type Settings struct {
	API                     string // gui or scale
	URL, User, Password     string
	Insecure                bool
	Filesystem, NodeClass   string
	Manifest, Filter        string
	CaseTimeout             time.Duration
	Caps                    []string
	Quiet, Debug            bool
	ReportDir, ResponsesDir string // empty = off
	Junit, JSON             string
	MountTest               bool
	MountNode, MountFS      string
	COS                     COS
	Source                  map[string]string // setting name -> where the value came from: flag, env TS_X, file or default
}

// Resolve merges the sources. getenv is os.Getenv in production. It returns an error when something
// required is missing or a value is malformed.
func Resolve(f File, fl Flags, getenv func(string) string) (Settings, error) {
	s := Settings{Source: map[string]string{}}
	api, err := ParseAPI(s.pick("api", cand{fl.API, "flag"}, cand{getenv("TS_API"), "env TS_API"}, cand{f.API, "file"}))
	if err != nil {
		return s, err
	}
	s.API = api
	// The v3 API has its own address and credentials: TS_SCALE_* and the "scale" section of the file.
	// TS_INSECURE applies to both APIs.
	conn, prefix, section := f.GUI, "TS_", "gui"
	if api == APIScale {
		conn, prefix, section = f.Scale, "TS_SCALE_", "scale"
	}
	s.URL = s.pick("url", cand{getenv(prefix + "URL"), "env " + prefix + "URL"}, cand{conn.URL, "file"})
	s.User = s.pick("user", cand{getenv(prefix + "USER"), "env " + prefix + "USER"}, cand{conn.User, "file"})
	s.Password = s.pick("password", cand{getenv(prefix + "PASSWORD"), "env " + prefix + "PASSWORD"}, cand{conn.Password, "file"})
	if s.URL == "" || s.User == "" || s.Password == "" {
		return s, fmt.Errorf("%s url, user and password are required: set %sURL, %sUSER, %sPASSWORD or the %s section of the input file",
			section, prefix, prefix, prefix, section)
	}
	s.Insecure = s.flagEnvFile("insecure_skip_verify", fl.Insecure, getenv("TS_INSECURE") == "1", "TS_INSECURE", conn.InsecureSkipVerify)

	s.Filesystem = s.pick("filesystem", cand{fl.Filesystem, "flag"}, cand{getenv("TS_FS"), "env TS_FS"}, cand{f.Filesystem, "file"})
	if s.Filesystem == "" {
		return s, fmt.Errorf("filesystem is required: --filesystem, TS_FS or \"filesystem\" in the input file")
	}
	s.NodeClass = s.pick("nodeclass", cand{fl.NodeClass, "flag"}, cand{getenv("TS_NODECLASS"), "env TS_NODECLASS"}, cand{f.NodeClass, "file"}, cand{DefaultNodeClass, "default"})
	s.Manifest = s.pick("manifest", cand{fl.Manifest, "flag"}, cand{f.Manifest, "file"}, cand{DefaultManifest(api), "default"})
	s.Filter = s.pick("filter", cand{fl.Filter, "flag"}, cand{f.Filter, "file"})

	s.CaseTimeout = DefaultTimeout
	if t := s.pick("case_timeout", cand{fl.CaseTimeout, "flag"}, cand{f.CaseTimeout, "file"}, cand{DefaultTimeout.String(), "default"}); t != DefaultTimeout.String() {
		d, err := time.ParseDuration(t)
		if err != nil || d <= 0 {
			return s, fmt.Errorf("case_timeout %q must be a positive duration like 5m or 90s", t)
		}
		s.CaseTimeout = d
	}

	s.Source["caps"] = "default"
	if strings.TrimSpace(fl.Caps) != "" {
		s.Source["caps"] = "flag"
	} else if len(f.Caps) > 0 {
		s.Source["caps"] = "file"
	}
	for _, c := range append(strings.Split(fl.Caps, ","), f.Caps...) {
		if c = strings.TrimSpace(c); c != "" {
			s.Caps = append(s.Caps, c)
		}
	}

	s.Quiet = s.flagEnvFile("quiet", fl.Quiet, false, "", f.Output.Quiet)
	s.Debug = s.flagEnvFile("debug", fl.Debug, false, "", f.Output.Debug)
	s.Junit = s.pick("junit", cand{fl.Junit, "flag"}, cand{f.Output.JUnit, "file"})
	s.JSON = s.pick("json", cand{fl.JSON, "flag"}, cand{f.Output.JSON, "file"})
	s.ReportDir = s.outDir("report_dir", fl, "report-dir", fl.ReportDir, f.Output.ReportDir, f.Output.NoReport,
		"file (no_report)", DefaultReportDir)
	noRecord := f.Output.RecordResponses == nil || !*f.Output.RecordResponses // recording GUI responses is opt-in
	offFrom := "default (recording is opt-in)"
	if f.Output.RecordResponses != nil {
		offFrom = "file (record_responses=false)"
	}
	s.ResponsesDir = s.outDir("responses_dir", fl, "responses-dir", fl.ResponsesDir, f.Output.ResponsesDir, noRecord,
		offFrom, DefaultResponsesDir(api))

	s.MountTest = s.flagEnvFile("mount_test", fl.MountTest, getenv("TS_MOUNT_TEST") == "1", "TS_MOUNT_TEST", f.MountTest.Enabled)
	s.MountNode = s.pick("mount_node", cand{fl.MountNode, "flag"}, cand{getenv("TS_MOUNT_NODE"), "env TS_MOUNT_NODE"}, cand{f.MountTest.Node, "file"})
	s.MountFS = s.pick("mount_filesystem", cand{getenv("TS_MOUNT_FS"), "env TS_MOUNT_FS"}, cand{f.MountTest.Filesystem, "file"},
		cand{s.Filesystem, "filesystem"})

	s.COS = f.COS
	s.COS.Enabled = s.flagEnvFile("cos", fl.COSTest, getenv("TS_COS_TEST") == "1", "TS_COS_TEST", f.COS.Enabled)
	s.COS.AccessKey = s.pick("cos_access_key", cand{getenv("TS_COS_ACCESS_KEY"), "env TS_COS_ACCESS_KEY"}, cand{f.COS.AccessKey, "file"})
	s.COS.SecretKey = s.pick("cos_secret_key", cand{getenv("TS_COS_SECRET_KEY"), "env TS_COS_SECRET_KEY"}, cand{f.COS.SecretKey, "file"})
	s.COS.Mode = s.pick("cos_mode", cand{f.COS.Mode, "file"}, cand{DefaultCOSMode, "default"})
	return s, nil
}

// cand is one possible value of a setting and where it comes from.
type cand struct{ v, from string }

// pick returns the first non-empty candidate and records where it came from. When none is set the
// source is "default" (the setting is optional and off or empty).
func (s *Settings) pick(key string, cs ...cand) string {
	for _, c := range cs {
		if c.v != "" {
			s.Source[key] = c.from
			return c.v
		}
	}
	s.Source[key] = "default"
	return ""
}

// flagEnvFile merges a boolean from a flag, an environment variable and the file; an unset switch is "default".
func (s *Settings) flagEnvFile(key string, flagOn, envOn bool, envName string, fileOn bool) bool {
	switch {
	case flagOn:
		s.Source[key] = "flag"
	case envOn:
		s.Source[key] = "env " + envName
	case fileOn:
		s.Source[key] = "file"
	default:
		s.Source[key] = "default"
	}
	return flagOn || envOn || fileOn
}

// outDir resolves an output directory and records where the value came from. A flag the user typed
// wins even when empty (empty = off); otherwise the file value, then the default, unless the output is off
// (offFrom says why, for the summary).
func (s *Settings) outDir(key string, fl Flags, flagName, flagVal, fileVal string, off bool, offFrom, def string) string {
	switch {
	case fl.Set[flagName]:
		s.Source[key] = "flag"
		return flagVal
	case off:
		s.Source[key] = offFrom
		return ""
	case fileVal != "":
		s.Source[key] = "file"
		return fileVal
	}
	s.Source[key] = "default"
	return def
}
