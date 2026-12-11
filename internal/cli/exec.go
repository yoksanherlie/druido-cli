package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
)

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
			sandboxID := args[0]
			commandStr := joinCommandArgs(args[1:])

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

			opts := client.ExecOptions{
				Cmd:     commandStr,
				Shell:   client.CommandShell(shell),
				Env:     envMap,
				Cwd:     cwd,
				Timeout: timeoutPtr,
				Label:   label,
			}

			var res client.ExecResult
			if noStream || app.flagJSON {
				res, err = c.Exec(cmd.Context(), sandboxID, opts)
			} else {
				res, err = c.ExecStream(cmd.Context(), sandboxID, opts, app.Streams.Out, app.Streams.ErrOut)
			}
			if err != nil {
				return err
			}

			if app.flagJSON {
				if err := app.writeJSON(res); err != nil {
					return err
				}
			} else if noStream {
				if res.Stdout != "" {
					fmt.Fprint(app.Streams.Out, res.Stdout)
				}
				if res.Stderr != "" {
					fmt.Fprint(app.Streams.ErrOut, res.Stderr)
				}
			}

			if res.ExitCode != 0 {
				return &ExitError{Code: res.ExitCode, Silent: true}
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
