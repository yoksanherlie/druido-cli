package client

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type openapiDoc struct {
	Components struct {
		Schemas map[string]schemaNode `yaml:"schemas"`
	} `yaml:"components"`
}

type schemaNode struct {
	Enum       []string              `yaml:"enum"`
	Properties map[string]schemaNode `yaml:"properties"`
	Items      *schemaNode           `yaml:"items"`
	AllOf      []allOfItem           `yaml:"allOf"`
}

type allOfItem struct {
	Ref        string                `yaml:"$ref"`
	Properties map[string]schemaNode `yaml:"properties"`
}

func loadOpenAPI(t *testing.T) map[string]schemaNode {
	t.Helper()
	specPath := filepath.Join("..", "..", "spec", "openapi.yaml")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read %s: %v", specPath, err)
	}
	var doc openapiDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse %s: %v", specPath, err)
	}
	return doc.Components.Schemas
}

func schemaProps(schemas map[string]schemaNode, name string) []string {
	s := schemas[name]
	seen := map[string]struct{}{}
	for k := range s.Properties {
		seen[k] = struct{}{}
	}
	for _, item := range s.AllOf {
		if item.Ref != "" {
			parts := strings.Split(item.Ref, "/")
			refName := parts[len(parts)-1]
			for _, k := range schemaProps(schemas, refName) {
				seen[k] = struct{}{}
			}
		}
		for k := range item.Properties {
			seen[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func structJSONFields(t reflect.Type) []string {
	seen := map[string]struct{}{}
	var walk func(reflect.Type)
	walk = func(rt reflect.Type) {
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				walk(f.Type)
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "" || tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]
			if name != "" {
				seen[name] = struct{}{}
			}
		}
	}
	walk(t)
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func assertStringSetEqual[T ~string](t *testing.T, label string, got []T, want []string) {
	t.Helper()
	g := make([]string, len(got))
	for i, v := range got {
		g[i] = string(v)
	}
	w := append([]string(nil), want...)
	slices.Sort(g)
	slices.Sort(w)
	if !slices.Equal(g, w) {
		t.Errorf("%s mismatch:\n  got:  %v\n  want: %v", label, g, w)
	}
}

func TestOpenAPIEnumsMatchGoConstants(t *testing.T) {
	schemas := loadOpenAPI(t)

	assertStringSetEqual(t, "ErrorClass", allErrorClasses, schemas["ErrorClass"].Enum)
	assertStringSetEqual(t, "ServerErrorCode", allServerErrorCodes, schemas["Error"].Properties["error"].Properties["code"].Enum)
	assertStringSetEqual(t, "RoutingStrategy", allRoutingStrategies, schemas["Strategy"].Enum)
	assertStringSetEqual(t, "SandboxState", allSandboxStates, schemas["SandboxState"].Enum)
	assertStringSetEqual(t, "SizeFit", allSizeFits, schemas["SizeFit"].Enum)
	assertStringSetEqual(t, "SizeSource", allSizeSources, schemas["SizeSource"].Enum)
	assertStringSetEqual(t, "NetworkEgress", allNetworkEgress, schemas["Egress"].Enum)
	assertStringSetEqual(t, "EndReason", allEndReasons, schemas["Sandbox"].Properties["end_reason"].Enum)
	assertStringSetEqual(t, "CommandShell", allCommandShells, schemas["ExecRequest"].Properties["shell"].Enum)
	assertStringSetEqual(t, "OpType", allOpTypes, schemas["OpType"].Enum)
	assertStringSetEqual(t, "ColdWarmOp", allColdWarmOps, schemas["ColdWarmStats"].AllOf[1].Properties["op"].Enum)
	assertStringSetEqual(t, "GroupByDimension", allGroupByDimensions, schemas["StatsReport"].Properties["group_by"].Items.Enum)
	assertStringSetEqual(t, "ProviderHealth", allProviderHealths, schemas["ProviderInfo"].Properties["health"].Enum)
	assertStringSetEqual(t, "BreakerState", allBreakerStates, schemas["RouteHealth"].Properties["state"].Enum)
	assertStringSetEqual(t, "VolumeState", allVolumeStates, schemas["VolumeState"].Enum)
	assertStringSetEqual(t, "MountMode", allMountModes, schemas["MountMode"].Enum)
	assertStringSetEqual(t, "CredentialSource", allCredentialSources, schemas["Volume"].Properties["credential_source"].Enum)
}

func TestOpenAPIObjectSchemasMatchGoStructs(t *testing.T) {
	schemas := loadOpenAPI(t)

	cases := []struct {
		schema string
		typ    reflect.Type
	}{
		{"Sandbox", reflect.TypeOf(Sandbox{})},
		{"CreateSandboxRequest", reflect.TypeOf(CreateSandboxRequest{})},
		{"CreateSandboxResponse", reflect.TypeOf(CreateSandboxResponse{})},
		{"PortabilityPolicy", reflect.TypeOf(PortabilityPolicy{})},
		{"RecoveryDetails", reflect.TypeOf(RecoveryDetails{})},
		{"MountRequest", reflect.TypeOf(MountRequest{})},
		{"SandboxMount", reflect.TypeOf(SandboxMount{})},
		{"MigrateSandboxRequest", reflect.TypeOf(MigrateSandboxRequest{})},
		{"MigrateSandboxResponse", reflect.TypeOf(MigrateSandboxResponse{})},
		{"RecoverSandboxRequest", reflect.TypeOf(RecoverSandboxRequest{})},
		{"RecoverSandboxResponse", reflect.TypeOf(RecoverSandboxResponse{})},
		{"RoutingOptions", reflect.TypeOf(RoutingOptions{})},
		{"RoutingSummary", reflect.TypeOf(RoutingSummary{})},
		{"Candidate", reflect.TypeOf(Candidate{})},
		{"Attempt", reflect.TypeOf(Attempt{})},
		{"Sizing", reflect.TypeOf(Sizing{})},
		{"CandidateSizing", reflect.TypeOf(CandidateSizing{})},
		{"ExecRequest", reflect.TypeOf(ExecRequest{})},
		{"ExecResult", reflect.TypeOf(ExecResult{})},
		{"ExecMigratedEvent", reflect.TypeOf(ExecMigratedEvent{})},
		{"ExecRetryEvent", reflect.TypeOf(ExecRetryEvent{})},
		{"ExecExitEvent", reflect.TypeOf(execExitEvent{})},
		{"Capabilities", reflect.TypeOf(Capabilities{})},
		{"LatencySummary", reflect.TypeOf(LatencySummary{})},
		{"ProviderOpStats", reflect.TypeOf(ProviderOpStats{})},
		{"RouteHealth", reflect.TypeOf(RouteHealth{})},
		{"TelemetryCounters", reflect.TypeOf(TelemetryCounters{})},
		{"ProviderInfo", reflect.TypeOf(ProviderInfo{})},
		{"OpStats", reflect.TypeOf(OpStats{})},
		{"CostStats", reflect.TypeOf(CostStats{})},
		{"ColdWarmStats", reflect.TypeOf(ColdWarmStats{})},
		{"StrategyStats", reflect.TypeOf(StrategyStats{})},
		{"StatsReport", reflect.TypeOf(StatsReport{})},
		{"Volume", reflect.TypeOf(Volume{})},
		{"CreateVolumeRequest", reflect.TypeOf(CreateVolumeRequest{})},
		{"VolumeCheckpoint", reflect.TypeOf(VolumeCheckpoint{})},
		{"CreateCheckpointRequest", reflect.TypeOf(createCheckpointRequest{})},
		{"VolumeFileEntry", reflect.TypeOf(VolumeFileEntry{})},
	}

	for _, tc := range cases {
		got := structJSONFields(tc.typ)
		want := schemaProps(schemas, tc.schema)
		if !slices.Equal(got, want) {
			t.Errorf("schema %s mismatch:\n  struct fields: %v\n  openapi props: %v", tc.schema, got, want)
		}
	}
}
