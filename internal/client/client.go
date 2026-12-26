package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultRequestTimeout = 60 * time.Second
	DefaultCreateTimeout  = 300 * time.Second
	DefaultCommandTimeout = 60.0
	DefaultRetries        = 2
	MaxExecTimeoutS       = 24 * 60 * 60
	NoLimitExecTimeoutMS  = MaxExecTimeoutS * 1000
)

// Options configures a Druido HTTP client.
type Options struct {
	BaseURL        string
	APIKey         string
	RequestTimeout time.Duration // 0 disables default per-request timeout
	CreateTimeout  time.Duration // 0 disables create timeout
	Retries        int
	HTTPClient     *http.Client
	UserAgent      string
}

// Client is a thin HTTP v1 client for the Druido control plane.
type Client struct {
	baseURL        string
	apiKey         string
	requestTimeout time.Duration
	createTimeout  time.Duration
	retries        int
	httpClient     *http.Client
	userAgent      string
}

func New(opts Options) *Client {
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	ua := opts.UserAgent
	if ua == "" {
		ua = "druido-cli"
	}
	return &Client{
		baseURL:        strings.TrimRight(opts.BaseURL, "/"),
		apiKey:         opts.APIKey,
		requestTimeout: opts.RequestTimeout,
		createTimeout:  opts.CreateTimeout,
		retries:        max(0, opts.Retries),
		httpClient:     hc,
		userAgent:      ua,
	}
}

func SecondsToTimeoutS(sec float64) (int, error) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec <= 0 {
		return 0, &APIError{Code: string(CodeInvalidArgument), Message: "timeout must be a positive number of seconds"}
	}
	return int(math.Ceil(sec)), nil
}

func SecondsToExecTimeoutMS(sec float64) (int, error) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		return 0, &APIError{Code: string(CodeInvalidArgument), Message: "timeout must be a non-negative number of seconds"}
	}
	if sec > MaxExecTimeoutS {
		return 0, &APIError{
			Code:    string(CodeInvalidArgument),
			Message: fmt.Sprintf("timeout must be at most %d seconds (24 hours)", MaxExecTimeoutS),
		}
	}
	if sec == 0 {
		return NoLimitExecTimeoutMS, nil
	}
	return max(1, int(math.Ceil(sec*1000))), nil
}

type requestSpec struct {
	method      string
	path        string
	query       url.Values
	jsonBody    any
	rawBody     io.Reader
	accept      string
	contentType string
	timeout     time.Duration
	noTimeout   bool
	retry       bool
	includeAuth bool
}

func (c *Client) open(ctx context.Context, spec requestSpec) (*http.Response, context.CancelFunc, error) {
	if spec.includeAuth && strings.TrimSpace(c.apiKey) == "" {
		return nil, func() {}, &APIError{
			Code:    string(CodeUnauthorized),
			Message: "Druido API key is required: run `druido auth login`, set DRUIDO_API_KEY, or pass --api-key",
		}
	}

	var payload []byte
	if spec.jsonBody != nil {
		var err error
		payload, err = json.Marshal(spec.jsonBody)
		if err != nil {
			return nil, func() {}, fmt.Errorf("encode request body: %w", err)
		}
	}

	timeout := spec.timeout
	if timeout == 0 && !spec.noTimeout {
		timeout = c.requestTimeout
	}
	reqCtx, cancel := ctx, context.CancelFunc(func() {})
	if !spec.noTimeout && timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, timeout)
	}

	u := c.baseURL + spec.path
	if len(spec.query) > 0 {
		u += "?" + spec.query.Encode()
	}

	maxRetries := 0
	if spec.retry {
		maxRetries = c.retries
	}

	var resp *http.Response
	for attempt := 0; ; attempt++ {
		var body io.Reader
		if payload != nil {
			body = bytes.NewReader(payload)
		} else if spec.rawBody != nil {
			body = spec.rawBody
		}

		req, err := http.NewRequestWithContext(reqCtx, spec.method, u, body)
		if err != nil {
			cancel()
			return nil, func() {}, fmt.Errorf("build request: %w", err)
		}
		if spec.includeAuth {
			req.Header.Set("Authorization", "Bearer "+c.apiKey)
		}
		accept := spec.accept
		if accept == "" {
			accept = "application/json"
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", c.userAgent)
		if spec.contentType != "" {
			req.Header.Set("Content-Type", spec.contentType)
		} else if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err = c.httpClient.Do(req)
		if err == nil {
			break
		}
		// Never retry on context cancellation/deadline or non-GET calls.
		if reqCtx.Err() != nil || attempt >= maxRetries {
			cancel()
			return nil, func() {}, translateTransportErr(ctx, err, timeout)
		}
		delay := time.Duration(math.Min(0.2*math.Pow(2, float64(attempt)), 2.0) * (0.5 + rand.Float64()/2.0) * float64(time.Second))
		timer := time.NewTimer(delay)
		select {
		case <-reqCtx.Done():
			timer.Stop()
			cancel()
			return nil, func() {}, translateTransportErr(ctx, reqCtx.Err(), timeout)
		case <-timer.C:
		}
	}

	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		defer cancel()
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, func() {}, errorFromBody(resp.StatusCode, resp.Status, resp.Header.Get("X-Request-Id"), bodyBytes)
	}
	return resp, cancel, nil
}

