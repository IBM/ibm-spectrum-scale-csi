// Package manifest loads manifest/endpoints.yaml, the contract the suite checks the GUI against.
package manifest

import (
	"fmt"
	"os"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Field is one entry of response_fields / job_response_fields.
type Field struct {
	Path     string `yaml:"path"`
	Type     string `yaml:"type"`
	Required bool   `yaml:"required"`
	Pattern  string `yaml:"pattern"`
}

// Scenario is one distinct response an endpoint can produce; it is one test case.
type Scenario struct {
	Name    string         `yaml:"name"`
	HTTP    int            `yaml:"http"`
	Kind    string         `yaml:"kind"`
	Trigger string         `yaml:"trigger"`
	Sample  string         `yaml:"sample"`
	File    string         `yaml:"file"` // sample file name when it differs from <id>.<name>.<http>.json
	Match   string         `yaml:"match"`
	Where   string         `yaml:"where"`
	Expect  map[string]any `yaml:"expect"`
}

// Endpoint is one REST call the CSI driver (or the suite) makes.
type Endpoint struct {
	ID                string     `yaml:"id"`
	Method            string     `yaml:"method"`
	CSIFunctions      []string   `yaml:"csi_functions"`
	Path              string     `yaml:"path"`
	Async             bool       `yaml:"async"`
	SuiteOnly         bool       `yaml:"suite_only"`
	ResponseFields    []Field    `yaml:"response_fields"`
	JobResponseFields []Field    `yaml:"job_response_fields"`
	Scenarios         []Scenario `yaml:"scenarios"`
	Requires          []string   `yaml:"requires"`
}

// Manifest is the whole file.
type Manifest struct {
	Version   int        `yaml:"version"`
	BasePath  string     `yaml:"base_path"`
	Endpoints []Endpoint `yaml:"endpoints"`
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

// Scenario returns the named scenario of the endpoint.
func (e *Endpoint) Scenario(name string) *Scenario {
	for i := range e.Scenarios {
		if e.Scenarios[i].Name == name {
			return &e.Scenarios[i]
		}
	}
	return nil
}
