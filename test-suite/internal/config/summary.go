package config

import (
	"fmt"
	"io"
	"strings"
)

// WriteSummary prints every setting the run will use and where each value came from (flag, env, file or
// default), so the user can check them before anything is sent to the REST API. Secrets are never printed:
// a password or key shows only as "set" or "not set".
func (s Settings) WriteSummary(w io.Writer, configFile string) {
	if configFile == "" {
		configFile = "none"
	}
	fmt.Fprintf(w, "Settings for this run (input file: %s)\n", configFile)
	row := func(key, name, val string) {
		if val == "" {
			val = "-"
		}
		fmt.Fprintf(w, "  %-18s %-48s [%s]\n", name, val, s.Source[key])
	}
	secret := func(v string) string {
		if v == "" {
			return "not set"
		}
		return "set (hidden)"
	}
	onoff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	off := func(v string) string {
		if v == "" {
			return "off"
		}
		return v
	}

	row("api", "api", s.API)
	row("url", "url", s.URL)
	row("user", "user", s.User)
	row("password", "password", secret(s.Password))
	row("insecure_skip_verify", "insecure tls", onoff(s.Insecure))
	row("filesystem", "filesystem", s.Filesystem)
	row("nodeclass", "nodeclass", s.NodeClass)
	row("manifest", "manifest", s.Manifest)
	row("filter", "filter", s.Filter)
	row("case_timeout", "case timeout", s.CaseTimeout.String())
	row("caps", "caps", strings.Join(s.Caps, ","))
	row("quiet", "quiet", onoff(s.Quiet))
	row("debug", "debug", onoff(s.Debug))
	row("report_dir", "report dir", off(s.ReportDir))
	row("responses_dir", "responses dir", off(s.ResponsesDir))
	row("junit", "junit file", off(s.Junit))
	row("json", "json file", off(s.JSON))
	row("mount_test", "mount test", onoff(s.MountTest))
	if s.MountTest {
		row("mount_node", "mount node", s.MountNode)
		row("mount_filesystem", "mount filesystem", s.MountFS)
	}
	row("cos", "cos test", onoff(s.COS.Enabled))
	if s.COS.Enabled {
		fmt.Fprintf(w, "  %-18s %s, bucket %s, gateway %s, access key %s, secret key %s\n", "cos details",
			s.COS.Endpoint, s.COS.Bucket, s.COS.GatewayNode, secret(s.COS.AccessKey), secret(s.COS.SecretKey))
		row("cos_mode", "cos mode", s.COS.Mode)
	}
	fmt.Fprintln(w)
}