func translateTransportErr(parentCtx context.Context, err error, timeout time.Duration) error {
	if parentCtx.Err() != nil {
		return parentCtx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &APIError{
			Code:    "request_timeout",
			Message: fmt.Sprintf("request timed out after %s", timeout),
			Err:     err,
		}
	}
	return &APIError{
		Code:    "network_error",
		Message: fmt.Sprintf("network error: %v", err),
		Err:     err,
	}
}

func (c *Client) doJSON(ctx context.Context, spec requestSpec, out any) error {
	resp, cancel, err := c.open(ctx, spec)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	defer cancel()

	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return &APIError{
			Code:       string(CodeInternal),
			Message:    fmt.Sprintf("decode response JSON: %v", err),
			StatusCode: resp.StatusCode,
			RequestID:  resp.Header.Get("X-Request-Id"),
			Err:        err,
		}
	}
	return nil
}

func sandboxPath(id string) string {
	return "/v1/sandboxes/" + url.PathEscape(id)
}

func volumePath(id string) string {
	return "/v1/volumes/" + url.PathEscape(id)
}

func ignoreNotFound(err error, code ServerErrorCode) error {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.Code == string(code) || (apiErr.StatusCode == http.StatusNotFound && apiErr.Code == "")) {
		return nil
	}
	return err
}

func (c *Client) Health(ctx context.Context) (HealthStatus, error) {
	var out HealthStatus
	err := c.doJSON(ctx, requestSpec{
		method: http.MethodGet,
		path:   "/healthz",
		retry:  true,
	}, &out)
	return out, err
}

func (c *Client) CreateSandbox(ctx context.Context, req CreateSandboxRequest) (CreateSandboxResponse, error) {
	var out CreateSandboxResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        "/v1/sandboxes",
		jsonBody:    req,
		timeout:     c.createTimeout,
		noTimeout:   c.createTimeout <= 0,
		includeAuth: true,
	}, &out)
	if err != nil {
		return CreateSandboxResponse{}, err
	}

	if req.Network != nil && req.Network.Egress == EgressNone && out.Network.Egress != EgressNone {
		// Fail closed: destroy the sandbox if the server ignored network.egress="none".
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_ = c.DeleteSandbox(cleanupCtx, out.ID, true)
		cancel()
		return CreateSandboxResponse{}, &APIError{
			Code: string(CodeUnsupported),
			Message: fmt.Sprintf(
				"server ignored network.egress \"none\" (sandbox %s reports %q); the sandbox was deleted. Upgrade the Druido server.",
				out.ID, out.Network.Egress,
			),
		}
	}
	return out, nil
}

func (c *Client) GetSandbox(ctx context.Context, id string) (Sandbox, error) {
	var out Sandbox
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        sandboxPath(id),
		retry:       true,
		includeAuth: true,
	}, &out)
	return out, err
}

type ListSandboxesOptions struct {
	State    SandboxState
	Provider string
	Limit    int
}

func (c *Client) ListSandboxes(ctx context.Context, opts ListSandboxesOptions) ([]Sandbox, error) {
	q := url.Values{}
	if opts.State != "" {
		q.Set("state", string(opts.State))
	}
	if opts.Provider != "" {
		q.Set("provider", opts.Provider)
	}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	var out ListSandboxesResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        "/v1/sandboxes",
		query:       q,
		retry:       true,
		includeAuth: true,
	}, &out)
	return out.Sandboxes, err
}

func (c *Client) SetSandboxTimeout(ctx context.Context, id string, timeoutSeconds float64) (Sandbox, error) {
	ts, err := SecondsToTimeoutS(timeoutSeconds)
	if err != nil {
		return Sandbox{}, err
	}
	var out Sandbox
	err = c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        sandboxPath(id) + "/timeout",
		jsonBody:    map[string]int{"timeout_s": ts},
		includeAuth: true,
	}, &out)
	return out, err
}

