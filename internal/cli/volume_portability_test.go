package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yoksanherlie/druido-cli/internal/client"
)

func TestCLIVolumesAndPortability(t *testing.T) {
	var (
		mu             sync.Mutex
		lastCreateSbx  client.CreateSandboxRequest
		lastCreateVol  client.CreateVolumeRequest
		lastMigrate    client.MigrateSandboxRequest
		lastRecover    client.RecoverSandboxRequest
		lastExec       client.ExecRequest
		volFiles       = map[string][]byte{}
		deletedForce   string
		deletedSandbox []string
	)
	now := time.Now().UTC().Format(time.RFC3339)
	volPayload := map[string]any{
		"id":                "vol_cli1",
		"name":              "data",
		"backend":           "fake",
		"region":            "us-east-1",
		"credential_source": "managed",
		"state":             "ready",
		"lease_epoch":       2,
		"active_sandbox_id": "sbx_p1",
		"dirty":             false,
		"created_at":        now,
		"updated_at":        now,
	}
	sbxPayload := map[string]any{
		"id":                 "sbx_p1",
		"provider":           "e2b",
		"state":              "running",
		"template":           "python",
		"cpu":                1,
		"memory_mb":          512,
		"timeout_s":          600,
		"workload_type":      "default",
		"metadata":           map[string]string{},
		"strategy":           "priority",
		"created_at":         now,
		"updated_at":         now,
		"expires_at":         time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
		"network":            map[string]string{"egress": "allow"},
		"compute_generation": 2,
		"failover_count":     1,
		"mounts":             []map[string]any{{"volume_id": "vol_cli1", "path": "/workspace", "mode": "rw_exclusive", "lease_epoch": 2}},
		"portability":        map[string]any{"auto_failover": true, "sync_after_exec": true, "checkpoint_before_exec": true, "max_failovers": 5},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/volumes":
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&lastCreateVol)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(volPayload)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"volumes": []any{volPayload}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes/vol_cli1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(volPayload)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/volumes/vol_cli1/sync":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(volPayload)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/volumes/vol_cli1/checkpoints":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "chk_1", "volume_id": "vol_cli1", "name": "cp1", "created_at": now})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes/vol_cli1/checkpoints":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"checkpoints": []any{map[string]any{"id": "chk_1", "volume_id": "vol_cli1", "name": "cp1", "created_at": now}}})
		case r.Method == http.MethodPut && r.URL.Path == "/v1/volumes/vol_cli1/files":
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			volFiles[r.URL.Query().Get("path")] = b
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/volumes/vol_cli1/files":
			if p := r.URL.Query().Get("path"); p != "" {
				mu.Lock()
				b := volFiles[p]
				mu.Unlock()
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(b)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"entries": []any{map[string]any{"path": "notes.txt", "is_dir": false, "size": 5}}})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/volumes/vol_cli1":
			mu.Lock()
			deletedForce = r.URL.Query().Get("force")
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes":
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&lastCreateSbx)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			resp := map[string]any{"cold": false, "routing": map[string]any{"decision_id": "d1", "strategy": "priority", "candidates": []any{}, "attempts": []any{}}}
			for k, v := range sbxPayload {
				resp[k] = v
			}
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sandboxes":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"sandboxes": []any{sbxPayload}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sandboxes/sbx_p1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(sbxPayload)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/sandboxes/sbx_p1":
			mu.Lock()
			deletedSandbox = append(deletedSandbox, "sbx_p1")
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx_p1/migrate":
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&lastMigrate)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sandbox":            sbxPayload,
				"routing":            map[string]any{"decision_id": "d2", "strategy": "cheapest", "candidates": []any{}, "attempts": []any{}},
				"previous_provider":  "docker",
				"compute_generation": 3,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx_p1/recover":
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&lastRecover)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sandbox":      sbxPayload,
				"routing":      map[string]any{"decision_id": "d3", "strategy": "priority", "candidates": []any{}, "attempts": []any{}},
				"volume_dirty": true,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx_p1/exec":
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&lastExec)
			mu.Unlock()
			if lastExec.Cmd == "crash" {
				if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusConflict)
					_, _ = io.WriteString(w, `{"error":{"code":"compute_lost_recovered","message":"lost mid-exec","class":"provider_error","recovery":{"recovered":true,"provider":"daytona","compute_generation":3,"volume_dirty":true,"partial_stdout":"abc"}}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "event: error\ndata: {\"error\":{\"code\":\"compute_lost_recovered\",\"message\":\"lost mid-exec\",\"class\":\"provider_error\",\"recovery\":{\"recovered\":true,\"provider\":\"daytona\",\"compute_generation\":3,\"volume_dirty\":true,\"partial_stdout\":\"abc\"}}}\n\n")
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "event: migrated\ndata: {\"previous_provider\":\"e2b\",\"provider\":\"daytona\",\"compute_generation\":2}\n\n")
			_, _ = io.WriteString(w, "event: retry\ndata: {\"reason\":\"compute_lost\",\"previous_provider\":\"daytona\",\"provider\":\"archil\",\"compute_generation\":3,\"checkpoint_restored\":true}\n\n")
			_, _ = io.WriteString(w, "event: stdout\ndata: {\"data\":\"done\\n\"}\n\n")
			_, _ = io.WriteString(w, "event: exit\ndata: {\"exit_code\":0,\"duration_ms\":10,\"provider\":\"archil\",\"compute_generation\":3,\"recovered\":true}\n\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if code, _, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "auth", "login", "--base-url", srv.URL, "--api-key-stdin", "--no-verify",
	}, "drd_p4_key\n"); code != 0 {
		t.Fatalf("auth login: code=%d err=%q", code, errOut)
	}

	// Volume commands (including `vol` alias).
	if code, out, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "vol", "create", "--name", "data", "--backend", "fake", "-q",
	}, ""); code != 0 || strings.TrimSpace(out) != "vol_cli1" {
		t.Fatalf("vol create: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "ls"}, ""); code != 0 || !strings.Contains(out, "vol_cli1") {
		t.Fatalf("volume ls: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "get", "vol_cli1"}, ""); code != 0 || !strings.Contains(out, "Lease Epoch:") {
		t.Fatalf("volume get: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "sync", "vol_cli1"}, ""); code != 0 || !strings.Contains(out, "vol_cli1") {
		t.Fatalf("volume sync: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "checkpoint", "create", "vol_cli1", "cp1"}, ""); code != 0 || !strings.Contains(out, "cp1") {
		t.Fatalf("volume checkpoint create: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "checkpoint", "ls", "vol_cli1"}, ""); code != 0 || !strings.Contains(out, "chk_1") {
		t.Fatalf("volume checkpoint ls: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "fork", "vol_cli1", "--checkpoint", "cp1", "--name", "forked"}, ""); code != 0 || lastCreateVol.FromVolumeID != "vol_cli1" || lastCreateVol.FromCheckpoint != "cp1" {
		t.Fatalf("volume fork: code=%d req=%+v err=%q", code, lastCreateVol, errOut)
	}
	if code, _, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "files", "write", "vol_cli1", "notes.txt"}, "hello"); code != 0 {
		t.Fatalf("volume files write: code=%d err=%q", code, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "files", "ls", "vol_cli1"}, ""); code != 0 || !strings.Contains(out, "notes.txt") {
		t.Fatalf("volume files ls: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "files", "read", "vol_cli1", "notes.txt"}, ""); code != 0 || out != "hello" {
		t.Fatalf("volume files read: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "volume", "rm", "vol_cli1", "--force"}, ""); code != 0 || deletedForce != "true" {
		t.Fatalf("volume rm --force: code=%d force=%q err=%q", code, deletedForce, errOut)
	}

	// Sandbox create/get/ls with --volume and portability flags.
	if code, out, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "sbx", "create",
		"--volume", "vol_cli1:/workspace:rw_exclusive",
		"--auto-failover", "--sync-after-exec", "--checkpoint-before-exec", "--max-failovers", "5",
	}, ""); code != 0 || !strings.Contains(out, "Generation:") || !strings.Contains(out, "auto_failover") {
		t.Fatalf("sbx create portable: code=%d out=%q err=%q", code, out, errOut)
	}
	if len(lastCreateSbx.Mounts) != 1 || lastCreateSbx.Mounts[0].Mode != client.MountModeRWExclusive || lastCreateSbx.Portability == nil || lastCreateSbx.Portability.MaxFailovers != 5 {
		t.Fatalf("unexpected CreateSandboxRequest: %+v", lastCreateSbx)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "sbx", "ls"}, ""); code != 0 || !strings.Contains(out, "GEN") || !strings.Contains(out, "vol_cli1:/workspace(rw_exclusive)") {
		t.Fatalf("sbx ls: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "sbx", "get", "sbx_p1"}, ""); code != 0 || !strings.Contains(out, "Failovers:") {
		t.Fatalf("sbx get: code=%d out=%q err=%q", code, out, errOut)
	}

	// Invalid --volume format fails cleanly at CLI boundary.
	if code, _, errOut := runCLI(context.Background(), []string{"--config", cfgPath, "sbx", "create", "--volume", "vol_1:relative/path"}, ""); code == 0 || !strings.Contains(errOut, "absolute") {
		t.Fatalf("expected invalid --volume error, got code=%d err=%q", code, errOut)
	}

	// Migrate & recover.
	if code, out, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "sbx", "migrate", "sbx_p1", "--strategy", "cheapest", "--exclude-current=false", "--force",
	}, ""); code != 0 || !strings.Contains(out, "Previous:") || lastMigrate.ExcludeCurrent == nil || *lastMigrate.ExcludeCurrent || !lastMigrate.Force {
		t.Fatalf("sbx migrate: code=%d out=%q req=%+v err=%q", code, out, lastMigrate, errOut)
	}
	if code, out, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "sbx", "recover", "sbx_p1", "--timeout", "600", "--restore-checkpoint", "cp1",
	}, ""); code != 0 || !strings.Contains(out, "Volume Dirty:") || !strings.Contains(out, "true") || lastRecover.RestoreCheckpoint != "cp1" || lastRecover.TimeoutS == nil || *lastRecover.TimeoutS != 600 {
		t.Fatalf("sbx recover: code=%d out=%q req=%+v err=%q", code, out, lastRecover, errOut)
	}

	// Exec --idempotent renders migrated, retry, and recovered notices on stderr.
	if code, out, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "exec", "sbx_p1", "--idempotent", "--", "pytest",
	}, ""); code != 0 || out != "done\n" || !lastExec.Idempotent ||
		!strings.Contains(errOut, "sandbox migrated: e2b -> daytona") ||
		!strings.Contains(errOut, "retrying idempotent exec: daytona -> archil") ||
		!strings.Contains(errOut, "sandbox recovered on archil") {
		t.Fatalf("exec --idempotent: code=%d out=%q err=%q idempotent=%t", code, out, errOut, lastExec.Idempotent)
	}

	// compute_lost_recovered renders recovery details + partial stdout (text & JSON).
	if code, _, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "exec", "sbx_p1", "--", "crash",
	}, ""); code == 0 || !strings.Contains(errOut, "compute_lost_recovered") || !strings.Contains(errOut, "volume_dirty=true") || !strings.Contains(errOut, "Partial stdout:\nabc") {
		t.Fatalf("exec crash: code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "--json", "exec", "sbx_p1", "--", "crash",
	}, ""); code == 0 || !strings.Contains(errOut, `"compute_lost_recovered"`) || !strings.Contains(errOut, `"compute_generation": 3`) {
		t.Fatalf("exec crash --json: code=%d err=%q", code, errOut)
	}

	// `run --volume` forwards mounts/portability and deletes sandbox.
	if code, _, errOut := runCLI(context.Background(), []string{
		"--config", cfgPath, "run", "--volume", "vol_cli1:/workspace:ro", "--auto-failover", "--", "echo ok",
	}, ""); code != 0 || len(deletedSandbox) != 1 || len(lastCreateSbx.Mounts) != 1 || lastCreateSbx.Mounts[0].Mode != client.MountModeRO || lastCreateSbx.Portability == nil || !lastCreateSbx.Portability.AutoFailover {
		t.Fatalf("run --volume: code=%d deleted=%v req=%+v err=%q", code, deletedSandbox, lastCreateSbx, errOut)
	}
}
