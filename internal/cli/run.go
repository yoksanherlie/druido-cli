package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
)

func newRunCmd(app *App) *cobra.Command {
	var (
		cf          createFlags
		shell       string
		cwd         string
		execTimeout float64
		label       string
		noStream    bool
	)

	cmd := &cobra.Command{
		Use:   "run [flags] -- <command...>",
		Short: "Create an ephemeral sandbox, run a command, stream output, and delete the sandbox",
		Long: "One-shot runner: creates a sandbox, executes your command (streaming stdout/stderr live),\n" +
			"always destroys the sandbox on exit or Ctrl-C, and exits with the command's exit code.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			createReq, err := cf.buildRequest(cmd)
			if err != nil {
				return err
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}

			created, err := c.CreateSandbox(cmd.Context(), createReq)
			if err != nil {
				return err
			}

			// Always delete the ephemeral sandbox, even if ctx is canceled by Ctrl-C.
			defer func() {
				cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(cmd.Context()), 10*time.Second)
				defer cancel()
				_ = c.DeleteSandbox(cleanupCtx, created.ID, true)
			}()

			var execTimeoutPtr *float64
			if cmd.Flags().Changed("exec-timeout") {
				v := execTimeout
				execTimeoutPtr = &v
			}

			execOpts := client.ExecOptions{
				Cmd:     joinCommandArgs(args),
				Shell:   client.CommandShell(shell),
				Cwd:     cwd,
				Timeout: execTimeoutPtr,
				Label:   label,
			}

			var res client.ExecResult
			if noStream || app.flagJSON {
				res, err = c.Exec(cmd.Context(), created.ID, execOpts)
			} else {
				res, err = c.ExecStream(cmd.Context(), created.ID, execOpts, app.Streams.Out, app.Streams.ErrOut)
			}
			if err != nil {
				return err
			}

			if app.flagJSON {
				if err := app.writeJSON(map[string]any{
					"sandbox_id": created.ID,
					"provider":   created.Provider,
					"region":     created.Region,
					"result":     res,
				}); err != nil {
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

	cf.register(cmd)
	fs := cmd.Flags()
	fs.StringVar(&shell, "shell", string(client.ShellAuto), "Shell: auto, sh, or bash")
	fs.StringVar(&cwd, "cwd", "", "Working directory inside the sandbox")
	fs.Float64Var(&execTimeout, "exec-timeout", client.DefaultCommandTimeout, "Command timeout in seconds (0 = no limit, up to 24h)")
	fs.StringVar(&label, "label", "", "Operation label for grouping stats")
	fs.BoolVar(&noStream, "no-stream", false, "Collect full output via JSON instead of streaming SSE")

	return cmd
}
