// Package config reads the user's input file (env.json). The file lists every setting; a key whose
// value is empty is ignored and the default applies. The same settings can also be given by
// environment variable or flag; precedence is flag > environment variable > file > default.
package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// MountTest controls the opt-in filesystem.mount / filesystem.unmount cases.
type MountTest struct {
	Enabled    bool   `json:"enabled"`    // false (default) = both cases are skipped
	Node       string `json:"node"`       // node (as the GUI names it, e.g. adminNodeName) to mount/unmount on
	Filesystem string `json:"filesystem"` // filesystem to mount/unmount; empty = the filesystem under test
}

// COS controls the opt-in AFM-to-cloud-object-storage cases (fileset.create_cos, bucket_keys.*, afm_mapping.*).
// They create a cache fileset against a real S3 endpoint and remove it again at the end.
type COS struct {
	Enabled     bool   `json:"enabled"`      // false (default) = the cases are skipped
	Endpoint    string `json:"endpoint"`     // S3 endpoint URL, e.g. https://s3.example.com:443
	Bucket      string `json:"bucket"`       // existing bucket
	AccessKey   string `json:"access_key"`   // or TS_COS_ACCESS_KEY
	SecretKey   string `json:"secret_key"`   // or TS_COS_SECRET_KEY
	GatewayNode string `json:"gateway_node"` // AFM gateway node for the export map; empty = first gateway node the GUI reports
	Mode        string `json:"mode"`         // AFM mode of the cache fileset; empty = ro
}

// Output controls logging and what is written at the end of the run.
type Output struct {
	Quiet           bool   `json:"quiet"`            // true = do not log each REST request/response and check step
	Debug           bool   `json:"debug"`            // true = also dump the raw HTTP exchange (credentials masked)
	ReportDir       string `json:"report_dir"`       // empty = reports
	NoReport        bool   `json:"no_report"`        // true = write no timestamped report
	ResponsesDir    string `json:"responses_dir"`    // where recorded GUI responses go when recording is on; empty = testdata/<api>-apis/responses
	RecordResponses *bool  `json:"record_responses"` // default false (absent or null) = do not record GUI responses; true = record them
	JUnit           string `json:"junit"`            // empty = no JUnit file
	JSON            string `json:"json"`             // empty = no short JSON summary file
}

// GUI is how to reach the Storage Scale GUI.
type GUI struct {
	URL                string `json:"url"`
	User               string `json:"user"`
	Password           string `json:"password"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
}

// File is the whole env.json.
type File struct {
	GUI         GUI       `json:"gui"`
	Scale       GUI       `json:"scale"` // Scale REST API v3 (--api scale): same fields as gui
	API         string    `json:"api"`   // gui (GUI REST API v2) or scale (Scale REST API v3); empty = gui
	Filesystem  string    `json:"filesystem"`
	NodeClass   string    `json:"nodeclass"`    // empty = gatewayNodes
	Manifest    string    `json:"manifest"`     // empty = manifest/<api>-apis.yaml
	Filter      string    `json:"filter"`       // regexp; empty = run every case
	CaseTimeout string    `json:"case_timeout"` // e.g. 5m; empty = 5m
	Caps        []string  `json:"caps"`
	Output      Output    `json:"output"`
	MountTest   MountTest `json:"mount_test"`
	COS         COS       `json:"cos"`
}

// Load reads path. A missing file is an error; the caller decides whether a path is required.
// Unknown keys are rejected so a typo does not silently disable a setting.
func Load(path string) (*File, error) {
	f, err := os.Open(path) //nolint:gosec // path comes from a CLI flag
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var c File
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

// LooseMode reports whether the file is readable by group or others; it holds a password.
func LooseMode(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().Perm()&0o077 != 0
}

// First returns the first non-empty value.
func First(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