func (c *Client) DeleteSandbox(ctx context.Context, id string, missingOK bool) error {
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodDelete,
		path:        sandboxPath(id),
		includeAuth: true,
	}, nil)
	if missingOK {
		return ignoreNotFound(err, CodeSandboxNotFound)
	}
	return err
}

func (c *Client) MigrateSandbox(ctx context.Context, id string, req MigrateSandboxRequest) (MigrateSandboxResponse, error) {
	var out MigrateSandboxResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        sandboxPath(id) + "/migrate",
		jsonBody:    req,
		timeout:     c.createTimeout,
		noTimeout:   c.createTimeout <= 0,
		includeAuth: true,
	}, &out)
	return out, err
}

func (c *Client) RecoverSandbox(ctx context.Context, id string, req RecoverSandboxRequest) (RecoverSandboxResponse, error) {
	var out RecoverSandboxResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        sandboxPath(id) + "/recover",
		jsonBody:    req,
		timeout:     c.createTimeout,
		noTimeout:   c.createTimeout <= 0,
		includeAuth: true,
	}, &out)
	return out, err
}

// ExecOptions configures command execution.
type ExecOptions struct {
	Cmd        string
	Shell      CommandShell
	Env        map[string]string
	Cwd        string
	Timeout    *float64 // seconds; nil = 60s default, 0 = no limit (24h)
	Label      string
	Idempotent bool
	OnMigrated func(ExecMigratedEvent)
	OnRetry    func(ExecRetryEvent)
}

func (c *Client) prepareExecRequest(opts ExecOptions) (ExecRequest, time.Duration, bool, error) {
	shell := opts.Shell
	if shell == "" {
		shell = ShellAuto
	}
	timeoutSec := DefaultCommandTimeout
	if opts.Timeout != nil {
		timeoutSec = *opts.Timeout
	}
	ms, err := SecondsToExecTimeoutMS(timeoutSec)
	if err != nil {
		return ExecRequest{}, 0, false, err
	}
	req := ExecRequest{
		Cmd:        opts.Cmd,
		Shell:      shell,
		Env:        opts.Env,
		Cwd:        opts.Cwd,
		TimeoutMS:  &ms,
		Label:      opts.Label,
		Idempotent: opts.Idempotent,
	}
	if timeoutSec == 0 || c.requestTimeout <= 0 {
		return req, 0, true, nil
	}
	return req, time.Duration(ms)*time.Millisecond + c.requestTimeout, false, nil
}

// Exec runs a command in collected JSON mode.
func (c *Client) Exec(ctx context.Context, id string, opts ExecOptions) (ExecResult, error) {
	req, deadline, noTimeout, err := c.prepareExecRequest(opts)
	if err != nil {
		return ExecResult{}, err
	}
	var out ExecResult
	err = c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        sandboxPath(id) + "/exec",
		jsonBody:    req,
		timeout:     deadline,
		noTimeout:   noTimeout,
		includeAuth: true,
	}, &out)
	return out, err
}

