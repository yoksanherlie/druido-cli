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
	MaxWindowS            = 31_622_400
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
	retries := opts.Retries
	if retries < 0 {
		retries = 0
	}
	return &Client{
		baseURL:        strings.TrimRight(opts.BaseURL, "/"),
		apiKey:         opts.APIKey,
		requestTimeout: opts.RequestTimeout,
		createTimeout:  opts.CreateTimeout,
		retries:        retries,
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
	ms := int(math.Ceil(sec * 1000))
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

func ValidateWindowS(window int) (int, error) {
	if window < 1 || window > MaxWindowS {
		return 0, &APIError{
			Code:    string(CodeInvalidArgument),
			Message: fmt.Sprintf("window must be between 1 and %d seconds", MaxWindowS),
		}
	}
	return window, nil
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

func (c *Client) withDeadline(ctx context.Context, timeout time.Duration, noTimeout bool) (context.Context, context.CancelFunc) {
	if noTimeout || timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

func (c *Client) buildURL(path string, query url.Values) string {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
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
	reqCtx, cancel := c.withDeadline(ctx, timeout, spec.noTimeout)

	u := c.buildURL(spec.path, spec.query)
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
			return nil, func() {}, translateTransportErr(ctx, reqCtx, err, timeout)
		}
		delay := backoffDuration(attempt)
		timer := time.NewTimer(delay)
		select {
		case <-reqCtx.Done():
			timer.Stop()
			cancel()
			return nil, func() {}, translateTransportErr(ctx, reqCtx, reqCtx.Err(), timeout)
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

func backoffDuration(attempt int) time.Duration {
	base := math.Min(0.2*math.Pow(2, float64(attempt)), 2.0)
	jitter := 0.5 + rand.Float64()/2.0
	return time.Duration(base * jitter * float64(time.Second))
}

func translateTransportErr(parentCtx, reqCtx context.Context, err error, timeout time.Duration) error {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	if parentCtx.Err() != nil {
		return parentCtx.Err()
	}
	if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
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

func (c *Client) Health(ctx context.Context) (HealthStatus, error) {
	var out HealthStatus
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodGet,
		path:        "/healthz",
		retry:       true,
		includeAuth: false,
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
		retry:       false,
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
		if opts.Limit > 1000 {
			return nil, &APIError{Code: string(CodeInvalidArgument), Message: "limit must be between 1 and 1000"}
		}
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
		retry:       false,
		includeAuth: true,
	}, &out)
	return out, err
}

func (c *Client) DeleteSandbox(ctx context.Context, id string, missingOK bool) error {
	err := c.doJSON(ctx, requestSpec{
		method:      http.MethodDelete,
		path:        sandboxPath(id),
		retry:       false,
		includeAuth: true,
	}, nil)
	if err != nil && missingOK && IsSandboxNotFound(err) {
		return nil
	}
	return err
}

// ExecOptions configures command execution.
type ExecOptions struct {
	Cmd     string
	Shell   CommandShell
	Env     map[string]string
	Cwd     string
	Timeout *float64 // seconds; nil = 60s default, 0 = no limit (24h)
	Label   string
}

func (c *Client) prepareExecRequest(opts ExecOptions) (ExecRequest, time.Duration, bool, error) {
	if strings.TrimSpace(opts.Cmd) == "" {
		return ExecRequest{}, 0, false, &APIError{Code: string(CodeInvalidArgument), Message: "cmd must be non-empty"}
	}
	shell := opts.Shell
	if shell == "" {
		shell = ShellAuto
	}
	switch shell {
	case ShellAuto, ShellSh, ShellBash:
	default:
		return ExecRequest{}, 0, false, &APIError{
			Code:    string(CodeInvalidArgument),
			Message: fmt.Sprintf("shell must be auto, sh, or bash; got %q", shell),
		}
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
		Cmd:       opts.Cmd,
		Shell:     shell,
		Env:       opts.Env,
		Cwd:       opts.Cwd,
		TimeoutMS: &ms,
		Label:     opts.Label,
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
		retry:       false,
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
		retry:       false,
		includeAuth: true,
	})
	if err != nil {
		return ExecResult{}, err
	}
	defer resp.Body.Close()
	defer cancel()

	requestID := resp.Header.Get("X-Request-Id")
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		// Graceful fallback if an intermediary returned collected JSON.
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

	handleEvent := func(ev SSEEvent) (*ExecResult, error) {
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
			if ev.Event == "stdout" {
				stdoutBuf.WriteString(*p.Data)
				if stdoutW != nil {
					if _, err := io.WriteString(stdoutW, *p.Data); err != nil {
						return nil, err
					}
				}
			} else {
				stderrBuf.WriteString(*p.Data)
				if stderrW != nil {
					if _, err := io.WriteString(stderrW, *p.Data); err != nil {
						return nil, err
					}
				}
			}
		case "exit":
			var p struct {
				ExitCode   *int     `json:"exit_code"`
				DurationMS *float64 `json:"duration_ms"`
			}
			if err := json.Unmarshal([]byte(ev.Data), &p); err != nil || p.ExitCode == nil || p.DurationMS == nil {
				return nil, &APIError{
					Code:      "stream_error",
					Message:   "malformed exit event from server",
					RequestID: requestID,
				}
			}
			return &ExecResult{
				Stdout:     stdoutBuf.String(),
				Stderr:     stderrBuf.String(),
				ExitCode:   *p.ExitCode,
				DurationMS: *p.DurationMS,
			}, nil
		case "error":
			return nil, errorFromBody(0, "", requestID, []byte(ev.Data))
		}
		return nil, nil
	}

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			for _, ev := range parser.Push(buf[:n]) {
				res, err := handleEvent(ev)
				if err != nil {
					return ExecResult{}, err
				}
				if res != nil {
					return *res, nil
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				for _, ev := range parser.End() {
					res, err := handleEvent(ev)
					if err != nil {
						return ExecResult{}, err
					}
					if res != nil {
						return *res, nil
					}
				}
				return ExecResult{}, &APIError{
					Code:      "stream_error",
					Message:   "stream ended before the command finished",
					RequestID: requestID,
				}
			}
			return ExecResult{}, translateTransportErr(ctx, ctx, readErr, deadline)
		}
	}
}

