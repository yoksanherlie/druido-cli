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

func TestExecStreamMigratedRetryAndRecovered(t *testing.T) {
	var sawIdempotent bool
	mode := "replay"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body ExecRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		sawIdempotent = body.Idempotent
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "req_p4")
		w.WriteHeader(http.StatusOK)
		switch mode {
		case "replay":
			_, _ = io.WriteString(w, "event: migrated\ndata: {\"previous_provider\":\"e2b\",\"provider\":\"daytona\",\"compute_generation\":2}\n\n")
			_, _ = io.WriteString(w, "event: retry\ndata: {\"reason\":\"compute_lost\",\"previous_provider\":\"daytona\",\"provider\":\"archil\",\"compute_generation\":3,\"checkpoint_restored\":true}\n\n")
			_, _ = io.WriteString(w, "event: stdout\ndata: {\"data\":\"ok\\n\"}\n\n")
			_, _ = io.WriteString(w, "event: exit\ndata: {\"exit_code\":0,\"duration_ms\":42.5,\"provider\":\"archil\",\"compute_generation\":3,\"recovered\":true}\n\n")
		case "lost":
			_, _ = io.WriteString(w, "event: error\ndata: {\"error\":{\"code\":\"compute_lost_recovered\",\"message\":\"compute died\",\"class\":\"provider_error\",\"recovery\":{\"recovered\":true,\"provider\":\"daytona\",\"compute_generation\":2,\"volume_dirty\":true,\"partial_stdout\":\"half\",\"partial_stderr\":\"oops\"}}}\n\n")
		}
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, APIKey: "drd_test", RequestTimeout: 5 * time.Second})
	var migrated []ExecMigratedEvent
	var retried []ExecRetryEvent
	var outBuf bytes.Buffer
	res, err := c.ExecStream(context.Background(), "sbx_1", ExecOptions{
		Cmd:        "pytest",
		Idempotent: true,
		OnMigrated: func(ev ExecMigratedEvent) { migrated = append(migrated, ev) },
		OnRetry:    func(ev ExecRetryEvent) { retried = append(retried, ev) },
	}, &outBuf, nil)
	if err != nil {
		t.Fatalf("ExecStream(replay): %v", err)
	}
	if !sawIdempotent || res.Provider != "archil" || res.ComputeGeneration != 3 || !res.Recovered {
		t.Fatalf("unexpected result: idempotent=%t res=%+v", sawIdempotent, res)
	}
	if len(migrated) != 1 || migrated[0].PreviousProvider != "e2b" || migrated[0].ComputeGeneration != 2 {
		t.Fatalf("unexpected migrated events: %+v", migrated)
	}
	if len(retried) != 1 || !retried[0].CheckpointRestored || retried[0].Provider != "archil" {
		t.Fatalf("unexpected retry events: %+v", retried)
	}

	mode = "lost"
	_, err = c.ExecStream(context.Background(), "sbx_1", ExecOptions{Cmd: "make"}, nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != string(CodeComputeLostRecovered) || apiErr.Recovery == nil {
		t.Fatalf("expected compute_lost_recovered with Recovery, got %v", err)
	}
	if !apiErr.Recovery.Recovered || !apiErr.Recovery.VolumeDirty || apiErr.Recovery.ComputeGeneration != 2 || apiErr.Recovery.PartialStdout != "half" {
		t.Fatalf("unexpected recovery details: %+v", apiErr.Recovery)
	}
	if !strings.Contains(apiErr.Error(), "compute_generation=2") || !strings.Contains(apiErr.Error(), "volume_dirty=true") {
		t.Fatalf("error string missing recovery details: %q", apiErr.Error())
	}
}