// ExecStream runs a command over SSE, writing stdout/stderr chunks to stdoutW/stderrW
// (if non-nil) as they arrive and returning the full ExecResult.
func (c *Client) ExecStream(ctx context.Context, id string, opts ExecOptions, stdoutW, stderrW io.Writer) (ExecResult, error) {
	req, deadline, noTimeout, err := c.prepareExecRequest(opts)
	if err != nil {
		return ExecResult{}, err
	}
	resp, cancel, err := c.open(ctx, requestSpec{
		method:      http.MethodPost,
		path:        sandboxPath(id) + "/exec",
		jsonBody:    req,
		accept:      "text/event-stream",
		timeout:     deadline,
		noTimeout:   noTimeout,
		includeAuth: true,
	})
	if err != nil {
		return ExecResult{}, err
	}
	defer resp.Body.Close()
	defer cancel()

	requestID := resp.Header.Get("X-Request-Id")
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		var out ExecResult
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			return ExecResult{}, &APIError{
				Code:       "stream_error",
				Message:    fmt.Sprintf("decode exec JSON fallback: %v", err),
				StatusCode: resp.StatusCode,
				RequestID:  requestID,
				Err:        err,
			}
		}
		if out.Stdout != "" && stdoutW != nil {
			if _, err := io.WriteString(stdoutW, out.Stdout); err != nil {
				return ExecResult{}, err
			}
		}
		if out.Stderr != "" && stderrW != nil {
			if _, err := io.WriteString(stderrW, out.Stderr); err != nil {
				return ExecResult{}, err
			}
		}
		return out, nil
	}

	parser := NewSSEParser()
	var stdoutBuf, stderrBuf strings.Builder
	buf := make([]byte, 4096)

	dispatch := func(events []SSEEvent) (*ExecResult, error) {
		for _, ev := range events {
			switch ev.Event {
			case "stdout", "stderr":
				var p struct {
					Data *string `json:"data"`
				}
				if err := json.Unmarshal([]byte(ev.Data), &p); err != nil || p.Data == nil {
					return nil, &APIError{
						Code:      "stream_error",
						Message:   fmt.Sprintf("malformed %s event from server", ev.Event),
						RequestID: requestID,
					}
				}
				dst, w := &stdoutBuf, stdoutW
				if ev.Event == "stderr" {
					dst, w = &stderrBuf, stderrW
				}
				dst.WriteString(*p.Data)
				if w != nil {
					if _, err := io.WriteString(w, *p.Data); err != nil {
						return nil, err
					}
				}
			case "migrated":
				var p ExecMigratedEvent
				if err := json.Unmarshal([]byte(ev.Data), &p); err != nil || p.Provider == "" || p.ComputeGeneration <= 0 {
					return nil, &APIError{
						Code:      "stream_error",
						Message:   "malformed migrated event from server",
						RequestID: requestID,
					}
				}
				if opts.OnMigrated != nil {
					opts.OnMigrated(p)
				}
			case "retry":
				var p ExecRetryEvent
				if err := json.Unmarshal([]byte(ev.Data), &p); err != nil || p.Provider == "" || p.ComputeGeneration <= 0 {
					return nil, &APIError{
						Code:      "stream_error",
						Message:   "malformed retry event from server",
						RequestID: requestID,
					}
				}
				if opts.OnRetry != nil {
					opts.OnRetry(p)
				}
			case "exit":
				var p struct {
					ExitCode          *int     `json:"exit_code"`
					DurationMS        *float64 `json:"duration_ms"`
					Provider          string   `json:"provider"`
					ComputeGeneration int      `json:"compute_generation"`
					Recovered         bool     `json:"recovered"`
				}
				if err := json.Unmarshal([]byte(ev.Data), &p); err != nil || p.ExitCode == nil || p.DurationMS == nil {
					return nil, &APIError{
						Code:      "stream_error",
						Message:   "malformed exit event from server",
						RequestID: requestID,
					}
				}
				return &ExecResult{
					Stdout:            stdoutBuf.String(),
					Stderr:            stderrBuf.String(),
					ExitCode:          *p.ExitCode,
					DurationMS:        *p.DurationMS,
					Provider:          p.Provider,
					ComputeGeneration: p.ComputeGeneration,
					Recovered:         p.Recovered,
				}, nil
			case "error":
				return nil, errorFromBody(0, "", requestID, []byte(ev.Data))
			}
		}
		return nil, nil
	}

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			res, err := dispatch(parser.Push(buf[:n]))
			if err != nil {
				return ExecResult{}, err
			}
			if res != nil {
				return *res, nil
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				res, err := dispatch(parser.End())
				if err != nil {
					return ExecResult{}, err
				}
				if res != nil {
					return *res, nil
				}
				return ExecResult{}, &APIError{
					Code:      "stream_error",
					Message:   "stream ended before the command finished",
					RequestID: requestID,
				}
			}
			return ExecResult{}, translateTransportErr(ctx, readErr, deadline)
		}
	}
}

func (c *Client) openFileStream(ctx context.Context, path string, q url.Values) (io.ReadCloser, error) {
	resp, _, err := c.open(ctx, requestSpec{
		method:      http.MethodGet,
		path:        path,
		query:       q,
		accept:      "application/octet-stream",
		noTimeout:   true, // caller controls stream lifetime via ctx
		retry:       true,
		includeAuth: true,
	})
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (c *Client) putFileStream(ctx context.Context, path string, q url.Values, data io.Reader) error {
	return c.doJSON(ctx, requestSpec{
		method:      http.MethodPut,
		path:        path,
		query:       q,
		rawBody:     data,
		contentType: "application/octet-stream",
		includeAuth: true,
	}, nil)
}

// ReadFile opens a sandbox file as a streaming io.ReadCloser.
func (c *Client) ReadFile(ctx context.Context, id, remotePath, label string) (io.ReadCloser, error) {
	q := url.Values{"path": {remotePath}}
	if label != "" {
		q.Set("label", label)
	}
	return c.openFileStream(ctx, sandboxPath(id)+"/files", q)
}

// WriteFile uploads content to remotePath in the sandbox. Never retried.
func (c *Client) WriteFile(ctx context.Context, id, remotePath, label string, data io.Reader) error {
	q := url.Values{"path": {remotePath}}
	if label != "" {
		q.Set("label", label)
	}
	return c.putFileStream(ctx, sandboxPath(id)+"/files", q, data)
}

func (c *Client) CreateVolume(ctx context.Context, req CreateVolumeRequest) (Volume, error) {
	var out Volume
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        "/v1/volumes",
		jsonBody:    req,
		timeout:     c.createTimeout,
		noTimeout:   c.createTimeout <= 0,
		includeAuth: true,
	}, &out)
	return out, err
}

