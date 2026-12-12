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
func (a *App) runExec(ctx context.Context, c *client.Client, sandboxID string, opts client.ExecOptions, noStream bool) (client.ExecResult, error) {
	if noStream || a.flagJSON {
		res, err := c.Exec(ctx, sandboxID, opts)
		if err != nil {
			return client.ExecResult{}, err
		}
		if !a.flagJSON {
			fmt.Fprint(a.Streams.Out, res.Stdout)
			fmt.Fprint(a.Streams.ErrOut, res.Stderr)
		}
		return res, nil
	}
	return c.ExecStream(ctx, sandboxID, opts, a.Streams.Out, a.Streams.ErrOut)
}

func newExecCmd(app *App) *cobra.Command {
	var (
		shell    string
		cwd      string
		envFlags []string
		timeout  float64
		label    string
		noStream bool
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
			c, _, err := app.client()
			if err != nil {
				return err
			}
			res, err := app.runExec(cmd.Context(), c, args[0], client.ExecOptions{
				Cmd:     strings.Join(args[1:], " "),
				Shell:   client.CommandShell(shell),
				Env:     envMap,
				Cwd:     cwd,
				Timeout: timeoutPtr,
				Label:   label,
			}, noStream)
			if err != nil {
				return err
			}
			if app.flagJSON {
				if err := app.writeJSON(res); err != nil {
					return err
				}
			}
			if res.ExitCode != 0 {
				return &ExitError{Code: res.ExitCode}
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

	return cmd
}
