package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func runCLI(ctx context.Context, args []string, stdin string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Execute(ctx, args, IOStreams{
		In:     strings.NewReader(stdin),
		Out:    &out,
		ErrOut: &errOut,
	})
	return code, out.String(), errOut.String()
}

func TestCLIAuthSandboxRunFilesProvidersStats(t *testing.T) {
	var (
		mu       sync.Mutex
		files    = map[string][]byte{}
		deleted  []string
		statsRaw string
		execReq  map[string]any
	)

	now := time.Now().UTC()
	sbPayload := map[string]any{
		"id":            "sbx_cli123",
		"provider":      "docker",
		"region":        "us-east",
		"state":         "running",
		"template":      "base",
		"cpu":           2,
		"memory_mb":     1024,
		"timeout_s":     300,
		"workload_type": "cli-test",
		"metadata":      map[string]string{"owner": "dev"},
		"strategy":      "cheapest",
		"created_at":    now.Format(time.RFC3339),
		"updated_at":    now.Format(time.RFC3339),
		"expires_at":    now.Add(5 * time.Minute).Format(time.RFC3339),
		"network":       map[string]string{"egress": "allow"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/healthz":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"ok"}`)

		case r.Method == http.MethodGet && r.URL.Path == "/v1/providers":
			if r.Header.Get("Authorization") != "Bearer drd_secret_9999" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"code":"unauthorized","message":"bad key","class":"user_error"}}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"window_s": 3600,
				"providers": []map[string]any{{
					"name":   "docker",
					"health": "ok",
					"capabilities": map[string]any{
						"streaming_exec":   true,
						"exec_env":         true,
						"exec_cwd":         true,
						"exec_timeout":     true,
						"set_timeout":      true,
						"files":            true,
						"default_template": "python:3.12-slim",
						"egress_none":      true,
						"host_isolated":    true,
					},
					"regions": []string{},
					"routing": map[string]any{"state": "closed"},
					"stats":   []any{},
				}},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			resp := map[string]any{}
			for k, v := range sbPayload {
				resp[k] = v
			}
			resp["cold"] = false
			resp["routing"] = map[string]any{
				"decision_id":        "dec_1",
				"strategy":           "cheapest",
				"explored":           false,
				"candidates":         []map[string]any{{"provider": "docker", "score": -0.05}},
				"attempts":           []map[string]any{{"provider": "docker", "success": true, "latency_ms": 25.0}},
				"router_overhead_ms": 1.0,
			}
			_ = json.NewEncoder(w).Encode(resp)

		case r.Method == http.MethodGet && r.URL.Path == "/v1/sandboxes":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"sandboxes": []any{sbPayload}})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/sandboxes/sbx_cli123":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(sbPayload)

		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx_cli123/timeout":
			w.Header().Set("Content-Type", "application/json")
			out := map[string]any{}
			for k, v := range sbPayload {
				out[k] = v
			}
			out["timeout_s"] = 600
			_ = json.NewEncoder(w).Encode(out)

		case r.Method == http.MethodDelete && r.URL.Path == "/v1/sandboxes/sbx_cli123":
			mu.Lock()
			deleted = append(deleted, "sbx_cli123")
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx_cli123/exec":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			execReq = body
			mu.Unlock()

			exitCode := 0
			if cmdStr, _ := body["cmd"].(string); strings.Contains(cmdStr, "exit 7") {
				exitCode = 7
			}
			if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "event: stdout\ndata: {\"data\":\"stream-ok\\n\"}\n\n")
				_, _ = io.WriteString(w, "event: stderr\ndata: {\"data\":\"warn\\n\"}\n\n")
				_ = json.NewEncoder(io.Discard)
				if exitCode == 7 {
					_, _ = io.WriteString(w, "event: exit\ndata: {\"exit_code\":7,\"duration_ms\":9.0}\n\n")
				} else {
					_, _ = io.WriteString(w, "event: exit\ndata: {\"exit_code\":0,\"duration_ms\":9.0}\n\n")
				}
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stdout":      "json-ok\n",
				"stderr":      "",
				"exit_code":   exitCode,
				"duration_ms": 8.0,
			})

		case r.URL.Path == "/v1/sandboxes/sbx_cli123/files":
			p := r.URL.Query().Get("path")
			if r.Method == http.MethodPut {
				data, _ := io.ReadAll(r.Body)
				mu.Lock()
				files[p] = data
				mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method == http.MethodGet {
				mu.Lock()
				data, ok := files[p]
				mu.Unlock()
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"missing","class":"user_error"}}`)
					return
				}
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(data)
				return
			}

		case r.Method == http.MethodGet && r.URL.Path == "/v1/stats":
			mu.Lock()
			statsRaw = r.URL.RawQuery
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"since":      now.Add(-time.Hour).Format(time.RFC3339),
				"until":      now.Format(time.RFC3339),
				"group_by":   []string{},
				"operations": []any{},
				"cost":       []any{},
				"cold_warm":  []any{},
				"strategies": []any{},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv("DRUIDO_API_KEY", "")
	t.Setenv("DRUIDO_BASE_URL", "")
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")

	// 1. Health works without auth.
	code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "--base-url", srv.URL, "health"}, "")
	if code != 0 || !strings.Contains(out, "ok") {
		t.Fatalf("health failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 2. Auth login via --api-key-stdin verifies and saves config.
	code, out, errOut = runCLI(context.Background(), []string{"--config", cfgPath, "--base-url", srv.URL, "auth", "login", "--api-key-stdin"}, "drd_secret_9999\n")
	if code != 0 || !strings.Contains(out, "drd_****9999") {
		t.Fatalf("auth login failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. Auth status reads saved config and masks key.
	code, out, errOut = runCLI(context.Background(), []string{"--config", cfgPath, "auth", "status"}, "")
	if code != 0 || !strings.Contains(out, "drd_****9999") || strings.Contains(out, "drd_secret_9999") {
		t.Fatalf("auth status leaked or failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. Sandbox create (-q) prints ID only.
	code, out, errOut = runCLI(context.Background(), []string{
		"--config", cfgPath, "sbx", "create", "--strategy", "cheapest", "--cpu", "2", "--timeout", "120", "-q",
	}, "")
	if code != 0 || strings.TrimSpace(out) != "sbx_cli123" {
		t.Fatalf("sbx create -q: code=%d out=%q err=%q", code, out, errOut)
	}

	// 5. Exec streams SSE and forwards non-zero exit code 7.
	code, out, errOut = runCLI(context.Background(), []string{
		"--config", cfgPath, "exec", "sbx_cli123", "--timeout", "1.5", "--", "echo hi; exit 7",
	}, "")
	if code != 7 || out != "stream-ok\n" || errOut != "warn\n" {
		t.Fatalf("exec stream exit 7: code=%d out=%q err=%q", code, out, errOut)
	}
	mu.Lock()
	gotTimeoutMS := execReq["timeout_ms"]
	mu.Unlock()
	if gotTimeoutMS != float64(1500) {
		t.Fatalf("exec timeout_ms = %v, want 1500", gotTimeoutMS)
	}

	// 6. Ephemeral `run` creates, runs, forwards exit code 7, and ALWAYS deletes sandbox.
	code, out, errOut = runCLI(context.Background(), []string{
		"--config", cfgPath, "run", "--json", "--", "exit 7",
	}, "")
	if code != 7 || !strings.Contains(out, `"sandbox_id": "sbx_cli123"`) || !strings.Contains(out, `"exit_code": 7`) {
		t.Fatalf("run --json exit 7: code=%d out=%q err=%q", code, out, errOut)
	}
	mu.Lock()
	delCount := len(deleted)
	mu.Unlock()
	if delCount != 1 {
		t.Fatalf("expected druido run to delete ephemeral sandbox, deleted=%d", delCount)
	}

	// 7. Files write (stdin) and read (-o file & stdout).
	code, _, errOut = runCLI(context.Background(), []string{
		"--config", cfgPath, "files", "write", "sbx_cli123", "/tmp/hello.txt",
	}, "hello file\n")
	if code != 0 {
		t.Fatalf("files write: code=%d err=%q", code, errOut)
	}
	code, out, errOut = runCLI(context.Background(), []string{
		"--config", cfgPath, "fs", "cat", "sbx_cli123", "/tmp/hello.txt",
	}, "")
	if code != 0 || out != "hello file\n" {
		t.Fatalf("fs cat: code=%d out=%q err=%q", code, out, errOut)
	}

	localOut := filepath.Join(t.TempDir(), "downloaded.txt")
	code, _, errOut = runCLI(context.Background(), []string{
		"--config", cfgPath, "files", "read", "sbx_cli123", "/tmp/hello.txt", "-o", localOut,
	}, "")
	if code != 0 {
		t.Fatalf("files read -o: code=%d err=%q", code, errOut)
	}
	gotBytes, err := os.ReadFile(localOut)
	if err != nil || string(gotBytes) != "hello file\n" {
		t.Fatalf("downloaded file = %q, err=%v", string(gotBytes), err)
	}

	// 8. Providers & Stats (explicit empty --group-by "").
	code, out, errOut = runCLI(context.Background(), []string{"--config", cfgPath, "providers"}, "")
	if code != 0 || !strings.Contains(out, "docker") {
		t.Fatalf("providers: code=%d out=%q err=%q", code, out, errOut)
	}
	code, _, errOut = runCLI(context.Background(), []string{"--config", cfgPath, "stats", "--since", "1h", "--group-by", ""}, "")
	if code != 0 {
		t.Fatalf("stats: code=%d err=%q", code, errOut)
	}
	mu.Lock()
	q := statsRaw
	mu.Unlock()
	if !strings.Contains(q, "group_by=") {
		t.Fatalf("stats query = %q, expected explicit group_by=", q)
	}

	// 9. Auth logout removes stored key.
	code, _, errOut = runCLI(context.Background(), []string{"--config", cfgPath, "auth", "logout"}, "")
	if code != 0 {
		t.Fatalf("auth logout: code=%d err=%q", code, errOut)
	}
	code, out, _ = runCLI(context.Background(), []string{"--config", cfgPath, "auth", "status", "--no-verify"}, "")
	if code != 0 || !strings.Contains(out, "(not set)") {
		t.Fatalf("auth status after logout: code=%d out=%q", code, out)
	}
}
