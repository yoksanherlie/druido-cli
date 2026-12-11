package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const defaultTestAPIKey = "drd_cli_integration_test"

type testTarget struct {
	baseURL  string
	apiKey   string
	provider string
	cliBin   string
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen free port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func setupTarget(t *testing.T) testTarget {
	t.Helper()

	provider := os.Getenv("DRUIDO_TEST_PROVIDER")
	if provider == "" {
		provider = "fake"
	}

	cliBin := filepath.Join(t.TempDir(), "druido")
	buildCLI := exec.Command("go", "build", "-o", cliBin, "./cmd/druido")
	buildCLI.Dir = filepath.Join("..", "..")
	if out, err := buildCLI.CombinedOutput(); err != nil {
		t.Fatalf("build druido CLI: %v\n%s", err, string(out))
	}

	if baseURL := strings.TrimRight(os.Getenv("DRUIDO_TEST_BASE_URL"), "/"); baseURL != "" {
		key := os.Getenv("DRUIDO_TEST_API_KEY")
		if key == "" {
			key = defaultTestAPIKey
		}
		return testTarget{baseURL: baseURL, apiKey: key, provider: provider, cliBin: cliBin}
	}

	serverRepo := os.Getenv("DRUIDO_SERVER_REPO")
	if serverRepo == "" {
		t.Skip("set DRUIDO_TEST_BASE_URL (+ DRUIDO_TEST_API_KEY) or DRUIDO_SERVER_REPO to run CLI integration tests")
	}

	srvBin := filepath.Join(t.TempDir(), "druido-server")
	buildSrv := exec.Command("go", "build", "-o", srvBin, "./cmd/druido")
	buildSrv.Dir = serverRepo
	if out, err := buildSrv.CombinedOutput(); err != nil {
		t.Fatalf("build druido server: %v\n%s", err, string(out))
	}

	port := freePort(t)
	addr := "127.0.0.1:" + itoa(port)
	baseURL := "http://" + addr

	var srvLogs bytes.Buffer
	proc := exec.Command(srvBin, "serve")
	proc.Dir = serverRepo
	proc.Stdout = &srvLogs
	proc.Stderr = &srvLogs
	proc.Env = append(os.Environ(),
		"DRUIDO_DEV_API_KEY="+defaultTestAPIKey,
		"DRUIDO_ADDR="+addr,
		"DRUIDO_STORE=memory",
		"DRUIDO_PROVIDERS="+provider,
		"DRUIDO_LOG_LEVEL=warn",
	)
	if err := proc.Start(); err != nil {
		t.Fatalf("start druido server: %v", err)
	}
	t.Cleanup(func() {
		if proc.Process != nil {
			_ = proc.Process.Signal(os.Interrupt)
			done := make(chan error, 1)
			go func() { done <- proc.Wait() }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = proc.Process.Kill()
				<-done
			}
		}
	})

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return testTarget{baseURL: baseURL, apiKey: defaultTestAPIKey, provider: provider, cliBin: cliBin}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("druido server did not become healthy at %s:\n%s", baseURL, srvLogs.String())
	return testTarget{}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

func (tgt testTarget) run(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	fullArgs := append([]string{
		"--base-url", tgt.baseURL,
		"--api-key", tgt.apiKey,
		"--config", filepath.Join(t.TempDir(), "config.yaml"),
	}, args...)
	cmd := exec.Command(tgt.cliBin, fullArgs...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	if err == nil {
		return 0, out.String(), errOut.String()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), out.String(), errOut.String()
	}
	t.Fatalf("exec %v: %v", fullArgs, err)
	return -1, "", ""
}

func TestCLIEndToEndAgainstServer(t *testing.T) {
	tgt := setupTarget(t)

	// 1. Health
	code, out, errOut := tgt.run(t, "", "health", "--json")
	if code != 0 || !strings.Contains(out, `"ok"`) {
		t.Fatalf("health: code=%d out=%q err=%q", code, out, errOut)
	}

	// 2. Create sandbox (-q)
	code, out, errOut = tgt.run(t, "", "sandbox", "create", "--timeout", "120", "--provider", tgt.provider, "--env", "GREETING=hello", "--meta", "suite=cli-it", "-q")
	if code != 0 {
		t.Fatalf("sandbox create: code=%d out=%q err=%q", code, out, errOut)
	}
	sbxID := strings.TrimSpace(out)
	if !strings.HasPrefix(sbxID, "sbx_") {
		t.Fatalf("unexpected sandbox ID: %q", sbxID)
	}
	t.Cleanup(func() {
		tgt.run(t, "", "sandbox", "delete", sbxID, "--missing-ok")
	})

	// 3. Exec (SSE streamed) + non-zero exit code forwarding
	code, out, errOut = tgt.run(t, "", "exec", sbxID, "--env", "WHO=cli", "--cwd", "/tmp", "--", `echo "$GREETING $WHO"; pwd`)
	if code != 0 || out != "hello cli\n/tmp\n" {
		t.Fatalf("exec: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = tgt.run(t, "", "exec", sbxID, "--", "echo partial; echo oops >&2; exit 4")
	if code != 4 || out != "partial\n" || errOut != "oops\n" {
		t.Fatalf("exec exit 4: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. Files write (stdin) & read (stdout)
	code, _, errOut = tgt.run(t, "héllo 👋\n", "files", "write", sbxID, "/tmp/cli/greet.txt", "--label", "upload")
	if code != 0 {
		t.Fatalf("files write: code=%d err=%q", code, errOut)
	}
	code, out, errOut = tgt.run(t, "", "files", "read", sbxID, "/tmp/cli/greet.txt", "--label", "download")
	if code != 0 || out != "héllo 👋\n" {
		t.Fatalf("files read: code=%d out=%q err=%q", code, out, errOut)
	}

	// 5. Sandbox timeout, get, list
	code, _, errOut = tgt.run(t, "", "sandbox", "timeout", sbxID, "600")
	if code != 0 {
		t.Fatalf("sandbox timeout: code=%d err=%q", code, errOut)
	}
	code, out, errOut = tgt.run(t, "", "sandbox", "get", sbxID, "--json")
	if code != 0 || !strings.Contains(out, `"timeout_s": 600`) {
		t.Fatalf("sandbox get: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = tgt.run(t, "", "sandbox", "ls", "--state", "running", "-q")
	if code != 0 || !strings.Contains(out, sbxID) {
		t.Fatalf("sandbox ls: code=%d out=%q err=%q", code, out, errOut)
	}

	// 6. Ephemeral `druido run` creates, runs, and cleans up
	code, out, errOut = tgt.run(t, "", "run", "--provider", tgt.provider, "--json", "--", "echo ephemeral")
	if code != 0 {
		t.Fatalf("druido run: code=%d out=%q err=%q", code, out, errOut)
	}
	var runOut struct {
		SandboxID string `json:"sandbox_id"`
		Result    struct {
			Stdout   string `json:"stdout"`
			ExitCode int    `json:"exit_code"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &runOut); err != nil {
		t.Fatalf("decode run JSON: %v\n%s", err, out)
	}
	if runOut.Result.Stdout != "ephemeral\n" || runOut.Result.ExitCode != 0 {
		t.Fatalf("unexpected run output: %+v", runOut)
	}
	code, out, _ = tgt.run(t, "", "sandbox", "get", runOut.SandboxID, "--json")
	if code != 0 || !strings.Contains(out, `"state": "ended"`) {
		t.Fatalf("expected ephemeral sandbox %s to be ended, got code=%d out=%q", runOut.SandboxID, code, out)
	}

	// 7. Providers & stats
	code, out, errOut = tgt.run(t, "", "providers", "--window", "3600", "--json")
	if code != 0 || !strings.Contains(out, tgt.provider) {
		t.Fatalf("providers: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = tgt.run(t, "", "stats", "--group-by", "", "--json")
	if code != 0 || !strings.Contains(out, `"group_by": []`) {
		t.Fatalf("stats: code=%d out=%q err=%q", code, out, errOut)
	}

	// 8. Delete sandbox
	code, _, errOut = tgt.run(t, "", "sandbox", "rm", sbxID)
	if code != 0 {
		t.Fatalf("sandbox rm: code=%d err=%q", code, errOut)
	}
}
