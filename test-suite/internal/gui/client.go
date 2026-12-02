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
	"strings"
	"time"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
)

// Client talks to one GUI endpoint. Paths are relative to /scalemgmt/v2.
type Client struct {
	BaseURL  string // https://host:port
	User     string
	Password string
	HTTP     *http.Client

	// Job polling mirrors the driver: wait 2s, double up to 16s while the job is RUNNING.
	PollBase time.Duration
	PollMax  time.Duration
	MaxPolls int
}

// New builds a client; insecure skips TLS verification.
func New(baseURL, user, password string, insecure bool) *Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}} //nolint:gosec
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), User: user, Password: password,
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
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+"/scalemgmt/v2"+path, rd)
	if err != nil {
		return 0, nil, err
	}
	req.SetBasicAuth(c.User, c.Password)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, out, err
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
