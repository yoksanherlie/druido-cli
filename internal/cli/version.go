package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newVersionCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print CLI version and build info",
		RunE: func(_ *cobra.Command, _ []string) error {
			if app.flagJSON {
				return app.writeJSON(map[string]string{
					"version": Version,
					"commit":  Commit,
					"date":    Date,
				})
			}
			fmt.Fprintf(app.Streams.Out, "druido %s (commit %s, built %s)\n", Version, Commit, Date)
			return nil
		},
	}
}
