package client

import "time"

// OpenAPI enum types (verified against spec/openapi.yaml in spec_check_test.go).

type ErrorClass string

const (
	ErrorClassProviderError ErrorClass = "provider_error"
	ErrorClassTimeout       ErrorClass = "timeout"
	ErrorClassRouterError   ErrorClass = "router_error"
	ErrorClassUserError     ErrorClass = "user_error"
)

var AllErrorClasses = []ErrorClass{
	ErrorClassProviderError,
	ErrorClassTimeout,
	ErrorClassRouterError,
	ErrorClassUserError,
}

type RoutingStrategy string

const (
	StrategyPriority RoutingStrategy = "priority"
	StrategyCheapest RoutingStrategy = "cheapest"
	StrategyFastest  RoutingStrategy = "fastest"
	StrategyReliable RoutingStrategy = "reliable"
)

var AllRoutingStrategies = []RoutingStrategy{
	StrategyPriority,
	StrategyCheapest,
	StrategyFastest,
	StrategyReliable,
}

type SandboxState string

const (
	StateRunning SandboxState = "running"
	StateStopped SandboxState = "stopped"
	StateEnded   SandboxState = "ended"
)

var AllSandboxStates = []SandboxState{
	StateRunning,
	StateStopped,
	StateEnded,
}

type SizeFit string

const (
	SizeFitDemote SizeFit = "demote"
	SizeFitStrict SizeFit = "strict"
	SizeFitOff    SizeFit = "off"
)

var AllSizeFits = []SizeFit{
	SizeFitDemote,
	SizeFitStrict,
	SizeFitOff,
}

type SizeSource string

const (
	SizeSourceRequest  SizeSource = "request"
	SizeSourceProvider SizeSource = "provider"
	SizeSourceConfig   SizeSource = "config"
	SizeSourceAssumed  SizeSource = "assumed"
)

var AllSizeSources = []SizeSource{
	SizeSourceRequest,
	SizeSourceProvider,
	SizeSourceConfig,
	SizeSourceAssumed,
}

type NetworkEgress string

const (
	EgressAllow NetworkEgress = "allow"
	EgressNone  NetworkEgress = "none"
)

var AllNetworkEgress = []NetworkEgress{
	EgressAllow,
	EgressNone,
}

type EndReason string

const (
	EndReasonDeleted     EndReason = "deleted"
	EndReasonExpired     EndReason = "expired"
	EndReasonUnreachable EndReason = "unreachable"
	EndReasonLost        EndReason = "lost"
)

var AllEndReasons = []EndReason{
	EndReasonDeleted,
	EndReasonExpired,
	EndReasonUnreachable,
	EndReasonLost,
}

type CommandShell string

const (
	ShellSh   CommandShell = "sh"
	ShellBash CommandShell = "bash"
	ShellAuto CommandShell = "auto"
)

var AllCommandShells = []CommandShell{
	ShellSh,
	ShellBash,
	ShellAuto,
}

type OpType string

const (
	OpCreate     OpType = "create"
	OpExec       OpType = "exec"
	OpReadFile   OpType = "read_file"
	OpWriteFile  OpType = "write_file"
	OpSetTimeout OpType = "set_timeout"
	OpStatus     OpType = "status"
	OpDestroy    OpType = "destroy"
)

var AllOpTypes = []OpType{
	OpCreate,
	OpExec,
	OpReadFile,
	OpWriteFile,
	OpSetTimeout,
	OpStatus,
	OpDestroy,
}

type ColdWarmOp string

const (
	ColdWarmOpCreate ColdWarmOp = "create"
	ColdWarmOpExec   ColdWarmOp = "exec"
)

var AllColdWarmOps = []ColdWarmOp{
	ColdWarmOpCreate,
	ColdWarmOpExec,
}

type GroupByDimension string

const (
	GroupByProvider     GroupByDimension = "provider"
	GroupByRegion       GroupByDimension = "region"
	GroupByWorkloadType GroupByDimension = "workload_type"
	GroupByLabel        GroupByDimension = "label"
)

var AllGroupByDimensions = []GroupByDimension{
	GroupByProvider,
	GroupByRegion,
	GroupByWorkloadType,
	GroupByLabel,
}

type ProviderHealth string

const (
	ProviderHealthOK      ProviderHealth = "ok"
	ProviderHealthError   ProviderHealth = "error"
	ProviderHealthUnknown ProviderHealth = "unknown"
)

var AllProviderHealths = []ProviderHealth{
	ProviderHealthOK,
	ProviderHealthError,
	ProviderHealthUnknown,
}

type BreakerState string

const (
	BreakerClosed   BreakerState = "closed"
	BreakerOpen     BreakerState = "open"
	BreakerHalfOpen BreakerState = "half_open"
)

var AllBreakerStates = []BreakerState{
	BreakerClosed,
	BreakerOpen,
	BreakerHalfOpen,
}

// Wire and domain structs (JSON field tags match spec/openapi.yaml 1:1).

type HealthStatus struct {
	Status string `json:"status"`
}

