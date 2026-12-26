---
name: diff-simplification-gate
description: >-
  Runs a command-backed simplification and code-hygiene audit over a git diff
  before committing multi-file changes (5+ files or new commands/endpoints) or
  when explicitly asked to simplify existing PRs/milestones.
---

# Diff Simplification Gate

Use this runbook to catch dead knobs, unnecessary exports, double-validation
loops, and cross-file boilerplate before committing — without drifting behavior,
error codes, security invariants, or OpenAPI contracts.

## Steps

1. **Scope the diff against the base branch or commit:**
   ```sh
   git diff --stat <base>
   git status --short
   ```
   Group changed files by layer (`internal/config`, `internal/client`,
   `internal/cli`, `cmd/druido`, `tests/`).

2. **Sweep for zero-caller knobs and unnecessary exports:**
   List newly added exported symbols, struct fields, and options across touched
   packages, then verify each has a concrete caller in another package (or
   remove/unexport it):
   ```sh
   git diff -U0 <base> -- 'internal/**/*.go' 'cmd/**/*.go' ':!*_test.go' \
     | rg '^\+(func|type|var|const) [A-Z]|^\+\t[A-Z][A-Za-z0-9_]*\s+'
   ```
   For each candidate symbol, run:
   ```sh
   rg -n '<Symbol>' internal/ cmd/
   ```
   - Zero callers outside tests/declaration → delete unused options, fields, or
     dead helpers.
   - Used only inside its own package (including its own `_test.go`) → unexport.
   - One-line alias forwarding straight to another function → delete and update
     callers.
   - OpenAPI wire structs/enums checked by `internal/client/spec_check_test.go`
     are intentional public contract mirrors and should stay exported.

3. **Sweep horizontally across sibling files for 3x+ repetition:**
   Compare parallel client methods and CLI commands side by side:
   ```sh
   rg -n 'func \(c \*Client\) ' internal/client/ -A 4
   rg -n 'os\.Create|os\.Open|newTabWriter|parseKeyValuePairs' internal/cli/
   ```
   Look specifically for:
   - Repeated request setup, file streaming, or `missingOK` 404 checks in
     `internal/client/` (extract focused unexported helpers).
   - Repeated local file input/output handling, flag parsing, or table
     formatting across `internal/cli/` commands.
   - Repeated path/string transforms inside one file.

4. **Sweep for double-validation and dead branches:**
   Review functions added or edited in `git diff <base>`:
   - Validate inputs once at the CLI/client boundary; remove redundant checks
     in private helpers.
   - Remove redundant empty-slice checks when the callee already no-ops on empty
     input.
   - Use stdlib helpers (`cmp.Or`, `slices.Contains`, `slices.Sort`, etc.) where
     they eliminate manual branches.

5. **Check comment discipline:**
   Scan added comments in `git diff <base>`:
   - Keep only Decision Records (non-obvious *why*, invariants, fail-closed
     rules, retry/cleanup contracts, upstream quirks).
   - Remove tautologies, section banners, excuse comments, `TODO`/`FIXME`
     notes, and PR/milestone archaeology.

6. **Verify zero behavior drift and net simplification:**
   Run the full verification suite:
   ```sh
   make lint && make test-race && make build
   git diff --stat <base>
   ```
   Confirm `go vet` and `gofmt` pass cleanly, all tests pass with `-race`
   (including `spec_check_test.go`), and the diff is strictly smaller or
   clearer without changing error codes, security invariants, or OpenAPI parity.
