package config

import (
	"fmt"
	"strings"
	"time"
)

// Default values used when neither a flag, an environment variable nor the file gives one.
const (
	DefaultManifest   = "manifest/endpoints.yaml"
	DefaultNodeClass  = "gatewayNodes"
	DefaultReportDir  = "reports"
	DefaultSamplesDir = "testdata/gui-samples"
	DefaultTimeout    = 5 * time.Minute
	DefaultCOSMode    = "ro"
)

// Flags are the command-line values. Set records which flags the user actually typed, so that an
// explicit empty --report-dir "" can switch the report off, and a typed --samples-dir DIR switches
// sample recording on even though the file leaves it off.
type Flags struct {
	Filesystem, Manifest, Filter, NodeClass, Caps, CaseTimeout string
	Junit, JSON, ReportDir, SamplesDir, MountNode              string
	Insecure, Quiet, Debug, MountTest, COSTest                 bool
	Set                                                        map[string]bool
}

// Settings is everything the run needs, after flags, environment, file and defaults are merged.
type Settings struct {
	URL, User, Password   string
	Insecure              bool
	Filesystem, NodeClass string
	Manifest, Filter      string
	CaseTimeout           time.Duration
	Caps                  []string
	Quiet, Debug          bool
	ReportDir, SamplesDir string // empty = off
	Junit, JSON           string
	MountTest             bool
	MountNode, MountFS    string
	COS                   COS
}

// Resolve merges the sources. getenv is os.Getenv in production. It returns an error when something
// required is missing or a value is malformed.
func Resolve(f File, fl Flags, getenv func(string) string) (Settings, error) {
	var s Settings
	s.URL = First(getenv("TS_URL"), f.GUI.URL)
	s.User = First(getenv("TS_USER"), f.GUI.User)
	s.Password = First(getenv("TS_PASSWORD"), f.GUI.Password)
	if s.URL == "" || s.User == "" || s.Password == "" {
		return s, fmt.Errorf("GUI url, user and password are required: set TS_URL, TS_USER, TS_PASSWORD or the gui section of the input file")
	}
	s.Insecure = fl.Insecure || getenv("TS_INSECURE") == "1" || f.GUI.InsecureSkipVerify

	s.Filesystem = First(fl.Filesystem, getenv("TS_FS"), f.Filesystem)
	if s.Filesystem == "" {
		return s, fmt.Errorf("filesystem is required: --filesystem, TS_FS or \"filesystem\" in the input file")
	}
	s.NodeClass = First(fl.NodeClass, getenv("TS_NODECLASS"), f.NodeClass, DefaultNodeClass)
	s.Manifest = First(fl.Manifest, f.Manifest, DefaultManifest)
	s.Filter = First(fl.Filter, f.Filter)

	s.CaseTimeout = DefaultTimeout
	if t := First(fl.CaseTimeout, f.CaseTimeout); t != "" {
		d, err := time.ParseDuration(t)
		if err != nil || d <= 0 {
			return s, fmt.Errorf("case_timeout %q must be a positive duration like 5m or 90s", t)
		}
		s.CaseTimeout = d
	}

	for _, c := range append(strings.Split(fl.Caps, ","), f.Caps...) {
		if c = strings.TrimSpace(c); c != "" {
			s.Caps = append(s.Caps, c)
		}
	}

	s.Quiet = fl.Quiet || f.Output.Quiet
	s.Debug = fl.Debug || f.Output.Debug
	s.Junit = First(fl.Junit, f.Output.JUnit)
	s.JSON = First(fl.JSON, f.Output.JSON)
	s.ReportDir = outDir(fl, "report-dir", fl.ReportDir, f.Output.ReportDir, f.Output.NoReport, DefaultReportDir)
	noSamples := f.Output.NoSamples == nil || *f.Output.NoSamples // recording samples is opt-in
	s.SamplesDir = outDir(fl, "samples-dir", fl.SamplesDir, f.Output.SamplesDir, noSamples, DefaultSamplesDir)

	s.MountTest = fl.MountTest || getenv("TS_MOUNT_TEST") == "1" || f.MountTest.Enabled
	s.MountNode = First(fl.MountNode, getenv("TS_MOUNT_NODE"), f.MountTest.Node)
	s.MountFS = First(getenv("TS_MOUNT_FS"), f.MountTest.Filesystem, s.Filesystem)

	s.COS = f.COS
	s.COS.Enabled = fl.COSTest || getenv("TS_COS_TEST") == "1" || f.COS.Enabled
	s.COS.AccessKey = First(getenv("TS_COS_ACCESS_KEY"), f.COS.AccessKey)
	s.COS.SecretKey = First(getenv("TS_COS_SECRET_KEY"), f.COS.SecretKey)
	s.COS.Mode = First(f.COS.Mode, DefaultCOSMode)
	return s, nil
}

// outDir resolves an output directory. A flag the user typed wins even when empty (empty = off);
// otherwise the file value, then the default, unless the file switches the output off.
func outDir(fl Flags, name, flagVal, fileVal string, off bool, def string) string {
	if fl.Set[name] {
		return flagVal
	}
	if off {
		return ""
	}
	return First(fileVal, def)
}