type RoutingOptions struct {
	Strategy  RoutingStrategy `json:"strategy,omitempty"`
	Providers []string        `json:"providers,omitempty"`
	Region    string          `json:"region,omitempty"`
	SizeFit   SizeFit         `json:"size_fit,omitempty"`
}

type NetworkOptions struct {
	Egress NetworkEgress `json:"egress,omitempty"`
}

type SandboxNetwork struct {
	Egress NetworkEgress `json:"egress"`
}

type Size struct {
	CPU      int `json:"cpu"`
	MemoryMB int `json:"memory_mb"`
}

type RequestedSize struct {
	CPU      *int `json:"cpu,omitempty"`
	MemoryMB *int `json:"memory_mb,omitempty"`
}

type Sizing struct {
	Requested *RequestedSize `json:"requested,omitempty"`
	Effective Size           `json:"effective"`
	Source    SizeSource     `json:"source"`
	Fits      bool           `json:"fits"`
}

type CandidateSizing struct {
	Effective Size       `json:"effective"`
	Source    SizeSource `json:"source"`
	Fits      bool       `json:"fits"`
}

type CreateSandboxRequest struct {
	Template     string            `json:"template,omitempty"`
	CPU          *int              `json:"cpu,omitempty"`
	MemoryMB     *int              `json:"memory_mb,omitempty"`
	TimeoutS     *int              `json:"timeout_s,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	WorkloadType string            `json:"workload_type,omitempty"`
	Routing      *RoutingOptions   `json:"routing,omitempty"`
	Network      *NetworkOptions   `json:"network,omitempty"`
}

type Sandbox struct {
	ID                string            `json:"id"`
	Provider          string            `json:"provider"`
	State             SandboxState      `json:"state"`
	Region            string            `json:"region,omitempty"`
	Template          string            `json:"template"`
	CPU               int               `json:"cpu"`
	MemoryMB          int               `json:"memory_mb"`
	TimeoutS          int               `json:"timeout_s"`
	WorkloadType      string            `json:"workload_type"`
	Metadata          map[string]string `json:"metadata"`
	Strategy          RoutingStrategy   `json:"strategy"`
	RoutingDecisionID string            `json:"routing_decision_id,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
	ExpiresAt         time.Time         `json:"expires_at"`
	EndedAt           *time.Time        `json:"ended_at,omitempty"`
	EndReason         EndReason         `json:"end_reason,omitempty"`
	EstCostUSD        *float64          `json:"est_cost_usd,omitempty"`
	Network           SandboxNetwork    `json:"network"`
	Sizing            *Sizing           `json:"sizing,omitempty"`
}

type Candidate struct {
	Provider string           `json:"provider"`
	Region   string           `json:"region,omitempty"`
	Score    float64          `json:"score"`
	Reason   string           `json:"reason,omitempty"`
	Sizing   *CandidateSizing `json:"sizing,omitempty"`
}

type Attempt struct {
	Provider   string     `json:"provider"`
	Region     string     `json:"region,omitempty"`
	Success    bool       `json:"success"`
	ErrorClass ErrorClass `json:"error_class,omitempty"`
	Error      string     `json:"error,omitempty"`
	LatencyMS  float64    `json:"latency_ms"`
}

type RoutingSummary struct {
	DecisionID       string          `json:"decision_id"`
	Strategy         RoutingStrategy `json:"strategy"`
	Explored         bool            `json:"explored"`
	Candidates       []Candidate     `json:"candidates"`
	Attempts         []Attempt       `json:"attempts"`
	RouterOverheadMS float64         `json:"router_overhead_ms"`
}

type CreateSandboxResponse struct {
	Sandbox
	Routing RoutingSummary `json:"routing"`
	Cold    bool           `json:"cold"`
}

type ListSandboxesResponse struct {
	Sandboxes []Sandbox `json:"sandboxes"`
}

