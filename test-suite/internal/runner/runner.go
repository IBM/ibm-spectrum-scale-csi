// Package runner executes test cases against a live GUI and collects their results.
//
// Cases run sequentially in registration order, so a case may leave values in Env.State for later ones.
package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/manifest"
)

// COS is the user's object-storage test target (see config.COS).
type COS struct {
	Enabled                                                   bool
	Endpoint, Bucket, AccessKey, SecretKey, GatewayNode, Mode string
}

// Env is everything a case needs. It is shared by all cases of one run.
type Env struct {
	Client    *gui.Client
	Manifest  *manifest.Manifest
	FS        string // filesystem under test (--filesystem)
	NodeClass string // node class for the nodeclass.get cases (--nodeclass); empty = those cases skip
	MountTest bool   // run filesystem.mount/unmount (opt-in; default off)
	MountNode string // node the mount/unmount cases act on
	MountFS   string // filesystem the mount/unmount cases act on
	COS       COS    // opt-in AFM/COS cases; zero value = off
	RunID     string // unique per run; used to name objects the suite creates (csits-<RunID>-...)
	State     map[string]any
	cur       []gui.Exchange // exchanges of the case that is running
	Out       io.Writer      // live log; set by Run from Options.Out (may be nil)

	ResponsesDir string // when set, a real GUI response is saved here as <name>.<http>.json the first time only
}

// SaveResponse stores one real GUI response body as <ResponsesDir>/<name>.<code>.json, once.
// An existing file is the recorded baseline and is never overwritten, so later runs (for example
// against a newer GUI) do not change it. Secrets are masked. A write error is logged, never fails the case.
func (e *Env) SaveResponse(name string, code int, body []byte) {
	if e.ResponsesDir == "" {
		return
	}
	path := filepath.Join(e.ResponsesDir, fmt.Sprintf("%s.%d.json", name, code))
	if err := os.MkdirAll(e.ResponsesDir, 0o755); err != nil { //nolint:gosec // recorded response files are not secret
		e.Logf("could not save response %s: %v", path, err)
		return
	}
	// O_EXCL: create only if absent, atomically.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // recorded response files are not secret
	if errors.Is(err, os.ErrExist) {
		e.Logf("recorded response %s already exists, kept as is", path)
		return
	}
	if err == nil {
		_, err = f.Write(gui.MaskSecrets(body))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		e.Logf("could not save response %s: %v", path, err)
		return
	}
	e.Logf("saved new response %s", path)
}

// Logf writes one indented step line to the live log, if enabled.
func (e *Env) Logf(format string, args ...any) {
	if e.Out != nil {
		fmt.Fprintf(e.Out, "  "+format+"\n", args...)
	}
}

// Case is one test. Run returns nil to pass, Skip(...) to skip, any other error to fail.
type Case struct {
	ID       string
	Requires []string // capabilities that must be enabled (see Options.Caps); otherwise the case is skipped
	Run      func(ctx context.Context, e *Env) error
}

// Status is the outcome of one case.
type Status string

const (
	Pass Status = "PASS"
	Fail Status = "FAIL"
	Skip Status = "SKIP"
)

// Result is the outcome of one case.
type Result struct {
	ID      string  `json:"id"`
	Status  Status  `json:"status"`
	Message string  `json:"message,omitempty"`
	Seconds float64 `json:"seconds"`

	Started   string         `json:"started,omitempty"`
	Exchanges []gui.Exchange `json:"exchanges,omitempty"` // every GUI call the case made, with the full response
}

type skipError struct{ reason string }

func (s skipError) Error() string { return s.reason }

// Skipf makes a case report SKIP instead of PASS or FAIL.
func Skipf(format string, args ...any) error {
	return skipError{reason: fmt.Sprintf(format, args...)}
}

// Options controls one Run.
type Options struct {
	Filter      *regexp.Regexp  // only cases whose ID matches; nil = all
	Caps        map[string]bool // enabled capabilities, matched against Case.Requires
	CaseTimeout time.Duration   // per-case limit; 0 = none
	Out         io.Writer       // live progress; nil = silent
}

// Run executes the selected cases in order and returns one Result per executed case.
// It stops early only when ctx is cancelled; remaining cases are then not reported.
func Run(ctx context.Context, e *Env, cases []Case, opts Options) []Result {
	if e.State == nil {
		e.State = map[string]any{}
	}
	e.Out = opts.Out
	if e.Client != nil {
		e.Client.Record = func(x gui.Exchange) { e.cur = append(e.cur, x) }
	}
	var results []Result
	for _, c := range cases {
		if ctx.Err() != nil {
			break
		}
		if opts.Filter != nil && !opts.Filter.MatchString(c.ID) {
			continue
		}
		if opts.Out != nil {
			fmt.Fprintf(opts.Out, "=== RUN   %s\n", c.ID)
		}
		r := runOne(ctx, e, c, opts)
		results = append(results, r)
		if opts.Out != nil {
			printResult(opts.Out, r)
		}
	}
	return results
}

func runOne(ctx context.Context, e *Env, c Case, opts Options) (r Result) {
	r.ID = c.ID
	for _, need := range c.Requires {
		if !opts.Caps[need] {
			r.Status, r.Message = Skip, "requires "+need
			return r
		}
	}

	start := time.Now()
	r.Started = start.UTC().Format(time.RFC3339)
	e.cur = nil
	defer func() {
		r.Exchanges = e.cur
		r.Seconds = time.Since(start).Seconds()
		if p := recover(); p != nil {
			r.Status, r.Message = Fail, fmt.Sprintf("panic: %v", p)
		}
	}()

	cctx := ctx
	if opts.CaseTimeout > 0 {
		var cancel context.CancelFunc
		cctx, cancel = context.WithTimeout(ctx, opts.CaseTimeout)
		defer cancel()
	}

	var skip skipError
	switch err := c.Run(cctx, e); {
	case err == nil:
		r.Status = Pass
	case errors.As(err, &skip):
		r.Status, r.Message = Skip, skip.reason
	default:
		r.Status, r.Message = Fail, err.Error()
	}
	return r
}

// Count returns the number of results with the given status.
func Count(results []Result, s Status) int {
	n := 0
	for _, r := range results {
		if r.Status == s {
			n++
		}
	}
	return n
}
