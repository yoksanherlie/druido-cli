# druido-cli

Official developer CLI (`druido`) for **Druido** — create and manage isolated code-execution sandboxes routed across Docker, E2B, Daytona, and more directly from your terminal.

- Single static binary (Linux, macOS, Windows — `amd64` / `arm64`)
- Full Druido HTTP v1 API coverage: `auth`, `sandbox` (`sbx`), `volume` (`vol`), `exec`, `run`, `files` (`fs`), `providers`, `stats`, `health`
- Live SSE output streaming with `Ctrl-C` cleanup and exit-code forwarding
- Script- & AI-agent-friendly `--json` and `-q/--quiet` output modes

## Install

### From Go toolchain

```sh
go install github.com/yoksanherlie/druido-cli/cmd/druido@latest
```

### From GitHub Releases

Download the archive for your platform from [Releases](https://github.com/yoksanherlie/druido-cli/releases), extract `druido`, and place it on your `PATH`.

## Quickstart

### 1. Authenticate

```sh
druido auth login --base-url https://druido.example.com
# Or non-interactively:
echo "$DRUIDO_API_KEY" | druido auth login --base-url https://druido.example.com --api-key-stdin
```

Credentials are saved to `~/.config/druido/config.yaml` with `0600` permissions. Environment variables (`DRUIDO_API_KEY`, `DRUIDO_BASE_URL`) and CLI flags (`--api-key`, `--base-url`) override the config file.

### 2. Run a one-shot ephemeral command (`druido run`)

```sh
druido run -- python3 -c "print(6 * 7)"
druido run --strategy cheapest --egress none --timeout 120 -- sh -c "uname -a"
druido run --volume vol_abc:/workspace --auto-failover -- sh -c "ls -la /workspace"
```

`druido run` creates a sandbox, streams `stdout`/`stderr` live, guarantees best-effort sandbox deletion on completion or `Ctrl-C`, and exits with the remote command's exit code.

### 3. Manage persistent sandboxes

```sh
# Create and capture the sandbox ID
SBX=$(druido sandbox create --template base --cpu 2 --memory-mb 1024 --timeout 300 -q)

# Upload a file (from local file or stdin)
druido files write "$SBX" /tmp/app.py -f ./app.py
echo "print('hi')" | druido files write "$SBX" /tmp/hi.py

# Run commands (streamed live over SSE by default)
druido exec "$SBX" -- python3 /tmp/hi.py

# Download a file (to stdout or -o local file)
druido files read "$SBX" /tmp/hi.py
druido files read "$SBX" /tmp/hi.py -o ./hi.py

# Inspect, extend lifetime, list, and clean up
druido sandbox get "$SBX"
druido sandbox timeout "$SBX" 600
druido sandbox ls --state running
druido sandbox rm "$SBX"
```

### 4. Persistent volumes & portable sandboxes

```sh
# Create a durable volume and capture its ID
VOL=$(druido volume create --name project-data --backend archil --region aws-us-east-1 -q)

# Attach the volume to a portable sandbox with auto-failover
SBX=$(druido sandbox create \
  --volume "$VOL:/workspace:rw_exclusive" \
  --auto-failover --sync-after-exec --checkpoint-before-exec --max-failovers 3 -q)

# Allow checkpoint rollback + replay on compute loss mid-exec
druido exec "$SBX" --idempotent -- pytest

# Live-migrate to another provider or explicitly recover a stopped/lost sandbox
druido sandbox migrate "$SBX" --strategy cheapest
druido sandbox recover "$SBX" --timeout 600 --restore-checkpoint pre-deploy

# Manage volume sync, checkpoints, forks, direct files, and cleanup
druido volume sync "$VOL"
druido volume checkpoint create "$VOL" pre-deploy
druido volume checkpoint ls "$VOL"
druido volume fork "$VOL" --checkpoint pre-deploy --name project-fork
druido volume files ls "$VOL"
druido volume files write "$VOL" README.md -f ./README.md
druido volume files read "$VOL" README.md
druido volume ls
druido volume get "$VOL"
druido volume rm "$VOL" --force
```

### 5. Inspect providers & analytics

```sh
druido providers --window 3600
druido stats --since 24h --group-by provider,workload_type,label
druido stats --group-by ""   # single overall group
druido health
```

## Global Flags & Precedence

Precedence: **CLI flags > environment variables > `~/.config/druido/config.yaml` > defaults**.

| Flag | Environment | Default |
| --- | --- | --- |
| `--api-key` | `DRUIDO_API_KEY` | none (required for `/v1/*`) |
| `--base-url` | `DRUIDO_BASE_URL` | `http://127.0.0.1:8080` |
| `--config` | `DRUIDO_CONFIG` | `~/.config/druido/config.yaml` |
| `--request-timeout` | — | `60` seconds (`0` disables) |
| `--json` | — | `false` |

All timeouts across the CLI are in **seconds** (`--timeout`, `--exec-timeout`, `--request-timeout`, `--window`).

## Shell Completions

```sh
# Bash
source <(druido completion bash)
# Zsh
source <(druido completion zsh)
# Fish
druido completion fish | source
```

## Development

```sh
make lint          # go vet + gofmt check
make test-race     # unit, SSE, config, CLI & OpenAPI spec-drift tests
make build         # builds bin/druido
```

To run integration tests against a running Druido server:

```sh
DRUIDO_TEST_BASE_URL=http://127.0.0.1:8080 DRUIDO_TEST_API_KEY=drd_... make test-integration
```
