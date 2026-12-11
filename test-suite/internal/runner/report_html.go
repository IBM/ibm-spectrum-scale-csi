package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"time"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
)

// Meta describes one run. The password is never part of it.
type Meta struct {
	RunID      string `json:"run_id"`
	Started    string `json:"started"`
	Finished   string `json:"finished"`
	GUI        string `json:"gui"`
	User       string `json:"user"`
	Filesystem string `json:"filesystem"`
	GUIVersion string `json:"gui_version,omitempty"`
}

// Report is the whole end-of-run document.
type Report struct {
	Meta    Meta     `json:"meta"`
	Total   int      `json:"total"`
	Passed  int      `json:"passed"`
	Failed  int      `json:"failed"`
	Skipped int      `json:"skipped"`
	Results []Result `json:"results"`
}

// NewReport builds the report document from the results.
func NewReport(m Meta, results []Result) Report {
	if results == nil {
		results = []Result{}
	}
	return Report{
		Meta: m, Total: len(results),
		Passed: Count(results, Pass), Failed: Count(results, Fail), Skipped: Count(results, Skip),
		Results: results,
	}
}

// WriteReports writes csi-api-suite-<DD-MM-YYYY-HH-MM-SS>.json and .html into dir and returns both paths.
// The timestamp is the finish time (UTC), so reports of different runs never overwrite each other.
// It has no colons, so the name is valid on every OS.
func WriteReports(dir string, m Meta, results []Result) (jsonPath, htmlPath string, err error) {
	if err = os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // report directory, not a secret
		return "", "", err
	}
	finished := time.Now().UTC()
	m.Finished = finished.Format(time.RFC3339)
	rep := NewReport(m, results)
	base := filepath.Join(dir, "csi-api-suite-"+finished.Format("02-01-2006-15-04-05"))

	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return "", "", err
	}
	jsonPath = base + ".json"
	if err = os.WriteFile(jsonPath, append(b, '\n'), 0o644); err != nil { //nolint:gosec // report file, not a secret
		return "", "", err
	}

	var buf bytes.Buffer
	if err = htmlTmpl.Execute(&buf, rep); err != nil {
		return jsonPath, "", err
	}
	htmlPath = base + ".html"
	if err = os.WriteFile(htmlPath, buf.Bytes(), 0o644); err != nil { //nolint:gosec // report file, not a secret
		return jsonPath, "", err
	}
	return jsonPath, htmlPath, nil
}

func pretty(b json.RawMessage) string {
	if len(b) == 0 {
		return ""
	}
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		return string(b)
	}
	return out.String()
}

var htmlTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"pretty": pretty,
	"lower":  func(s Status) string { return string([]byte(fmt.Sprint(s))) },
	"cls": func(s Status) string {
		switch s {
		case Pass:
			return "pass"
		case Fail:
			return "fail"
		}
		return "skip"
	},
	"ex": func(x gui.Exchange) gui.Exchange { return x },
}).Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<title>CSI REST API suite {{.Meta.Finished}}</title>
<style>
body{font:14px/1.5 -apple-system,"Segoe UI",system-ui,sans-serif;color:#1f2328;background:#fff;max-width:1100px;margin:24px auto;padding:0 16px}
h1{font-size:20px;margin:0 0 4px}
.meta{color:#57606a;margin-bottom:12px}
.meta b{color:#1f2328;font-weight:600}
.totals span{display:inline-block;margin-right:14px;padding:2px 10px;border:1px solid #e5e7eb;background:#f7f8fa;border-radius:4px}
.totals .pass b{color:#1a7f37}.totals .fail b{color:#cf222e}.totals .skip b{color:#57606a}
details{border:1px solid #e5e7eb;border-radius:4px;margin:6px 0;background:#fff}
details>summary{cursor:pointer;padding:6px 10px;background:#f7f8fa;list-style:none}
details>summary .st{display:inline-block;width:46px;font-weight:600}
details.pass>summary .st{color:#1a7f37}details.fail>summary .st{color:#cf222e}details.skip>summary .st{color:#57606a}
details.fail{border-color:#cf222e}
.sec{color:#57606a;font-size:12px}
.body{padding:8px 12px}
.msg{white-space:pre-wrap;color:#cf222e;margin:0 0 8px}
.skipmsg{white-space:pre-wrap;color:#57606a;margin:0}
.ex{margin:8px 0;border-top:1px solid #e5e7eb;padding-top:6px}
.ex .line{font-weight:600}
.ex .http{color:#3b82d4}
pre{background:#f7f8fa;border:1px solid #e5e7eb;border-radius:4px;padding:8px;overflow:auto;max-height:420px;margin:4px 0;font:12px/1.45 ui-monospace,Menlo,monospace}
.lbl{color:#57606a;font-size:12px;margin-top:4px}
footer{margin-top:24px;padding-top:8px;border-top:1px solid #e5e7eb;color:#57606a;font-size:12px;text-align:center}
</style></head><body>
<h1>CSI REST API compatibility suite</h1>
<div class="meta">
Finished <b>{{.Meta.Finished}}</b> (started {{.Meta.Started}}) &middot; run <b>{{.Meta.RunID}}</b><br>
GUI <b>{{.Meta.GUI}}</b> as <b>{{.Meta.User}}</b> &middot; filesystem <b>{{.Meta.Filesystem}}</b>{{if .Meta.GUIVersion}} &middot; server version <b>{{.Meta.GUIVersion}}</b>{{end}}
</div>
<div class="totals">
<span>Total <b>{{.Total}}</b></span><span class="pass">Passed <b>{{.Passed}}</b></span><span class="fail">Failed <b>{{.Failed}}</b></span><span class="skip">Skipped <b>{{.Skipped}}</b></span>
</div>
<p class="sec">Failed cases are open. Click a case to see every GUI call it made, with the full response. Passwords are never recorded; bucket accessKey/secretKey values are masked.</p>
{{range .Results}}
<details class="{{cls .Status}}"{{if eq .Status "FAIL"}} open{{end}}>
<summary><span class="st">{{.Status}}</span> {{.ID}} <span class="sec">({{printf "%.2f" .Seconds}}s{{if .Exchanges}}, {{len .Exchanges}} GUI call(s){{end}})</span></summary>
<div class="body">
{{if .Message}}{{if eq .Status "FAIL"}}<p class="msg">{{.Message}}</p>{{else}}<p class="skipmsg">{{.Message}}</p>{{end}}{{end}}
{{range .Exchanges}}
<div class="ex">
<div class="line">{{.Method}} {{.Path}} &rarr; {{if .Error}}error: {{.Error}}{{else}}<span class="http">HTTP {{.HTTP}}</span>{{end}} <span class="sec">{{.DurationMS}} ms &middot; {{.Time}}</span></div>
{{if .Request}}<div class="lbl">request body</div><pre>{{pretty .Request}}</pre>{{end}}
{{if .Response}}<div class="lbl">GUI response</div><pre>{{pretty .Response}}</pre>{{end}}
</div>
{{end}}
</div>
</details>
{{end}}
<footer>Made with IBM Bob</footer>
</body></html>
`))
