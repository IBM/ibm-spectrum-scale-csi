// Command csi-api-suite runs the CSI REST API compatibility cases against a live Storage Scale REST API:
// the GUI REST API v2 (--api gui, the default) or the Scale REST API v3 (--api scale). One runner serves
// both; each API has its own manifest (manifest/<api>-apis.yaml) and cases.
//
// Settings come from an input file (env.json, see env.example.json), environment variables
// (TS_URL, TS_USER, TS_PASSWORD, TS_FS, ...) or flags; precedence is flag > environment > file.
// Credentials are never taken from flags, so they do not show up in process listings.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/cases"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/config"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/manifest"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		apiArg       = flag.String("api", "", "REST API under test: gui (GUI REST API v2) or scale (Scale REST API v3) (TS_API, or \"api\" in the input file; default gui)")
		cfgPath      = flag.String("config", "", "input file with GUI url/user/password, filesystem and test options (default: TS_CONFIG, else ./env.json if it exists)")
		fs           = flag.String("filesystem", "", "filesystem under test (TS_FS, or \"filesystem\" in the input file)")
		mountTest    = flag.Bool("mount-test", false, "also run filesystem.mount/unmount (TS_MOUNT_TEST=1, or mount_test.enabled in the input file); needs --mount-node")
		cosTest      = flag.Bool("cos-test", false, "also run the AFM/COS cases (TS_COS_TEST=1, or cos.enabled in the input file); needs the cos section of the input file")
		mountNode    = flag.String("mount-node", "", "node to mount/unmount the filesystem on (TS_MOUNT_NODE, or mount_test.node in the input file)")
		manifestArg  = flag.String("manifest", "", "path to the manifest (default manifest/<api>-apis.yaml)")
		insecure     = flag.Bool("insecure-skip-verify", false, "skip TLS certificate verification (or gui.insecure_skip_verify in the input file)")
		filter       = flag.String("filter", "", "regexp; only run cases whose id matches")
		nodeClass    = flag.String("nodeclass", "", "node class used by the nodeclass.get case (TS_NODECLASS, or \"nodeclass\" in the input file; default gatewayNodes)")
		caps         = flag.String("caps", "", "comma-separated capabilities to enable (none currently in use)")
		timeout      = flag.String("case-timeout", "", "per-case time limit, e.g. 5m (default 5m)")
		junit        = flag.String("junit", "", "write a JUnit XML report to this file")
		jsonOut      = flag.String("json", "", "write a JSON report to this file")
		reportDir    = flag.String("report-dir", "", "write csi-api-suite-<timestamp>.json and .html here at the end of the run, with every GUI response (default reports; --report-dir \"\" = off)")
		responsesDir = flag.String("responses-dir", "", "save each real GUI response here, once per case, never overwriting (default testdata/<api>-apis/responses; --responses-dir \"\" = off)")
		quiet        = flag.Bool("quiet", false, "do not log each REST request/response and check step")
		debug        = flag.Bool("debug", false, "also dump the raw HTTP request and response (headers, full bodies); credentials are masked")
		confirm      = flag.Bool("confirm", false, "after the settings list, ask \"proceed? [y/N]\" and stop unless the answer is y (needs a terminal)")
		listCases    = flag.Bool("list-cases", false, "list case ids and exit (no GUI needed)")
		cleanup      = flag.Bool("cleanup-stale", false, "delete leftover csits-* filesets and exit")
	)
	flag.Parse()

	if *listCases {
		api, err := config.ParseAPI(config.First(*apiArg, os.Getenv("TS_API")))
		if err != nil {
			return usage("%v", err)
		}
		all, err := cases.ForAPI(api)
		if err != nil {
			return usage("%v", err)
		}
		manifestPath := *manifestArg
		if manifestPath == "" {
			manifestPath = fmt.Sprintf("manifest/%s-apis.yaml", api)
			if _, err := os.Stat(manifestPath); err != nil {
				if _, err2 := os.Stat(filepath.Join("test-suite", manifestPath)); err2 == nil {
					manifestPath = filepath.Join("test-suite", manifestPath)
				}
			}
		}
		var m *manifest.Manifest
		if _, err := os.Stat(manifestPath); err == nil {
			m, _ = manifest.Load(manifestPath)
		}
		re, err := compile(*filter)
		if err != nil {
			return usage("bad --filter: %v", err)
		}
		for _, c := range all {
			if m != nil && !m.HasCase(c.ID) {
				continue
			}
			matched := re == nil || re.MatchString(c.ID)
			if !matched && m != nil {
				if ep := m.FindEndpointForCase(c.ID); ep != nil {
					matched = re.MatchString(ep.API)
				}
				if !matched {
					if api := m.FindAPIForCase(c.ID); api != nil {
						matched = re.MatchString(api.ID) || re.MatchString(api.V2ID)
					}
				}
			}
			if matched {
				fmt.Println(c.ID)
			}
		}
		return 0
	}

	var cfg config.File
	path := config.First(*cfgPath, os.Getenv("TS_CONFIG"))
	if path == "" {
		if _, err := os.Stat("env.json"); err == nil {
			path = "env.json"
		}
	}
	if path != "" {
		c, err := config.Load(path)
		if err != nil {
			return usage("input file: %v", err)
		}
		cfg = *c
		if config.LooseMode(path) {
			fmt.Fprintf(os.Stderr, "warning: %s holds a password and is readable by other users; run chmod 600 %s\n", path, path)
		}
	}
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
	st, err := config.Resolve(cfg, config.Flags{
		API: *apiArg, Filesystem: *fs, Manifest: *manifestArg, Filter: *filter, NodeClass: *nodeClass, Caps: *caps,
		CaseTimeout: *timeout, Junit: *junit, JSON: *jsonOut, ReportDir: *reportDir, ResponsesDir: *responsesDir,
		MountNode: *mountNode, Insecure: *insecure, Quiet: *quiet, Debug: *debug, MountTest: *mountTest, COSTest: *cosTest,
		Set: set,
	}, os.Getenv)
	if err != nil {
		return usage("%v", err)
	}
	re, err := compile(st.Filter)
	if err != nil {
		return usage("bad filter: %v", err)
	}
	url, user, pass := st.URL, st.User, st.Password
	*fs = st.Filesystem
	st.WriteSummary(os.Stdout, path)

	all, err := cases.ForAPI(st.API)
	if err != nil {
		return usage("%v", err)
	}
	m, err := manifest.Load(st.Manifest)
	if err != nil {
		return usage("%v", err)
	}

	if *confirm {
		if !interactive(os.Stdin) {
			return usage("--confirm needs a terminal on stdin; drop it for unattended runs")
		}
		if !askProceed(os.Stdin, os.Stdout) {
			fmt.Fprintln(os.Stderr, "stopped: settings not confirmed, nothing was sent")
			return 1
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client := gui.New(url, user, pass, st.Insecure)
	client.BasePath = m.BasePath
	if !st.Quiet || st.Debug {
		client.Log = os.Stdout
		client.Debug = st.Debug
		fmt.Printf("%s API %s%s as user %s, filesystem %s\n", st.API, url, m.BasePath, user, *fs)
	}

	if *cleanup {
		clean := cases.CleanupStale
		if st.API == config.APIScale {
			clean = cases.CleanupStaleV3
		}
		if err := clean(ctx, client, *fs, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "cleanup-stale:", err)
			return 1
		}
		return 0
	}

	capSet := map[string]bool{}
	for _, c := range st.Caps {
		capSet[c] = true
	}

	env := &runner.Env{
		Client: client, Manifest: m, FS: *fs, NodeClass: st.NodeClass,
		MountTest: st.MountTest, MountNode: st.MountNode, MountFS: st.MountFS,
		COS: runner.COS{
			Enabled: st.COS.Enabled, Endpoint: st.COS.Endpoint, Bucket: st.COS.Bucket, AccessKey: st.COS.AccessKey,
			SecretKey: st.COS.SecretKey, GatewayNode: st.COS.GatewayNode, Mode: st.COS.Mode,
		},
		RunID:        time.Now().UTC().Format("20060102t150405"),
		ResponsesDir: st.ResponsesDir,
	}
	started := time.Now().UTC()
	results := runner.Run(ctx, env, all, runner.Options{
		Filter: re, Caps: capSet, CaseTimeout: st.CaseTimeout, Out: os.Stdout,
	})
	runner.PrintSummary(os.Stdout, results)

	rc := 0
	if runner.Count(results, runner.Fail) > 0 {
		rc = 1
	}
	if st.Junit != "" {
		if err := runner.WriteJUnit(st.Junit, results); err != nil {
			fmt.Fprintln(os.Stderr, "junit:", err)
			rc = 1
		}
	}
	if st.JSON != "" {
		if err := runner.WriteJSON(st.JSON, results); err != nil {
			fmt.Fprintln(os.Stderr, "json:", err)
			rc = 1
		}
	}
	if st.ReportDir != "" {
		meta := runner.Meta{
			RunID: env.RunID, Started: started.Format(time.RFC3339), GUI: url, User: user, Filesystem: *fs,
		}
		if v, ok := env.State["serverVersion"].(string); ok {
			meta.GUIVersion = v
		}
		jp, hp, err := runner.WriteReports(st.ReportDir, meta, results)
		if err != nil {
			fmt.Fprintln(os.Stderr, "report:", err)
			rc = 1
		} else {
			fmt.Printf("reports written:\n  %s\n  %s\n", jp, hp)
		}
	}
	if ctx.Err() != nil {
		fmt.Fprintln(os.Stderr, "interrupted")
		rc = 1
	}
	return rc
}

// interactive reports whether f is a terminal, so a prompt can be answered.
func interactive(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// askProceed asks once and returns true only for an explicit y or yes. Anything else, including EOF, is no.
func askProceed(in io.Reader, out io.Writer) bool {
	fmt.Fprint(out, "Proceed with these settings? [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

func compile(expr string) (*regexp.Regexp, error) {
	if expr == "" {
		return nil, nil
	}
	return regexp.Compile(expr)
}

func usage(format string, args ...any) int {
	fmt.Fprintf(os.Stderr, "csi-api-suite: "+format+"\n", args...)
	return 2
}
