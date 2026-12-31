// Package gui is a minimal client for the Storage Scale GUI REST API v2.
package gui

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
)

// maxLogBody caps how much of a request/response body is written to the log.
const maxLogBody = 2000

// secretRe matches JSON string values of secret keys (bucket access/secret keys).
var secretRe = regexp.MustCompile(`("(?:accessKey|secretKey)"\s*:\s*)"[^"]*"`)

// authRe matches the Authorization header line of a raw HTTP dump.
var authRe = regexp.MustCompile(`(?im)^(Authorization:).*$`)

func redact(b []byte) string {
	s := secretRe.ReplaceAllString(string(b), `$1"***"`)
	if len(s) > maxLogBody {
		s = s[:maxLogBody] + fmt.Sprintf("...(%d more bytes)", len(s)-maxLogBody)
	}
	return s
}

// MaskSecrets masks accessKey/secretKey values in a JSON body. It never truncates.
func MaskSecrets(b []byte) []byte {
	return secretRe.ReplaceAll(b, []byte(`$1"***"`))
}

// redactRaw masks credentials in a raw HTTP dump. It never truncates.
func redactRaw(b []byte) string {
	s := authRe.ReplaceAllString(string(b), "$1 Basic ***")
	return secretRe.ReplaceAllString(s, `$1"***"`)
}

// Exchange is one request/response pair, kept in full (secrets masked) for the end-of-run report.
type Exchange struct {
	Time       string          `json:"time"`
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	Request    json.RawMessage `json:"request,omitempty"`
	HTTP       int             `json:"http,omitempty"`
	Response   json.RawMessage `json:"response,omitempty"`
	DurationMS int64           `json:"duration_ms"`
	Error      string          `json:"error,omitempty"`
}

// rawJSON returns b as JSON when it is valid JSON, otherwise as a JSON string, so a report never breaks.
func rawJSON(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	if json.Valid(b) {
		return json.RawMessage(b)
	}
	s, _ := json.Marshal(string(b))
	return s
}

// Client talks to one REST endpoint. Paths are relative to BasePath.
type Client struct {
	BaseURL  string // https://host:port
	BasePath string // API prefix from the manifest, e.g. /scalemgmt/v2; New sets the GUI v2 default
	User     string
	Password string
	HTTP     *http.Client
	Log      io.Writer      // when set, every request and response is written here (secrets redacted)
	Debug    bool           // with Log set, also dump the raw HTTP request and response (headers, full bodies)
	Record   func(Exchange) // when set, called with every exchange (full bodies, secrets masked)

	// Job polling mirrors the driver: wait 2s, double up to 16s while the job is RUNNING.
	PollBase time.Duration
	PollMax  time.Duration
	MaxPolls int
}

// DefaultBasePath is the GUI REST API v2 prefix, used until the manifest sets another one.
const DefaultBasePath = "/scalemgmt/v2"

// New builds a client; insecure skips TLS verification.
func New(baseURL, user, password string, insecure bool) *Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}} //nolint:gosec
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), BasePath: DefaultBasePath, User: user, Password: password,
		HTTP:     &http.Client{Transport: tr, Timeout: 60 * time.Second},
		PollBase: 2 * time.Second, PollMax: 16 * time.Second, MaxPolls: 60,
	}
}

// WithPassword returns a copy that authenticates with a different password.
func (c *Client) WithPassword(p string) *Client {
	cp := *c
	cp.Password = p
	return &cp
}

// Do sends one request and returns the HTTP code and raw body.
func (c *Client) Do(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	reqLog := ""
	var reqBody []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
		reqBody = MaskSecrets(b)
		reqLog = " body=" + redact(b)
	}
	if c.Log != nil {
		fmt.Fprintf(c.Log, "  -> %s %s (user=%s)%s\n", method, path, c.User, reqLog)
	}
	start := time.Now()
	code, out, err := c.send(ctx, method, path, rd, body != nil)
	if c.Record != nil {
		x := Exchange{
			Time: start.UTC().Format(time.RFC3339), Method: method, Path: path, Request: rawJSON(reqBody),
			HTTP: code, Response: rawJSON(MaskSecrets(out)), DurationMS: time.Since(start).Milliseconds(),
		}
		if err != nil {
			x.Error = err.Error()
		}
		c.Record(x)
	}
	if c.Log != nil {
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			fmt.Fprintf(c.Log, "  <- error after %s: %v\n", took, err)
		} else {
			fmt.Fprintf(c.Log, "  <- HTTP %d in %s body=%s\n", code, took, redact(out))
		}
	}
	return code, out, err
}

