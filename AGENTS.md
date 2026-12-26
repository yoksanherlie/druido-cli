# `druido-cli` — Agent Guide

Official standalone Go developer CLI (`druido`) for the Druido HTTP v1 API (`spec/openapi.yaml`).

## Package Structure

- `spec/openapi.yaml` — Synced snapshot of the public Druido OpenAPI 3.1 contract.
- `cmd/druido/main.go` — Minimal CLI entrypoint with `SIGINT`/`SIGTERM` context cancellation.
- `internal/config/` — YAML config loading/saving (`0600` file, `0700` dir), `flag > env > config > default` precedence, API key masking.
- `internal/client/` — Thin stdlib `net/http` client, typed OpenAPI structs/enums, `APIError`, incremental WHATWG `SSEParser`, and offline `spec_check_test.go`.
- `internal/cli/` — Cobra commands (`auth`, `sandbox`/`sbx`, `volume`/`vol`, `exec`, `run`, `files`/`fs`, `providers`, `stats`, `health`, `version`) with injectable `IOStreams` for unit testing.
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

## Code Hygiene & Minimalism

- **Caller-first types & minimal exports:** Only add struct fields, options, or flags when a concrete caller in the same change sets and reads them. Keep symbols in `internal/*` unexported unless another package calls them.
- **Validate once at boundaries, trust internal invariants:** Enforce defaults and validation at CLI flag parsing, `config.Resolve`, or `internal/client` request boundaries. Do not re-check already-validated invariants inside private helpers.
- **No one-time helpers, fold 3x repetition:** Inline single-use converters/wrappers and share focused helpers (e.g., stream file I/O, `notFound` matching, tabwriter formatting) across sibling commands and client methods rather than duplicating boilerplate.
- **Non-redundant tests:** Assert each invariant once at its owning layer (`client` vs `cli` vs `config`) rather than re-testing the exact same behavior at every layer.
- **Pre-commit diff gate:** Before committing, scan `git diff` once (on multi-file PRs with 5+ files or new command groups/client endpoints, run the `diff-simplification-gate` skill in `.agents/skills/diff-simplification-gate/SKILL.md`) specifically to (1) delete unused options/fields and single-use wrappers, (2) unexport `internal/*` symbols with no cross-package callers, (3) strip redundant nil/boundary re-checks and double-validation, and (4) fold repeated boilerplate across sibling files.

## Comment Discipline

- **Comments are Decision Records only:** Comment only to capture non-obvious *why*, invariants, security/fail-closed rules, retry/cleanup contracts, protocol quirks, or defaults/bounds not visible from the code. Do not add GoDoc to exported symbols just for completeness.
- **No tautologies:** Never write comments that restate the symbol name, signature, or next line (`// Close closes ...`, `// 1. Validate ...`, or ASCII section banners `// --- ... ---`).
- **No excuse comments:** Never rationalize a bug, swallowed error, missing validation, unbounded read, or race in a comment — fix the defect instead. Avoid leaving `TODO`/`FIXME`/`BUG`/`HACK`/`XXX` comments behind.
- **Keep comments in sync with code:** Update or delete adjacent comments and docs whenever behavior, defaults, flags, routes, schemas, or error mappings change. Never leave PR/milestone archaeology (`PR #N`, `Option B`, `consolidated from ...`) or hardcoded counts in comments.