func TestVolumesAndPortabilityEndpoints(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	volJSON := `{"id":"vol_1","name":"ws","backend":"fake","state":"ready","lease_epoch":1,"dirty":false,"created_at":"` + now + `","updated_at":"` + now + `"}`
	files := map[string]string{}
	var gotForce string
	var gotMigrate MigrateSandboxRequest
	var gotRecover RecoverSandboxRequest
	var gotCreateVol CreateVolumeRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/volumes":
			_ = json.NewDecoder(r.Body).Decode(&gotCreateVol)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, volJSON)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"volumes":[`+volJSON+`]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes/vol_1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, volJSON)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/volumes/vol_1/sync":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, volJSON)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/volumes/vol_1/checkpoints":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"chk_1","volume_id":"vol_1","name":"snap1","created_at":"`+now+`"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes/vol_1/checkpoints":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"checkpoints":[{"id":"chk_1","volume_id":"vol_1","name":"snap1","created_at":"`+now+`"}]}`)
		case r.Method == http.MethodPut && r.URL.Path == "/v1/volumes/vol_1/files":
			b, _ := io.ReadAll(r.Body)
			files[r.URL.Query().Get("path")] = string(b)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes/vol_1/files":
			if p := r.URL.Query().Get("path"); p != "" {
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = io.WriteString(w, files[p])
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"entries":[{"path":"hello.txt","is_dir":false,"size":5}]}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/volumes/vol_1":
			gotForce = r.URL.Query().Get("force")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/volumes/vol_missing":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"volume_not_found","message":"missing","class":"user_error"}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx_1/migrate":
			_ = json.NewDecoder(r.Body).Decode(&gotMigrate)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"sandbox":{"id":"sbx_1","provider":"daytona","state":"running"},"routing":{"decision_id":"d1","strategy":"cheapest","candidates":[],"attempts":[]},"previous_provider":"e2b","compute_generation":2}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx_1/recover":
			_ = json.NewDecoder(r.Body).Decode(&gotRecover)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"sandbox":{"id":"sbx_1","provider":"archil","state":"running"},"routing":{"decision_id":"d2","strategy":"priority","candidates":[],"attempts":[]},"volume_dirty":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(Options{BaseURL: srv.URL, APIKey: "drd_test", RequestTimeout: 5 * time.Second, CreateTimeout: 5 * time.Second})
	ctx := context.Background()

	vol, err := c.CreateVolume(ctx, CreateVolumeRequest{Name: "ws", FromVolumeID: "vol_0", FromCheckpoint: "base"})
	if err != nil || vol.ID != "vol_1" || gotCreateVol.FromVolumeID != "vol_0" || gotCreateVol.FromCheckpoint != "base" {
		t.Fatalf("CreateVolume: %+v req=%+v err=%v", vol, gotCreateVol, err)
	}
	if vols, err := c.ListVolumes(ctx, ListVolumesOptions{Backend: "fake", State: VolumeStateReady, Limit: 10}); err != nil || len(vols) != 1 {
		t.Fatalf("ListVolumes: %+v err=%v", vols, err)
	}
	if _, err := c.GetVolume(ctx, "vol_1"); err != nil {
		t.Fatalf("GetVolume: %v", err)
	}
	if _, err := c.SyncVolume(ctx, "vol_1"); err != nil {
		t.Fatalf("SyncVolume: %v", err)
	}
	if chk, err := c.CreateVolumeCheckpoint(ctx, "vol_1", "snap1"); err != nil || chk.Name != "snap1" {
		t.Fatalf("CreateVolumeCheckpoint: %+v err=%v", chk, err)
	}
	if chks, err := c.ListVolumeCheckpoints(ctx, "vol_1"); err != nil || len(chks) != 1 {
		t.Fatalf("ListVolumeCheckpoints: %+v err=%v", chks, err)
	}
	if err := c.WriteVolumeFile(ctx, "vol_1", "hello.txt", strings.NewReader("hello")); err != nil {
		t.Fatalf("WriteVolumeFile: %v", err)
	}
	if entries, err := c.ListVolumeFiles(ctx, "vol_1", ""); err != nil || len(entries) != 1 || entries[0].Path != "hello.txt" {
		t.Fatalf("ListVolumeFiles: %+v err=%v", entries, err)
	}
	rc, err := c.ReadVolumeFile(ctx, "vol_1", "hello.txt")
	if err != nil {
		t.Fatalf("ReadVolumeFile: %v", err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != "hello" {
		t.Fatalf("ReadVolumeFile = %q, want hello", string(data))
	}
	if err := c.DeleteVolume(ctx, "vol_1", true, false); err != nil || gotForce != "true" {
		t.Fatalf("DeleteVolume: force=%q err=%v", gotForce, err)
	}
	if err := c.DeleteVolume(ctx, "vol_missing", false, true); err != nil {
		t.Fatalf("DeleteVolume(missingOK): %v", err)
	}

	exclude := false
	mig, err := c.MigrateSandbox(ctx, "sbx_1", MigrateSandboxRequest{Strategy: StrategyCheapest, ExcludeCurrent: &exclude, Force: true})
	if err != nil || mig.ComputeGeneration != 2 || mig.PreviousProvider != "e2b" || gotMigrate.ExcludeCurrent == nil || *gotMigrate.ExcludeCurrent {
		t.Fatalf("MigrateSandbox: %+v req=%+v err=%v", mig, gotMigrate, err)
	}
	timeoutS := 600
	rec, err := c.RecoverSandbox(ctx, "sbx_1", RecoverSandboxRequest{TimeoutS: &timeoutS, RestoreCheckpoint: "snap1"})
	if err != nil || !rec.VolumeDirty || gotRecover.RestoreCheckpoint != "snap1" || *gotRecover.TimeoutS != 600 {
		t.Fatalf("RecoverSandbox: %+v req=%+v err=%v", rec, gotRecover, err)
	}
}
