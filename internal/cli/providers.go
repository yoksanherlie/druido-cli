package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newProvidersCmd(app *App) *cobra.Command {
	var window int
	cmd := &cobra.Command{
		Use:   "providers",
		Short: "List configured providers with health, breaker state, capabilities, and rolling stats",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			var windowPtr *int
			if cmd.Flags().Changed("window") {
				v := window
				windowPtr = &v
			}
			res, err := c.ListProviders(cmd.Context(), windowPtr)
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(res)
			}
			if len(res.Providers) == 0 {
				fmt.Fprintln(app.Streams.Out, "No providers configured.")
				return nil
			}
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintln(tw, "PROVIDER\tHEALTH\tBREAKER\tEGRESS_NONE\tDEFAULT_TEMPLATE\tREGIONS")
			for _, p := range res.Providers {
				breaker := "-"
				if p.Routing != nil {
					breaker = string(p.Routing.State)
				}
				tmpl := p.Capabilities.DefaultTemplate
				if tmpl == "" {
					tmpl = "-"
				}
				regions := "-"
				if len(p.Regions) > 0 {
					regions = strings.Join(p.Regions, ",")
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\t%s\n",
					p.Name, p.Health, breaker, p.Capabilities.EgressNone, tmpl, regions)
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			for _, p := range res.Providers {
				for _, w := range p.Warnings {
					fmt.Fprintf(app.Streams.ErrOut, "Warning (%s): %s\n", p.Name, w)
				}
			}
			if res.Telemetry != nil && (res.Telemetry.Dropped > 0 || res.Telemetry.Failed > 0) {
				fmt.Fprintf(app.Streams.ErrOut, "Telemetry: enqueued=%d written=%d failed=%d dropped=%d queued=%d\n",
					res.Telemetry.Enqueued, res.Telemetry.Written, res.Telemetry.Failed, res.Telemetry.Dropped, res.Telemetry.Queued)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&window, "window", 3600, "Rolling stats window in seconds")
	return cmd
}
