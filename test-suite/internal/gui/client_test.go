package gui

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRedact(t *testing.T) {
	got := redact([]byte(`{"bucket":"b","accessKey":"AKIA123","secretKey": "s3cr3t"}`))
	if strings.Contains(got, "AKIA123") || strings.Contains(got, "s3cr3t") {
		t.Fatalf("secret leaked: %s", got)
	}
	if !strings.Contains(got, `"bucket":"b"`) {
		t.Fatalf("non-secret field lost: %s", got)
	}
	if long := redact([]byte(strings.Repeat("x", maxLogBody+50))); !strings.Contains(long, "50 more bytes") {
		t.Fatalf("long body not truncated: %.60s", long)
	}
}

func TestDebugDumpMasksCredentials(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", "1")
		_, _ = w.Write([]byte(`{"status":{"code":200},"secretKey":"s3cr3t"}`))
	}))
	defer srv.Close()

	var log bytes.Buffer
	c := New(srv.URL, "admin", "hunter2", true)
	c.Log, c.Debug = &log, true
	if _, _, err := c.Do(context.Background(), http.MethodGet, "/cluster", nil); err != nil {
		t.Fatal(err)
	}
	out := log.String()
	for _, leak := range []string{"hunter2", "YWRtaW46aHVudGVyMg", "s3cr3t"} { // password, base64(admin:hunter2), secret
		if strings.Contains(out, leak) {
			t.Errorf("%q leaked in debug output:\n%s", leak, out)
		}
	}
	for _, want := range []string{"[debug] raw request", "GET /scalemgmt/v2/cluster", "Authorization: Basic ***", "[debug] raw response", "X-Test: 1", `"secretKey":"***"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in debug output:\n%s", want, out)
		}
	}

	log.Reset()
	c.Debug = false
	_, _, _ = c.Do(context.Background(), http.MethodGet, "/cluster", nil)
	if strings.Contains(log.String(), "[debug]") {
		t.Error("debug output printed while Debug=false")
	}
}

func TestRecordMasksBucketKeys(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"jobs":[{"request":{"data":{"accessKey":"AKIA-LEAK","secretKey":"SECRET-LEAK","bucket":"b"}}}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "u", "pw-LEAK", true)
	var got []Exchange
	c.Record = func(x Exchange) { got = append(got, x) }
	if _, _, err := c.Do(context.Background(), "PUT", "/bucket/keys", map[string]string{"accessKey": "AKIA-LEAK", "secretKey": "SECRET-LEAK", "bucket": "b"}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 exchange, got %d", len(got))
	}
	all := string(got[0].Request) + string(got[0].Response)
	for _, leak := range []string{"AKIA-LEAK", "SECRET-LEAK", "pw-LEAK"} {
		if strings.Contains(all, leak) {
			t.Errorf("recorded exchange leaks %q: %s", leak, all)
		}
	}
	if !strings.Contains(all, `"bucket"`) {
		t.Errorf("non-secret fields must survive masking: %s", all)
	}
}

func TestBasePathComesFromTheManifest(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "u", "p", true)
	if _, _, err := c.Do(context.Background(), http.MethodGet, "/cluster", nil); err != nil || got != "/scalemgmt/v2/cluster" {
		t.Fatalf("default base path: %q %v", got, err)
	}
	c.BasePath = "/scalemgmt/v3"
	if _, _, err := c.Do(context.Background(), http.MethodGet, "/cluster", nil); err != nil || got != "/scalemgmt/v3/cluster" {
		t.Fatalf("v3 base path: %q %v", got, err)
	}
}

func TestWaitOperation(t *testing.T) {
	polls := 0
	var rawURI string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		polls++
		rawURI = r.RequestURI
		if polls < 2 {
			_, _ = w.Write([]byte(`{"name":"b3A=","metadata":{"status":"RUNNING"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"b3A=","metadata":{"status":"DONE"},"done":true}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "u", "p", true)
	c.BasePath = "/scalemgmt/v3"
	c.PollBase, c.PollMax = time.Millisecond, time.Millisecond

	// A body that is not an operation, or is already done, is returned without a request.
	for _, body := range []string{`{"name":"x"}`, `{"httpcode":404}`, `{"name":"b3A=","metadata":{},"done":true}`} {
		if code, out, err := c.WaitOperation(context.Background(), 200, []byte(body)); err != nil || code != 200 || string(out) != body || polls != 0 {
			t.Fatalf("%s: must pass through, got %d %s %v polls=%d", body, code, out, err, polls)
		}
	}
	code, out, err := c.WaitOperation(context.Background(), 200, []byte(`{"name":"b3A=","metadata":{"status":"RUNNING"}}`))
	if err != nil || code != 200 || !strings.Contains(string(out), `"done":true`) || polls != 2 {
		t.Fatalf("running operation: %d %s %v polls=%d", code, out, err, polls)
	}
	if rawURI != "/scalemgmt/v3/operations/b3A%3D" {
		t.Errorf("the operation name must be URL-encoded, got %q", rawURI)
	}

	c.MaxPolls = 2
	polls = -100 // never done
	if _, _, err := c.WaitOperation(context.Background(), 200, []byte(`{"name":"b3A=","metadata":{}}`)); err == nil {
		t.Error("an operation that never finishes must be an error")
	}
}
