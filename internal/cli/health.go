package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newHealthCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "Check Druido server liveness (/healthz)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, cfg, err := a.client()
			if err != nil {
				return err
			}
			h, err := c.Health(cmd.Context())
			if err != nil {
				return err
			}
			if a.flagJSON {
				return a.writeJSON(h)
			}
			fmt.Fprintf(a.streams.Out, "%s (%s)\n", h.Status, cfg.BaseURL)
			return nil
		},
	}
}
