package cases

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

// req is one REST call. path is relative to the manifest base_path. badAuth sends a wrong password (401 scenarios).
type req struct {
	method  string
	path    string
	body    any
	badAuth bool
}

// mkReq builds a request from the run state; it may return runner.Skipf when a prerequisite is missing.
type mkReq func(e *runner.Env) (req, error)

func fixed(r req) mkReq { return func(*runner.Env) (req, error) { return r, nil } }

// bad turns a request builder into the same request with a wrong password.
func bad(mk mkReq) mkReq {
	return func(e *runner.Env) (req, error) {
		r, err := mk(e)
		r.badAuth = true
		return r, err
	}
}

// send performs one call.
func send(ctx context.Context, e *runner.Env, r req) (int, []byte, error) {
	c := e.Client
	if r.badAuth {
		e.Logf("using a wrong password on purpose")
		c = c.WithPassword("csits-wrong-" + e.RunID)
	}
	return c.Do(ctx, r.method, r.path, r.body)
}

// verify saves the response as a recorded GUI response (once) and checks it against the named manifest scenario.
// Failures name the endpoint, the scenario and the CSI functions that depend on it.
func verify(e *runner.Env, endpointID, scenario string, code int, body []byte) error {
	ep := e.Manifest.Find(endpointID)
	if ep == nil {
		return fmt.Errorf("endpoint %q not in manifest", endpointID)
	}
	sc := ep.Scenario(scenario)
	if sc == nil {
		return fmt.Errorf("scenario %q not in manifest for %s", scenario, endpointID)
	}
	e.Logf("scenario %q: expect HTTP %d (kind %s)", sc.Name, sc.HTTP, sc.Kind)
	name := endpointID + "." + scenario
	if sc.File != "" {
		name = strings.TrimSuffix(sc.File, fmt.Sprintf(".%d.json", sc.HTTP))
	}
	e.SaveResponse(name, code, body)
	e.Logf("checking the response of %s against the fields CSI uses", endpointID)
	var fails []string
	if e.Manifest.APIVersion == "v3" {
		fails = check.ScenarioV3(ep, sc, code, body)
	} else {
		fails = check.Scenario(ep, sc, code, body)
	}
	if len(fails) == 0 {
		e.Logf("all checks passed")
		return nil
	}
	used := strings.Join(ep.CSIFunctions, ", ")
	for i, f := range fails {
		fails[i] = fmt.Sprintf("%s %s %s [CSI: %s]: %s", ep.Method, ep.Path, sc.Name, used, f)
		e.Logf("check failed: %s", fails[i])
	}
	return fmt.Errorf("%s", strings.Join(fails, "\n"))
}

// step sends r and verifies the response. The body is returned even when verification fails.
func step(ctx context.Context, e *runner.Env, endpointID, scenario string, r req) ([]byte, error) {
	code, body, err := send(ctx, e, r)
	if err != nil {
		return nil, err
	}
	return body, verify(e, endpointID, scenario, code, body)
}

// asyncStep sends r, verifies the accept response, waits for the job and verifies the job response.
func asyncStep(ctx context.Context, e *runner.Env, endpointID, acceptScenario, jobScenario string, r req) ([]byte, error) {
	body, err := step(ctx, e, endpointID, acceptScenario, r)
	if err != nil {
		return nil, err
	}
	id, err := gui.JobID(body)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", r.method, r.path, err)
	}
	e.State["lastJob"] = id
	e.Logf("waiting for job %s", id)
	code, jb, err := e.Client.WaitJob(ctx, id)
	if err != nil {
		return nil, err
	}
	return jb, verify(e, endpointID, jobScenario, code, jb)
}

// opStep is asyncStep for the Scale REST API v3: send r, wait until the returned operation is done
// (most calls are done at once), then verify the final response against the scenario. A failed
// operation is HTTP 200 with the cause in error, so the scenario says which failure is expected.
func opStep(ctx context.Context, e *runner.Env, endpointID, scenario string, r req) ([]byte, error) {
	code, body, err := send(ctx, e, r)
	if err != nil {
		return nil, err
	}
	if !r.badAuth {
		if code, body, err = e.Client.WaitOperation(ctx, code, body); err != nil {
			return nil, err
		}
	}
	return body, verify(e, endpointID, scenario, code, body)
}

// rawOp sends one v3 call and waits for its operation without checking the response against the manifest.
// It is used for set-up and clean-up steps that are not themselves a contract under test.
func rawOp(ctx context.Context, e *runner.Env, method, path string, body any) (int, []byte, error) {
	code, b, err := e.Client.Do(ctx, method, path, body)
	if err != nil {
		return code, b, err
	}
	return e.Client.WaitOperation(ctx, code, b)
}

// val returns the first value at path in a JSON body.
func val(body []byte, path string) (any, bool) {
	root, err := check.Decode(body)
	if err != nil {
		return nil, false
	}
	v, st := check.Resolve(root, path)
	if st != check.Found || len(v) == 0 {
		return nil, false
	}
	return v[0], true
}

func str(e *runner.Env, key string) string {
	s, _ := e.State[key].(string)
	return s
}

// need returns a state value or skips the case when an earlier case did not produce it.
func need(e *runner.Env, key string) (string, error) {
	if s := str(e, key); s != "" {
		return s, nil
	}
	return "", runner.Skipf("needs %q from an earlier case, which did not produce it", key)
}

func nosuch(e *runner.Env) string { return "csits-nosuch-" + e.RunID }

func fsBase(e *runner.Env) string { return "/filesystems/" + url.PathEscape(e.FS) }

func fsetPath(e *runner.Env, fset string) string {
	return fsBase(e) + "/filesets/" + url.PathEscape(fset)
}

// enc encodes "/" as %2F, the way the driver does for directory, symlink and copy paths.
func enc(p string) string { return strings.ReplaceAll(p, "/", "%2F") }

// c builds a case.
func c(id string, run func(ctx context.Context, e *runner.Env) error) runner.Case {
	return runner.Case{ID: id, Run: run}
}

// simple is a case that is one call against one scenario: id = endpoint.scenario.
func simple(endpointID, scenario string, mk mkReq) runner.Case {
	return c(endpointID+"."+scenario, func(ctx context.Context, e *runner.Env) error {
		r, err := mk(e)
		if err != nil {
			return err
		}
		_, err = step(ctx, e, endpointID, scenario, r)
		return err
	})
}

// capture is simple plus a hook that records values from a good response in Env.State.
func capture(endpointID, scenario string, mk mkReq, after func(e *runner.Env, body []byte)) runner.Case {
	return c(endpointID+"."+scenario, func(ctx context.Context, e *runner.Env) error {
		r, err := mk(e)
		if err != nil {
			return err
		}
		body, err := step(ctx, e, endpointID, scenario, r)
		if err == nil && after != nil {
			after(e, body)
		}
		return err
	})
}

// asyncCase is one async call: id = endpoint.acceptScenario, verified together with its job scenario.
func asyncCase(endpointID, acceptScenario, jobScenario string, mk mkReq) runner.Case {
	return c(endpointID+"."+acceptScenario, func(ctx context.Context, e *runner.Env) error {
		r, err := mk(e)
		if err != nil {
			return err
		}
		_, err = asyncStep(ctx, e, endpointID, acceptScenario, jobScenario, r)
		return err
	})
}
