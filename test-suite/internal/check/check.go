// Package check verifies a GUI response against a manifest scenario.
//
// JSON is decoded with json.Number (never float64) so ids above 2^53 keep full precision.
package check

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/manifest"
)

// State says how a path resolved.
type State int

const (
	Found State = iota
	Missing
	Unsupported // e.g. obj[/a/b] keys; not handled, so the check is skipped
)

// Decode parses a JSON body keeping numbers as json.Number.
func Decode(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

type seg struct {
	name string
	kind int // 0 plain, 1 [n], 2 []
	idx  int
}

var segRe = regexp.MustCompile(`^([A-Za-z0-9_\-]+)(\[(\d*)\])?$`)

func parsePath(p string) ([]seg, bool) {
	var out []seg
	for _, part := range strings.Split(p, ".") {
		m := segRe.FindStringSubmatch(part)
		if m == nil {
			return nil, false
		}
		s := seg{name: m[1]}
		if m[2] != "" {
			if m[3] == "" {
				s.kind = 2
			} else {
				s.kind = 1
				s.idx, _ = strconv.Atoi(m[3])
			}
		}
		out = append(out, s)
	}
	return out, true
}

// Resolve returns every value the path selects. "arr[]" selects all elements, "arr[0]" the first.
func Resolve(root any, path string) ([]any, State) {
	segs, ok := parsePath(path)
	if !ok {
		return nil, Unsupported
	}
	cur := []any{root}
	for _, s := range segs {
		var next []any
		for _, c := range cur {
			m, ok := c.(map[string]any)
			if !ok {
				return nil, Missing
			}
			v, ok := m[s.name]
			if !ok {
				return nil, Missing
			}
			switch s.kind {
			case 0:
				next = append(next, v)
			default:
				arr, ok := v.([]any)
				if !ok {
					return nil, Missing
				}
				if s.kind == 2 {
					next = append(next, arr...)
				} else {
					if s.idx >= len(arr) {
						return nil, Missing
					}
					next = append(next, arr[s.idx])
				}
			}
		}
		cur = next
	}
	return cur, Found
}

// TypeOK reports whether v has the manifest type.
func TypeOK(v any, typ string) bool {
	switch typ {
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "integer", "uint64", "number":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		switch typ {
		case "integer":
			_, err := strconv.ParseInt(n.String(), 10, 64)
			return err == nil
		case "uint64":
			_, err := strconv.ParseUint(n.String(), 10, 64)
			return err == nil
		}
		return true
	}
	return false
}

// Fields checks required presence, type (always when present) and pattern of each field.
func Fields(root any, fields []manifest.Field) []string {
	var fails []string
	for _, f := range fields {
		vals, st := Resolve(root, f.Path)
		switch st {
		case Unsupported:
			continue
		case Missing:
			if f.Required {
				fails = append(fails, fmt.Sprintf("required field %q is missing", f.Path))
			}
			continue
		}
		for _, v := range vals {
			if !TypeOK(v, f.Type) {
				fails = append(fails, fmt.Sprintf("field %q: want %s, got %T (%v)", f.Path, f.Type, v, v))
				continue
			}
			if f.Pattern != "" {
				if s, ok := v.(string); ok && !regexp.MustCompile(f.Pattern).MatchString(s) {
					fails = append(fails, fmt.Sprintf("field %q: %q does not match %s", f.Path, s, f.Pattern))
				}
			}
		}
	}
	return fails
}

var exactWord = regexp.MustCompile(`^(COMPLETED|FAILED|RUNNING|UNKNOWN|Linked|Unlinked)$`)

// Expect enforces the generic statements of a scenario's expect map. Descriptive text is ignored.
func Expect(root any, expect map[string]any) []string {
	var fails []string
	for path, raw := range expect {
		want := strings.TrimSpace(fmt.Sprint(raw))
		vals, st := Resolve(root, path)
		if st == Unsupported {
			continue
		}
		switch {
		case want == "absent":
			if st == Found {
				fails = append(fails, fmt.Sprintf("%q should be absent", path))
			}
		case want == "key present":
			if st != Found {
				fails = append(fails, fmt.Sprintf("%q should be present", path))
			}
		case strings.HasPrefix(want, "empty array"):
			if st != Found || len(vals) != 1 || !isEmptyArray(vals[0]) {
				fails = append(fails, fmt.Sprintf("%q should be an empty array", path))
			}
		case want == "empty string":
			if st != Found || len(vals) != 1 || vals[0] != "" {
				fails = append(fails, fmt.Sprintf("%q should be an empty string", path))
			}
		case want == "integer":
			if st != Found || len(vals) != 1 || !TypeOK(vals[0], "integer") {
				fails = append(fails, fmt.Sprintf("%q should be an integer", path))
			}
		case strings.HasPrefix(want, "integer "):
			n, err := strconv.ParseInt(strings.TrimPrefix(want, "integer "), 10, 64)
			if err != nil {
				continue
			}
			if st != Found || len(vals) != 1 || fmt.Sprint(vals[0]) != strconv.FormatInt(n, 10) || !TypeOK(vals[0], "integer") {
				fails = append(fails, fmt.Sprintf("%q should be integer %d, got %v", path, n, vals))
			}
		case exactWord.MatchString(want):
			if st != Found || len(vals) != 1 || vals[0] != want {
				fails = append(fails, fmt.Sprintf("%q should be %q, got %v", path, want, vals))
			}
		}
	}
	return fails
}

func isEmptyArray(v any) bool {
	a, ok := v.([]any)
	return ok && len(a) == 0
}

// Match checks scenario.match against scenario.where.
func Match(root any, sc *manifest.Scenario) []string {
	if sc.Match == "" {
		return nil
	}
	var text string
	switch sc.Where {
	case "status.message", "":
		vals, st := Resolve(root, "status.message")
		if st != Found || len(vals) != 1 {
			return []string{"status.message is missing"}
		}
		text, _ = vals[0].(string)
	case "message", "error.message", "status", "error.status": // Scale REST API v3: sync/async error message and status
		vals, st := Resolve(root, sc.Where)
		if st != Found || len(vals) != 1 {
			return []string{sc.Where + " is missing"}
		}
		text = fmt.Sprint(vals[0])
	case "job.result.stderr":
		vals, st := Resolve(root, "jobs[0].result.stderr")
		if st != Found || len(vals) != 1 {
			return []string{"jobs[0].result.stderr is missing"}
		}
		arr, _ := vals[0].([]any)
		var parts []string
		for _, a := range arr {
			parts = append(parts, fmt.Sprint(a))
		}
		text = strings.Join(parts, "\n")
	default:
		return []string{fmt.Sprintf("unsupported where %q", sc.Where)}
	}
	if !strings.Contains(text, sc.Match) {
		return []string{fmt.Sprintf("%s %q does not contain %q", sc.Where, text, sc.Match)}
	}
	return nil
}

// IsJob reports whether the scenario describes a GET /jobs/{id} response rather than the call itself.
func IsJob(ep *manifest.Endpoint, sc *manifest.Scenario) bool {
	if strings.Contains(sc.Name, "job") {
		return true
	}
	return ep.Async && sc.HTTP == 200 && sc.Kind != "error" && sc.Kind != "auth"
}

// Scenario checks one response (HTTP code + body) against one scenario of an endpoint.
func Scenario(ep *manifest.Endpoint, sc *manifest.Scenario, code int, body []byte) []string {
	if code != sc.HTTP {
		return []string{fmt.Sprintf("HTTP %d, want %d", code, sc.HTTP)}
	}
	root, err := Decode(body)
	if err != nil {
		return []string{"body is not JSON: " + err.Error()}
	}
	var fails []string
	if sc.Kind != "auth" { // the 401 body has status.code as a STRING
		switch {
		case IsJob(ep, sc):
			fails = append(fails, Fields(root, ep.JobResponseFields)...)
		case sc.Kind == "success" || sc.Kind == "variant":
			fails = append(fails, Fields(root, ep.ResponseFields)...)
		}
		fails = append(fails, Expect(root, sc.Expect)...)
	}
	fails = append(fails, Match(root, sc)...)
	return fails
}

// ExpectExact compares every expect entry with the value at its path, as text: a number, a boolean or
// a string must be equal to what the manifest says. The Scale REST API v3 scenarios use it because
// their expectations are exact values, not the descriptive statements Expect understands.
func ExpectExact(root any, expect map[string]any) []string {
	var fails []string
	for path, want := range expect {
		vals, st := Resolve(root, path)
		if st == Unsupported {
			fails = append(fails, fmt.Sprintf("%q is not a path the suite can read", path))
			continue
		}
		if st != Found || len(vals) != 1 {
			fails = append(fails, fmt.Sprintf("%q is missing, want %v", path, want))
			continue
		}
		if fmt.Sprint(vals[0]) != fmt.Sprint(want) {
			fails = append(fails, fmt.Sprintf("%q is %v, want %v", path, vals[0], want))
		}
	}
	sort.Strings(fails)
	return fails
}

// ScenarioV3 checks one Scale REST API v3 response against one scenario. The HTTP code must match;
// a success or variant body must carry the endpoint's response fields; then the exact expect values
// and the message text are checked. A failed operation is HTTP 200 whose error object holds the cause.
func ScenarioV3(ep *manifest.Endpoint, sc *manifest.Scenario, code int, body []byte) []string {
	if code != sc.HTTP {
		return []string{fmt.Sprintf("HTTP %d, want %d", code, sc.HTTP)}
	}
	root, err := Decode(body)
	if err != nil {
		return []string{"body is not JSON: " + err.Error()}
	}
	var fails []string
	if sc.Kind == "success" || sc.Kind == "variant" {
		fails = append(fails, Fields(root, ep.ResponseFields)...)
	}
	fails = append(fails, ExpectExact(root, sc.Expect)...)
	return append(fails, Match(root, sc)...)
}
