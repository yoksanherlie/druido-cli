# `druido-cli` — Agent Guide

Official standalone Go developer CLI (`druido`) for the Druido HTTP v1 API (`spec/openapi.yaml`).

## Package Structure

- `spec/openapi.yaml` — Synced snapshot of the public Druido OpenAPI 3.1 contract.
- `cmd/druido/main.go` — Minimal CLI entrypoint with `SIGINT`/`SIGTERM` context cancellation.
- `internal/config/` — YAML config loading/saving (`0600` file, `0700` dir), `flag > env > config > default` precedence, API key masking.
- `internal/client/` — Thin stdlib `net/http` client, typed OpenAPI structs/enums, `APIError`, incremental WHATWG `SSEParser`, and offline `spec_check_test.go`.
- `internal/cli/` — Cobra commands (`auth`, `sandbox`/`sbx`, `exec`, `run`, `files`/`fs`, `providers`, `stats`, `health`, `version`) with injectable `IOStreams` for unit testing.
- `tests/integration/` — End-to-end tests invoking the compiled `druido` binary against `DRUIDO_TEST_BASE_URL` + `DRUIDO_TEST_API_KEY`.

## Verification Commands

```sh
make lint          # go vet + gofmt
make test-race     # unit, SSE, config, CLI & OpenAPI spec-drift tests
make build         # builds bin/druido
```

## Non-Obvious Invariants

- **Minimal dependencies:** Keep `go.mod` lean (`cobra` + `yaml.v3` + stdlib). Do not add heavy HTTP or TUI frameworks.
- **Plain `timeout` in seconds everywhere:** CLI flags and client helpers accept seconds (`--timeout`, `--exec-timeout`, `--request-timeout`, `--window`) and convert to wire `timeout_s` / `timeout_ms` / `window_s`.
- **Keep `internal/client/spec_check_test.go` authoritative:** Whenever `spec/openapi.yaml` changes, update `internal/client/types.go` and `errors.go` so `TestOpenAPIEnumsMatchGoConstants` and `TestOpenAPIObjectSchemasMatchGoStructs` stay green.
- **Fail-closed `--egress none`:** `CreateSandbox` must verify the server echoed `network.egress == "none"`, otherwise delete the sandbox best-effort (with a detached timeout context) and return an `unsupported` error.
- **Retry safety:** Only idempotent `GET` requests may enable `retry: true`, and only on transport-level network errors. Never retry `POST`, `PUT`, or `DELETE`, and never retry HTTP 4xx/5xx responses.
- **Guaranteed `druido run` cleanup:** Always delete ephemeral sandboxes using `context.WithoutCancel(ctx)` + short timeout in a `defer` so `Ctrl-C` does not leak sandboxes.
- **Secret hygiene:** Always save config files with `0600` permissions inside a `0700` directory and never echo raw API keys in `auth status` or logs.
