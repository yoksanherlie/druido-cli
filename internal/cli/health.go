package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newHealthCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "Check Druido server liveness (/healthz)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, cfg, err := app.client()
			if err != nil {
				return err
			}
			h, err := c.Health(cmd.Context())
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(h)
			}
			fmt.Fprintf(app.Streams.Out, "%s (%s)\n", h.Status, cfg.BaseURL)
			return nil
		},
	}
}
