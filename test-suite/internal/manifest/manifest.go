// Package manifest loads manifest/gui-apis.yaml, the contract the suite checks the GUI against.
package manifest

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Field is one entry of response_fields / job_response_fields.
type Field struct {
	Path     string `yaml:"path"`
	Type     string `yaml:"type"`
	Required bool   `yaml:"required"`
	Pattern  string `yaml:"pattern"`
}

// ReqField is one entry of request_fields. V2 names the GUI v2 field it replaces (scale manifest only).
type ReqField struct {
	Name     string `yaml:"name"`
	V2       string `yaml:"v2"`
	Type     string `yaml:"type"`
	Required bool   `yaml:"required"`
	Note     string `yaml:"note"`
}

// Param is one request parameter of a GUI v2 API and where it goes in the Scale v3 API.
// Status: ok (works as is), changed (works, different name/type/behaviour), gap (v3 cannot do it),
// untested (not verified yet).
type Param struct {
	V2     string `yaml:"v2"`
	V3     string `yaml:"v3"`
	Call   string `yaml:"call"`
	Status string `yaml:"status"`
	Note   string `yaml:"note"`
}

// API ties one GUI v2 API (api-N) to the Scale v3 calls (scaleapi-N.M) needed to replace it.
type API struct {
	ID           string   `yaml:"id"`
	V2ID         string   `yaml:"v2_id"`
	CSIFunctions []string `yaml:"csi_functions"`
	Calls        []string `yaml:"calls"`
	Params       []Param  `yaml:"params"`
	Notes        []string `yaml:"notes"`
}

var paramStatus = map[string]bool{"ok": true, "changed": true, "gap": true, "untested": true}

// Scenario is one distinct response an endpoint can produce; it is one test case.
type Scenario struct {
	Name     string         `yaml:"name"`
	HTTP     int            `yaml:"http"`
	Kind     string         `yaml:"kind"`
	Trigger  string         `yaml:"trigger"`
	Response string         `yaml:"response"`
	File     string         `yaml:"file"` // recorded response file name when it differs from <id>.<name>.<http>.json
	Match    string         `yaml:"match"`
	Where    string         `yaml:"where"`
	Expect   map[string]any `yaml:"expect"`
}

// Endpoint is one REST call the CSI driver (or the suite) makes.
type Endpoint struct {
	ID                string     `yaml:"id"`
	API               string     `yaml:"api"`   // scale manifest: the api-N this call belongs to
	Title             string     `yaml:"title"` // scale manifest: what the call is for
	Method            string     `yaml:"method"`
	CSIFunctions      []string   `yaml:"csi_functions"`
	Path              string     `yaml:"path"`
	Async             bool       `yaml:"async"`
	SuiteOnly         bool       `yaml:"suite_only"`
	RequestFields     []ReqField `yaml:"request_fields"`
	ResponseFields    []Field    `yaml:"response_fields"`
	JobResponseFields []Field    `yaml:"job_response_fields"`
	Scenarios         []Scenario `yaml:"scenarios"`
	Requires          []string   `yaml:"requires"`
}

// Manifest is the whole file.
type Manifest struct {
	Version    int        `yaml:"version"`
	APIVersion string     `yaml:"api_version"` // v2 for the GUI REST API, v3 for the Scale REST API
	BasePath   string     `yaml:"base_path"`   // URL prefix of every endpoint path, e.g. /scalemgmt/v2
	APIs       []API      `yaml:"apis"`        // scale manifest: api-N -> scaleapi-N.M mapping
	Endpoints  []Endpoint `yaml:"endpoints"`
}

var knownTypes = map[string]bool{
	"string": true, "integer": true, "number": true, "uint64": true,
	"boolean": true, "array": true, "object": true,
}

// Load reads and validates the manifest.
func Load(path string) (*Manifest, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from a CLI flag
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &m, nil
}