type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelReadCloser) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

// ReadFile opens a sandbox file as a streaming io.ReadCloser.
func (c *Client) ReadFile(ctx context.Context, id, remotePath, label string) (io.ReadCloser, error) {
	if remotePath == "" {
		return nil, &APIError{Code: string(CodeInvalidArgument), Message: "path must be non-empty"}
	}
	q := url.Values{"path": {remotePath}}
	if label != "" {
		q.Set("label", label)
	}
	resp, cancel, err := c.open(ctx, requestSpec{
		method:      http.MethodGet,
		path:        sandboxPath(id) + "/files",
		query:       q,
		accept:      "application/octet-stream",
		noTimeout:   true, // caller controls stream lifetime via ctx
		retry:       true,
		includeAuth: true,
	})
	if err != nil {
		return nil, err
	}
	return &cancelReadCloser{ReadCloser: resp.Body, cancel: cancel}, nil
}

// WriteFile uploads content to remotePath in the sandbox. Never retried.
func (c *Client) WriteFile(ctx context.Context, id, remotePath, label string, data io.Reader) error {
	if remotePath == "" {
		return &APIError{Code: string(CodeInvalidArgument), Message: "path must be non-empty"}
	}
	q := url.Values{"path": {remotePath}}
	if label != "" {
		q.Set("label", label)
	}
	return c.doJSON(ctx, requestSpec{
		method:      http.MethodPut,
		path:        sandboxPath(id) + "/files",
		query:       q,
		rawBody:     data,
		contentType: "application/octet-stream",
		retry:       false,
		includeAuth: true,
	}, nil)
}

func (c *Client) ListProviders(ctx context.Context, windowSeconds *int) (ProvidersResponse, error) {
	q := url.Values{}
	if windowSeconds != nil {
		w, err := ValidateWindowS(*windowSeconds)
		if err != nil {
			return ProvidersResponse{}, err
		}
		q.Set("window_s", strconv.Itoa(w))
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
