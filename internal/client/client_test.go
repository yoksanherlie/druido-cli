package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCreateFailClosedEgressNone(t *testing.T) {
	var deleted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "sbx_leak1",
				"provider": "docker",
				"state":    "running",
				"network":  map[string]string{"egress": "allow"},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/sandboxes/sbx_leak1":
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, APIKey: "drd_test", RequestTimeout: 5 * time.Second, CreateTimeout: 5 * time.Second})
	_, err := c.CreateSandbox(context.Background(), CreateSandboxRequest{
		Network: &NetworkOptions{Egress: EgressNone},
	})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != string(CodeUnsupported) {
		t.Fatalf("expected unsupported APIError, got %v", err)
	}
	if !deleted.Load() {
		t.Fatal("expected sandbox to be deleted on fail-closed egress mismatch")
	}
}

func TestExecStreamAndErrors(t *testing.T) {
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("Accept = %q, want text/event-stream", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "req_stream1")
		w.WriteHeader(http.StatusOK)
		switch mode {
		case "ok":
			_, _ = io.WriteString(w, ": keepalive\n")
			_, _ = io.WriteString(w, "event: stdout\ndata: {\"data\":\"hello \"}\n\n")
			_, _ = io.WriteString(w, "event: stderr\ndata: {\"data\":\"warn\\n\"}\n\n")
			_, _ = io.WriteString(w, "event: stdout\ndata: {\"data\":\"world\\n\"}\n\n")
			_, _ = io.WriteString(w, "event: exit\ndata: {\"exit_code\":3,\"duration_ms\":19.5}\n\n")
		case "err":
			_, _ = io.WriteString(w, "event: error\ndata: {\"error\":{\"code\":\"command_timeout\",\"message\":\"timed out\",\"class\":\"user_error\"}}\n\n")
		}
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, APIKey: "drd_test", RequestTimeout: 5 * time.Second})

	var outBuf, errBuf bytes.Buffer
	timeout := 1.5
	res, err := c.ExecStream(context.Background(), "sbx_1", ExecOptions{
		Cmd:     "echo hi",
		Timeout: &timeout,
	}, &outBuf, &errBuf)
	if err != nil {
		t.Fatalf("ExecStream(ok): %v", err)
	}
	if res.ExitCode != 3 || res.Stdout != "hello world\n" || res.Stderr != "warn\n" {
		t.Fatalf("unexpected ExecResult: %+v", res)
	}
	if outBuf.String() != "hello world\n" || errBuf.String() != "warn\n" {
		t.Fatalf("stream buffers out=%q err=%q", outBuf.String(), errBuf.String())
	}

	mode = "err"
	_, err = c.ExecStream(context.Background(), "sbx_1", ExecOptions{Cmd: "sleep 10"}, nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != string(CodeCommandTimeout) || apiErr.RequestID != "req_stream1" {
		t.Fatalf("expected command_timeout with req_stream1, got %v", err)
	}
}

type failingRoundTripper struct {
	getCalls  atomic.Int32
	postCalls atomic.Int32
}

func (f *failingRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet {
		if f.getCalls.Add(1) == 1 {
			return nil, errors.New("connection refused")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"status":"ok"}`)),
		}, nil
	}
	f.postCalls.Add(1)
	return nil, errors.New("never retry post")
}

func TestRetriesOnlyIdempotentGET(t *testing.T) {
	rt := &failingRoundTripper{}
	c := New(Options{
		BaseURL:        "http://druido.local",
		APIKey:         "drd_test",
		Retries:        2,
		RequestTimeout: 5 * time.Second,
		CreateTimeout:  5 * time.Second,
		HTTPClient:     &http.Client{Transport: rt},
	})

	h, err := c.Health(context.Background())
	if err != nil || h.Status != "ok" {
		t.Fatalf("Health retry failed: %+v, %v", h, err)
	}
	if rt.getCalls.Load() != 2 {
		t.Fatalf("getCalls = %d, want 2", rt.getCalls.Load())
	}

	if _, err := c.CreateSandbox(context.Background(), CreateSandboxRequest{}); err == nil {
		t.Fatal("expected CreateSandbox error")
	}
	if rt.postCalls.Load() != 1 {
		t.Fatalf("postCalls = %d, want 1 (POST must never retry)", rt.postCalls.Load())
	}
}

func TestStatsEmptyGroupBySendsExplicitEmptyParam(t *testing.T) {
	var rawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"since":"2026-01-01T00:00:00Z","until":"2026-01-02T00:00:00Z","group_by":[],"operations":[],"cost":[],"cold_warm":[],"strategies":[]}`)
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, APIKey: "drd_test", RequestTimeout: 5 * time.Second})
	empty := []GroupByDimension{}
	report, err := c.GetStats(context.Background(), GetStatsOptions{GroupBy: &empty})
	if err != nil {
		t.Fatalf("GetStats: %v", err)
	}
	if len(report.GroupBy) != 0 {
		t.Fatalf("GroupBy = %v, want empty", report.GroupBy)
	}
	if !strings.Contains(rawQuery, "group_by=") {
		t.Fatalf("rawQuery = %q, want explicit group_by=", rawQuery)
	}
}