type ListVolumesOptions struct {
	Backend string
	State   VolumeState
	Limit   int
}

func (c *Client) ListVolumes(ctx context.Context, opts ListVolumesOptions) ([]Volume, error) {
	q := url.Values{}
	if opts.Backend != "" {
		q.Set("backend", opts.Backend)
	}
	if opts.State != "" {
		q.Set("state", string(opts.State))
	}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	var out ListVolumesResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        "/v1/volumes",
		query:       q,
		retry:       true,
		includeAuth: true,
	}, &out)
	return out.Volumes, err
}

func (c *Client) GetVolume(ctx context.Context, id string) (Volume, error) {
	var out Volume
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        volumePath(id),
		retry:       true,
		includeAuth: true,
	}, &out)
	return out, err
}

func (c *Client) DeleteVolume(ctx context.Context, id string, force, missingOK bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "true")
	}
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodDelete,
		path:        volumePath(id),
		query:       q,
		includeAuth: true,
	}, nil)
	if missingOK {
		return ignoreNotFound(err, CodeVolumeNotFound)
	}
	return err
}

func (c *Client) SyncVolume(ctx context.Context, id string) (Volume, error) {
	var out Volume
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        volumePath(id) + "/sync",
		includeAuth: true,
	}, &out)
	return out, err
}

func (c *Client) CreateVolumeCheckpoint(ctx context.Context, id, name string) (VolumeCheckpoint, error) {
	var out VolumeCheckpoint
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodPost,
		path:        volumePath(id) + "/checkpoints",
		jsonBody:    CreateCheckpointRequest{Name: name},
		includeAuth: true,
	}, &out)
	return out, err
}

func (c *Client) ListVolumeCheckpoints(ctx context.Context, id string) ([]VolumeCheckpoint, error) {
	var out ListVolumeCheckpointsResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        volumePath(id) + "/checkpoints",
		retry:       true,
		includeAuth: true,
	}, &out)
	return out.Checkpoints, err
}

func (c *Client) ListVolumeFiles(ctx context.Context, id, dir string) ([]VolumeFileEntry, error) {
	q := url.Values{}
	if dir != "" {
		q.Set("dir", dir)
	}
	var out ListVolumeFilesResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        volumePath(id) + "/files",
		query:       q,
		retry:       true,
		includeAuth: true,
	}, &out)
	return out.Entries, err
}

func (c *Client) ReadVolumeFile(ctx context.Context, id, remotePath string) (io.ReadCloser, error) {
	return c.openFileStream(ctx, volumePath(id)+"/files", url.Values{"path": {remotePath}})
}

func (c *Client) WriteVolumeFile(ctx context.Context, id, remotePath string, data io.Reader) error {
	return c.putFileStream(ctx, volumePath(id)+"/files", url.Values{"path": {remotePath}}, data)
}

func (c *Client) ListProviders(ctx context.Context, windowSeconds *int) (ProvidersResponse, error) {
	q := url.Values{}
	if windowSeconds != nil {
		q.Set("window_s", strconv.Itoa(*windowSeconds))
	}
	var out ProvidersResponse
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        "/v1/providers",
		query:       q,
		retry:       true,
		includeAuth: true,
	}, &out)
	return out, err
}

type GetStatsOptions struct {
	Since   *time.Time
	Until   *time.Time
	GroupBy *[]GroupByDimension // non-nil empty slice sends `group_by=`
}

func (c *Client) GetStats(ctx context.Context, opts GetStatsOptions) (StatsReport, error) {
	q := url.Values{}
	if opts.Since != nil {
		q.Set("since", opts.Since.UTC().Format(time.RFC3339))
	}
	if opts.Until != nil {
		q.Set("until", opts.Until.UTC().Format(time.RFC3339))
	}
	if opts.GroupBy != nil {
		parts := make([]string, len(*opts.GroupBy))
		for i, d := range *opts.GroupBy {
			parts[i] = string(d)
		}
		q.Set("group_by", strings.Join(parts, ","))
	}
	var out StatsReport
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        "/v1/stats",
		query:       q,
		retry:       true,
		includeAuth: true,
	}, &out)
	return out, err
}