type ExecRequest struct {
	Cmd       string            `json:"cmd"`
	Shell     CommandShell      `json:"shell,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Cwd       string            `json:"cwd,omitempty"`
	TimeoutMS *int              `json:"timeout_ms,omitempty"`
	Label     string            `json:"label,omitempty"`
}

type ExecResult struct {
	Stdout          string  `json:"stdout"`
	Stderr          string  `json:"stderr"`
	ExitCode        int     `json:"exit_code"`
	DurationMS      float64 `json:"duration_ms"`
	StdoutTruncated bool    `json:"stdout_truncated,omitempty"`
	StderrTruncated bool    `json:"stderr_truncated,omitempty"`
}

type Capabilities struct {
	StreamingExec   bool   `json:"streaming_exec"`
	ExecEnv         bool   `json:"exec_env"`
	ExecCwd         bool   `json:"exec_cwd"`
	ExecTimeout     bool   `json:"exec_timeout"`
	SetTimeout      bool   `json:"set_timeout"`
	Files           bool   `json:"files"`
	DefaultTemplate string `json:"default_template,omitempty"`
	MaxCPU          int    `json:"max_cpu"`
	MaxMemoryMB     int    `json:"max_memory_mb"`
	MaxTimeoutS     int    `json:"max_timeout_s"`
	EgressNone      bool   `json:"egress_none"`
	HostIsolated    bool   `json:"host_isolated"`
}

type LatencySummary struct {
	Count int     `json:"count"`
	Mean  float64 `json:"mean"`
	P50   float64 `json:"p50"`
	P95   float64 `json:"p95"`
	P99   float64 `json:"p99"`
}

type ProviderOpStats struct {
	Op               OpType         `json:"op"`
	Count            int            `json:"count"`
	Successes        int            `json:"successes"`
	UserErrors       int            `json:"user_errors"`
	ProviderFailures int            `json:"provider_failures"`
	CommandTimeouts  int            `json:"command_timeouts"`
	SuccessRate      float64        `json:"success_rate"`
	LatencyMS        LatencySummary `json:"latency_ms"`
	WarmLatencyMS    LatencySummary `json:"warm_latency_ms"`
	ErrorsByClass    map[string]int `json:"errors_by_class"`
}

type RouteHealth struct {
	State  BreakerState `json:"state"`
	Until  *time.Time   `json:"until,omitempty"`
	Reason string       `json:"reason,omitempty"`
}

type TelemetryCounters struct {
	Enqueued int `json:"enqueued"`
	Written  int `json:"written"`
	Failed   int `json:"failed"`
	Dropped  int `json:"dropped"`
	Queued   int `json:"queued"`
}

type ProviderInfo struct {
	Name         string            `json:"name"`
	Health       ProviderHealth    `json:"health"`
	HealthError  string            `json:"health_error,omitempty"`
	Capabilities Capabilities      `json:"capabilities"`
	Regions      []string          `json:"regions"`
	Routing      *RouteHealth      `json:"routing,omitempty"`
	Stats        []ProviderOpStats `json:"stats"`
	Warnings     []string          `json:"warnings,omitempty"`
}

type ProvidersResponse struct {
	WindowS   int                `json:"window_s"`
	Providers []ProviderInfo     `json:"providers"`
	Telemetry *TelemetryCounters `json:"telemetry,omitempty"`
}

type OpStats struct {
	Provider             string         `json:"provider"`
	Region               string         `json:"region"`
	WorkloadType         string         `json:"workload_type"`
	Label                string         `json:"label"`
	Op                   OpType         `json:"op"`
	Count                int            `json:"count"`
	Successes            int            `json:"successes"`
	UserErrors           int            `json:"user_errors"`
	ProviderFailures     int            `json:"provider_failures"`
	CommandTimeouts      int            `json:"command_timeouts"`
	FailureRate          float64        `json:"failure_rate"`
	LatencyMS            LatencySummary `json:"latency_ms"`
	ProviderOverheadMS   LatencySummary `json:"provider_overhead_ms"`
	ErrorsByClass        map[string]int `json:"errors_by_class"`
	RouterOverheadMeanMS float64        `json:"router_overhead_mean_ms"`
}

type CostStats struct {
	Provider                 string   `json:"provider"`
	Region                   string   `json:"region"`
	WorkloadType             string   `json:"workload_type"`
	Label                    string   `json:"label"`
	Sandboxes                int      `json:"sandboxes"`
	TotalCostUSD             float64  `json:"total_cost_usd"`
	SuccessfulExecs          int      `json:"successful_execs"`
	CostPerSuccessfulExecUSD *float64 `json:"cost_per_successful_exec_usd"`
}

type ColdWarmStats struct {
	Provider     string         `json:"provider"`
	Region       string         `json:"region"`
	WorkloadType string         `json:"workload_type"`
	Label        string         `json:"label"`
	Op           ColdWarmOp     `json:"op"`
	Cold         bool           `json:"cold"`
	Count        int            `json:"count"`
	LatencyMS    LatencySummary `json:"latency_ms"`
}

type StrategyStats struct {
	Strategy                 RoutingStrategy `json:"strategy"`
	Chosen                   string          `json:"chosen"`
	Explored                 bool            `json:"explored"`
	Decisions                int             `json:"decisions"`
	Successes                int             `json:"successes"`
	Failovers                int             `json:"failovers"`
	CreateLatencyMS          LatencySummary  `json:"create_latency_ms"`
	RouterOverheadMeanMS     float64         `json:"router_overhead_mean_ms"`
	EndedSandboxes           int             `json:"ended_sandboxes"`
	TotalCostUSD             float64         `json:"total_cost_usd"`
	SuccessfulExecs          int             `json:"successful_execs"`
	CostPerSuccessfulExecUSD *float64        `json:"cost_per_successful_exec_usd"`
}

type StatsReport struct {
	Since      time.Time          `json:"since"`
	Until      time.Time          `json:"until"`
	GroupBy    []GroupByDimension `json:"group_by"`
	Operations []OpStats          `json:"operations"`
	Cost       []CostStats        `json:"cost"`
	ColdWarm   []ColdWarmStats    `json:"cold_warm"`
	Strategies []StrategyStats    `json:"strategies"`
}