func (c *Client) send(ctx context.Context, method, path string, rd io.Reader, hasBody bool) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+c.BasePath+path, rd)
	if err != nil {
		return 0, nil, err
	}
	req.SetBasicAuth(c.User, c.Password)
	req.Header.Set("Accept", "application/json")
	if hasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Debug && c.Log != nil {
		if raw, derr := httputil.DumpRequestOut(req, true); derr == nil {
			fmt.Fprintf(c.Log, "  [debug] raw request:\n%s\n", indent(redactRaw(raw)))
		}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	if c.Debug && c.Log != nil {
		if raw, derr := httputil.DumpResponse(resp, true); derr == nil { // restores resp.Body
			fmt.Fprintf(c.Log, "  [debug] raw response:\n%s\n", indent(redactRaw(raw)))
		}
	}
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, out, err
}

func indent(s string) string {
	s = strings.TrimRight(s, "\r\n")
	return "    | " + strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\n    | ")
}

// JobID extracts jobs[0].jobId from an accept (201/202) response.
func JobID(body []byte) (string, error) {
	root, err := check.Decode(body)
	if err != nil {
		return "", err
	}
	vals, st := check.Resolve(root, "jobs[0].jobId")
	if st != check.Found || len(vals) != 1 {
		return "", fmt.Errorf("no jobs[0].jobId in response")
	}
	return fmt.Sprint(vals[0]), nil
}

// WaitJob polls GET /jobs/{id}?fields=:all: until the job leaves RUNNING; it returns the last response.
func (c *Client) WaitJob(ctx context.Context, jobID string) (int, []byte, error) {
	wait := c.PollBase
	for i := 0; i < c.MaxPolls; i++ {
		code, body, err := c.Do(ctx, http.MethodGet, "/jobs/"+jobID+"?fields=:all:", nil)
		if err != nil {
			return code, body, err
		}
		root, derr := check.Decode(body)
		if derr != nil {
			return code, body, derr
		}
		vals, st := check.Resolve(root, "jobs[0].status")
		if st != check.Found || len(vals) != 1 {
			return code, body, nil
		}
		if vals[0] != "RUNNING" {
			return code, body, nil
		}
		select {
		case <-ctx.Done():
			return code, body, ctx.Err()
		case <-time.After(wait):
		}
		if wait < c.PollMax {
			wait *= 2
		}
	}
	return 0, nil, fmt.Errorf("job %s still RUNNING after %d polls", jobID, c.MaxPolls)
}

// WaitOperation completes a Scale REST API v3 call. A long-running v3 call answers with an operation
// ({name, metadata, done, response|error}); done is absent while it runs. When the reply is not an
// operation, or done is already true, it is returned unchanged. Otherwise GET /operations/{name} is
// polled, with the same back-off as WaitJob, until done is true. A failed operation is still HTTP 200:
// the caller reads metadata.status and error from the body.
func (c *Client) WaitOperation(ctx context.Context, code int, body []byte) (int, []byte, error) {
	name, done := operationName(body)
	if name == "" || done {
		return code, body, nil
	}
	wait := c.PollBase
	for i := 0; i < c.MaxPolls; i++ {
		select {
		case <-ctx.Done():
			return code, body, ctx.Err()
		case <-time.After(wait):
		}
		if wait < c.PollMax {
			wait *= 2
		}
		var err error
		code, body, err = c.Do(ctx, http.MethodGet, "/operations/"+url.QueryEscape(name), nil)
		if err != nil || code != http.StatusOK {
			return code, body, err
		}
		if _, done = operationName(body); done {
			return code, body, nil
		}
	}
	return 0, nil, fmt.Errorf("operation %s not done after %d polls", name, c.MaxPolls)
}

// operationName returns the name of an operation body and whether it is done; "" when body is no operation.
func operationName(body []byte) (string, bool) {
	var op struct {
		Name     string          `json:"name"`
		Metadata json.RawMessage `json:"metadata"`
		Done     bool            `json:"done"`
	}
	if json.Unmarshal(body, &op) != nil || op.Name == "" || len(op.Metadata) == 0 {
		return "", false
	}
	return op.Name, op.Done
}
