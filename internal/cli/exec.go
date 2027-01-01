package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
)

// runExec executes opts against sandboxID (streaming SSE unless noStream or --json),
// writes collected output in --no-stream mode, and returns the ExecResult.
func (a *app) runExec(ctx context.Context, c *client.Client, sandboxID string, opts client.ExecOptions, noStream bool) (client.ExecResult, error) {
	if noStream || a.flagJSON {
		res, err := c.Exec(ctx, sandboxID, opts)
		if err != nil {
			return client.ExecResult{}, err
		}
		if !a.flagJSON {
			if res.Recovered {
				fmt.Fprintf(a.streams.ErrOut, "[druido] sandbox recovered on %s (generation %d)\n", res.Provider, res.ComputeGeneration)
			}
			fmt.Fprint(a.streams.Out, res.Stdout)
			fmt.Fprint(a.streams.ErrOut, res.Stderr)
		}
		return res, nil
	}
	opts.OnMigrated = func(ev client.ExecMigratedEvent) {
		fmt.Fprintf(a.streams.ErrOut, "[druido] sandbox migrated: %s -> %s (generation %d)\n",
			ev.PreviousProvider, ev.Provider, ev.ComputeGeneration)
	}
	opts.OnRetry = func(ev client.ExecRetryEvent) {
		fmt.Fprintf(a.streams.ErrOut, "[druido] retrying idempotent exec: %s -> %s (generation %d, reason=%s, checkpoint_restored=%t)\n",
			ev.PreviousProvider, ev.Provider, ev.ComputeGeneration, ev.Reason, ev.CheckpointRestored)
	}
	res, err := c.ExecStream(ctx, sandboxID, opts, a.streams.Out, a.streams.ErrOut)
	if err != nil {
		return client.ExecResult{}, err
	}
	if res.Recovered {
		fmt.Fprintf(a.streams.ErrOut, "[druido] sandbox recovered on %s (generation %d)\n", res.Provider, res.ComputeGeneration)
	}
	return res, nil
}

func newExecCmd(a *app) *cobra.Command {
	var (
		shell      string
		cwd        string
		envFlags   []string
		timeout    float64
		label      string
		noStream   bool
		idempotent bool
	)

	cmd := &cobra.Command{
		Use:   "exec <sandbox-id> -- <command...>",
		Short: "Run a command inside a sandbox (streams output live by default)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			envMap, err := parseKeyValuePairs(envFlags, "--env")
			if err != nil {
				return err
			}
			var timeoutPtr *float64
			if cmd.Flags().Changed("timeout") {
				v := timeout
				timeoutPtr = &v
			}
			c, _, err := a.client()
			if err != nil {
				return err
			}
			res, err := a.runExec(cmd.Context(), c, args[0], client.ExecOptions{
				Cmd:        strings.Join(args[1:], " "),
				Shell:      client.CommandShell(shell),
				Env:        envMap,
				Cwd:        cwd,
				Timeout:    timeoutPtr,
				Label:      label,
				Idempotent: idempotent,
			}, noStream)
			if err != nil {
				return err
			}
			if a.flagJSON {
				if err := a.writeJSON(res); err != nil {
					return err
				}
			}
			if res.ExitCode != 0 {
				return &exitError{code: res.ExitCode}
			}
			return nil
		},
	}

	fs := cmd.Flags()
	fs.StringVar(&shell, "shell", string(client.ShellAuto), "Shell: auto, sh, or bash")
	fs.StringVar(&cwd, "cwd", "", "Working directory inside the sandbox")
	fs.StringArrayVarP(&envFlags, "env", "e", nil, "Extra command environment variable KEY=VALUE (repeatable)")
	fs.Float64Var(&timeout, "timeout", client.DefaultCommandTimeout, "Command timeout in seconds (0 = no limit, up to 24h)")
	fs.StringVar(&label, "label", "", "Operation label for grouping stats")
	fs.BoolVar(&noStream, "no-stream", false, "Collect full output via JSON instead of streaming SSE")
	fs.BoolVar(&idempotent, "idempotent", false, "Allow rollback to pre-exec checkpoint and replay if compute dies mid-exec")

	return cmd
}
