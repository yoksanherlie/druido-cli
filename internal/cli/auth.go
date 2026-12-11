package cli

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
	"github.com/yoksanherlie/druido-cli/internal/config"
)

func newAuthCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage Druido CLI authentication and endpoint configuration",
	}
	cmd.AddCommand(
		newAuthLoginCmd(app),
		newAuthStatusCmd(app),
		newAuthLogoutCmd(app),
	)
	return cmd
}

func newAuthLoginCmd(app *App) *cobra.Command {
	var (
		apiKeyStdin bool
		noVerify    bool
	)
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Save your Druido API key and base URL to the CLI config file",
		RunE: func(cmd *cobra.Command, _ []string) error {
			resolved, err := app.resolveConfig()
			if err != nil {
				return err
			}

			key := strings.TrimSpace(app.flagAPIKey)
			if apiKeyStdin {
				raw, err := io.ReadAll(app.Streams.In)
				if err != nil {
					return fmt.Errorf("read API key from stdin: %w", err)
				}
				key = strings.TrimSpace(string(raw))
			} else if key == "" {
				fmt.Fprint(app.Streams.ErrOut, "Druido API key (drd_...): ")
				line, err := bufio.NewReader(app.Streams.In).ReadString('\n')
				if err != nil && len(line) == 0 {
					return fmt.Errorf("read API key: %w", err)
				}
				key = strings.TrimSpace(line)
			}
			if key == "" {
				return fmt.Errorf("API key cannot be empty")
			}

			baseURL := resolved.BaseURL
			if !noVerify {
				c := client.New(client.Options{
					BaseURL:        baseURL,
					APIKey:         key,
					RequestTimeout: client.DefaultRequestTimeout,
					Retries:        1,
					UserAgent:      "druido-cli/" + Version,
				})
				if _, err := c.ListProviders(cmd.Context(), nil); err != nil {
					return fmt.Errorf("verify credentials against %s: %w", baseURL, err)
				}
			}

			existing, err := config.Load(resolved.ConfigPath)
			if err != nil {
				return err
			}
			existing.APIKey = key
			if app.flagBaseURL != "" || existing.BaseURL == "" {
				existing.BaseURL = baseURL
			}
			if err := config.Save(resolved.ConfigPath, existing); err != nil {
				return err
			}

			if app.flagJSON {
				return app.writeJSON(map[string]any{
					"config_path": resolved.ConfigPath,
					"base_url":    existing.BaseURL,
					"api_key":     config.MaskAPIKey(key),
					"verified":    !noVerify,
				})
			}
			fmt.Fprintf(app.Streams.Out, "Saved credentials for %s to %s (%s)\n",
				existing.BaseURL, resolved.ConfigPath, config.MaskAPIKey(key))
			return nil
		},
	}
	cmd.Flags().BoolVar(&apiKeyStdin, "api-key-stdin", false, "Read API key from standard input")
	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "Skip verifying credentials against the server")
	return cmd
}

func newAuthStatusCmd(app *App) *cobra.Command {
	var noVerify bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show active configuration sources and verify authentication",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, cfg, err := app.client()
			if err != nil {
				return err
			}

			authenticated := false
			var authErr string
			if cfg.APIKey != "" && !noVerify {
				if _, err := c.ListProviders(cmd.Context(), nil); err != nil {
					authErr = err.Error()
				} else {
					authenticated = true
				}
			}

			if app.flagJSON {
				out := map[string]any{
					"config_path":            cfg.ConfigPath,
					"base_url":               cfg.BaseURL,
					"base_url_source":        cfg.BaseURLSource,
					"api_key":                config.MaskAPIKey(cfg.APIKey),
					"api_key_source":         cfg.APIKeySource,
					"request_timeout":        cfg.RequestTimeout,
					"request_timeout_source": cfg.RequestTimeoutSource,
				}
				if !noVerify {
					out["authenticated"] = authenticated
					if authErr != "" {
						out["auth_error"] = authErr
					}
				}
				return app.writeJSON(out)
			}

			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintf(tw, "Config:\t%s\n", cfg.ConfigPath)
			fmt.Fprintf(tw, "Base URL:\t%s\t(%s)\n", cfg.BaseURL, cfg.BaseURLSource)
			fmt.Fprintf(tw, "API Key:\t%s\t(%s)\n", config.MaskAPIKey(cfg.APIKey), cfg.APIKeySource)
			fmt.Fprintf(tw, "Timeout:\t%gs\t(%s)\n", cfg.RequestTimeout, cfg.RequestTimeoutSource)
			if !noVerify {
				if cfg.APIKey == "" {
					fmt.Fprintf(tw, "Auth:\tnot configured\n")
				} else if authenticated {
					fmt.Fprintf(tw, "Auth:\tok\n")
				} else {
					fmt.Fprintf(tw, "Auth:\tfailed (%s)\n", authErr)
				}
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "Do not make a network call to verify the API key")
	return cmd
}

func newAuthLogoutCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove stored API key from the CLI config file",
		RunE: func(_ *cobra.Command, _ []string) error {
			resolved, err := app.resolveConfig()
			if err != nil {
				return err
			}
			existing, err := config.Load(resolved.ConfigPath)
			if err != nil {
				return err
			}
			existing.APIKey = ""
			if err := config.Save(resolved.ConfigPath, existing); err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(map[string]any{
					"config_path": resolved.ConfigPath,
					"logged_out":  true,
				})
			}
			fmt.Fprintf(app.Streams.Out, "Removed stored API key from %s\n", resolved.ConfigPath)
			return nil
		},
	}
}
