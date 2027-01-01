package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
	"github.com/yoksanherlie/druido-cli/internal/config"
)

// Build metadata injected via -ldflags.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// IOStreams holds standard streams for command execution and testing.
type IOStreams struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer
}

func DefaultIOStreams() IOStreams {
	return IOStreams{In: os.Stdin, Out: os.Stdout, ErrOut: os.Stderr}
}

// exitError signals a specific process exit code (e.g. forwarding a remote command's exit code).
type exitError struct {
	code int
}

func (e *exitError) Error() string {
	return fmt.Sprintf("exit status %d", e.code)
}

// app holds shared persistent flags, I/O streams, and client wiring.
type app struct {
	streams IOStreams

	flagConfig         string
	flagAPIKey         string
	flagBaseURL        string
	flagRequestTimeout float64
	flagJSON           bool

	rootCmd *cobra.Command
}

func (a *app) resolveConfig() (config.Resolved, error) {
	return config.Resolve(config.Overrides{
		ConfigPath:        a.flagConfig,
		APIKey:            a.flagAPIKey,
		BaseURL:           a.flagBaseURL,
		RequestTimeout:    a.flagRequestTimeout,
		HasRequestTimeout: a.rootCmd.PersistentFlags().Changed("request-timeout"),
	})
}

func (a *app) client() (*client.Client, config.Resolved, error) {
	cfg, err := a.resolveConfig()
	if err != nil {
		return nil, config.Resolved{}, err
	}
	if cfg.RequestTimeout < 0 {
		return nil, config.Resolved{}, &client.APIError{
			Code:    string(client.CodeInvalidArgument),
			Message: "request-timeout must be a non-negative number of seconds",
		}
	}
	reqTimeout := time.Duration(cfg.RequestTimeout * float64(time.Second))
	c := client.New(client.Options{
		BaseURL:        cfg.BaseURL,
		APIKey:         cfg.APIKey,
		RequestTimeout: reqTimeout,
		CreateTimeout:  client.DefaultCreateTimeout,
		Retries:        client.DefaultRetries,
		UserAgent:      "druido-cli/" + Version,
	})
	return c, cfg, nil
}

func (a *app) writeJSON(v any) error {
	enc := json.NewEncoder(a.streams.Out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// newRootCmd constructs the complete `druido` Cobra command tree.
func newRootCmd(streams IOStreams) *cobra.Command {
	a := &app{streams: streams}

	cmd := &cobra.Command{
		Use:   "druido",
		Short: "Developer CLI for Druido — one API for code-execution sandboxes",
		Long: "Druido CLI creates and manages isolated code-execution sandboxes routed across\n" +
			"providers (Docker, E2B, Daytona, and more) via the Druido HTTP v1 API.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	a.rootCmd = cmd
	cmd.SetIn(streams.In)
	cmd.SetOut(streams.Out)
	cmd.SetErr(streams.ErrOut)

	pf := cmd.PersistentFlags()
	pf.StringVar(&a.flagConfig, "config", "", "Path to config file (default ~/.config/druido/config.yaml)")
	pf.StringVar(&a.flagAPIKey, "api-key", "", "Druido API key (overrides DRUIDO_API_KEY and config)")
	pf.StringVar(&a.flagBaseURL, "base-url", "", "Druido API base URL (overrides DRUIDO_BASE_URL and config)")
	pf.Float64Var(&a.flagRequestTimeout, "request-timeout", config.DefaultRequestTimeout, "HTTP request timeout in seconds (0 disables)")
	pf.BoolVar(&a.flagJSON, "json", false, "Output machine-readable JSON")

	cmd.AddCommand(
		newAuthCmd(a),
		newSandboxCmd(a),
		newVolumeCmd(a),
		newExecCmd(a),
		newRunCmd(a),
		newFilesCmd(a),
		newProvidersCmd(a),
		newStatsCmd(a),
		newHealthCmd(a),
		newVersionCmd(a),
	)

	return cmd
}

// Execute runs the CLI with args and returns the desired process exit code.
func Execute(ctx context.Context, args []string, streams IOStreams) int {
	cmd := newRootCmd(streams)
	cmd.SetArgs(args)

	err := cmd.ExecuteContext(ctx)
	if err == nil {
		return 0
	}

	var exitErr *exitError
	if errors.As(err, &exitErr) {
		return exitErr.code
	}

	renderError(cmd, streams.ErrOut, err)
	return 1
}

func renderError(cmd *cobra.Command, w io.Writer, err error) {
	var apiErr *client.APIError
	hasAPI := errors.As(err, &apiErr)
	jsonMode, _ := cmd.Flags().GetBool("json")
	if jsonMode {
		payload := map[string]any{"error": map[string]any{"message": err.Error()}}
		if hasAPI {
			payload = map[string]any{"error": apiErr}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return
	}
	fmt.Fprintf(w, "Error: %v\n", err)
	if hasAPI && apiErr.Recovery != nil {
		if apiErr.Recovery.PartialStdout != "" {
			fmt.Fprintf(w, "Partial stdout:\n%s", apiErr.Recovery.PartialStdout)
			if apiErr.Recovery.PartialStdout[len(apiErr.Recovery.PartialStdout)-1] != '\n' {
				fmt.Fprintln(w)
			}
		}
		if apiErr.Recovery.PartialStderr != "" {
			fmt.Fprintf(w, "Partial stderr:\n%s", apiErr.Recovery.PartialStderr)
			if apiErr.Recovery.PartialStderr[len(apiErr.Recovery.PartialStderr)-1] != '\n' {
				fmt.Fprintln(w)
			}
		}
	}
}