func (m *Manifest) validate() error {
	if m.BasePath == "" || m.BasePath[0] != '/' {
		return fmt.Errorf("base_path must be set and start with /, got %q", m.BasePath)
	}
	ids := map[string]bool{}
	for i := range m.Endpoints {
		e := &m.Endpoints[i]
		if e.ID == "" {
			return fmt.Errorf("endpoint #%d has no id", i)
		}
		if ids[e.ID] {
			return fmt.Errorf("duplicate endpoint id %q", e.ID)
		}
		ids[e.ID] = true
		for _, f := range append(append([]Field{}, e.ResponseFields...), e.JobResponseFields...) {
			if !knownTypes[f.Type] {
				return fmt.Errorf("%s: field %q has unknown type %q", e.ID, f.Path, f.Type)
			}
			if f.Pattern != "" {
				if _, err := regexp.Compile(f.Pattern); err != nil {
					return fmt.Errorf("%s: field %q: bad pattern: %w", e.ID, f.Path, err)
				}
			}
		}
		names := map[string]bool{}
		for _, s := range e.Scenarios {
			if s.Name == "" || s.HTTP == 0 {
				return fmt.Errorf("%s: scenario %q needs name and http", e.ID, s.Name)
			}
			if names[s.Name] {
				return fmt.Errorf("%s: duplicate scenario %q", e.ID, s.Name)
			}
			names[s.Name] = true
		}
	}
	return m.validateAPIs(ids)
}

// validateAPIs checks the api-N mapping against the endpoint ids.
func (m *Manifest) validateAPIs(ids map[string]bool) error {
	seen := map[string]bool{}
	for _, a := range m.APIs {
		if a.ID == "" || seen[a.ID] {
			return fmt.Errorf("api %q: empty or duplicate id", a.ID)
		}
		seen[a.ID] = true
		calls := map[string]bool{}
		for _, c := range a.Calls {
			if !ids[c] {
				return fmt.Errorf("%s: call %q is not an endpoint", a.ID, c)
			}
			calls[c] = true
		}
		for _, p := range a.Params {
			if !paramStatus[p.Status] {
				return fmt.Errorf("%s: param %q has unknown status %q", a.ID, p.V2, p.Status)
			}
			if p.Status != "gap" && !calls[p.Call] {
				return fmt.Errorf("%s: param %q names call %q which is not in calls", a.ID, p.V2, p.Call)
			}
		}
	}
	for _, e := range m.Endpoints {
		if e.API != "" && !seen[e.API] {
			return fmt.Errorf("%s: api %q is not defined under apis", e.ID, e.API)
		}
	}
	return nil
}

// Find returns the endpoint with the given id.
func (m *Manifest) Find(id string) *Endpoint {
	for i := range m.Endpoints {
		if m.Endpoints[i].ID == id {
			return &m.Endpoints[i]
		}
	}
	return nil
}

// HasCase reports whether the case belongs to an endpoint in the manifest.
func (m *Manifest) HasCase(caseID string) bool {
	if m == nil {
		return true
	}
	for i := range m.Endpoints {
		epID := m.Endpoints[i].ID
		if strings.HasPrefix(caseID, epID+".") || caseID == epID {
			return true
		}
	}
	if strings.HasPrefix(caseID, "scaleapi-function.") {
		return true // a connector function with no v3 call: reported FAIL (needed) or SKIP (not required)
	}
	if strings.Contains(caseID, "prepare") || strings.HasSuffix(caseID, ".relink") {
		return true // setup helpers, not contract checks
	}
	if strings.Contains(caseID, "cleanup") || strings.Contains(caseID, "teardown") {
		for i := range m.Endpoints {
			if m.Endpoints[i].Method != "GET" {
				return true
			}
		}
	}
	return false
}

// FindEndpointForCase finds the endpoint in the manifest that owns this case ID.
func (m *Manifest) FindEndpointForCase(caseID string) *Endpoint {
	if m == nil {
		return nil
	}
	for i := range m.Endpoints {
		epID := m.Endpoints[i].ID
		if strings.HasPrefix(caseID, epID+".") || caseID == epID {
			return &m.Endpoints[i]
		}
	}
	return nil
}

// FindAPIForCase returns the API mapping (if any) for a given case ID.
func (m *Manifest) FindAPIForCase(caseID string) *API {
	if m == nil {
		return nil
	}
	ep := m.FindEndpointForCase(caseID)
	if ep == nil || ep.API == "" {
		return nil
	}
	for i := range m.APIs {
		if m.APIs[i].ID == ep.API {
			return &m.APIs[i]
		}
	}
	return nil
}

// Scenario returns the named scenario of the endpoint.
func (e *Endpoint) Scenario(name string) *Scenario {
	for i := range e.Scenarios {
		if e.Scenarios[i].Name == name {
			return &e.Scenarios[i]
		}
	}
	return nil
}
