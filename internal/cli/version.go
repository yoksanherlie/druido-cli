package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newVersionCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print CLI version and build info",
		RunE: func(_ *cobra.Command, _ []string) error {
			if a.flagJSON {
				return a.writeJSON(map[string]string{
					"version": Version,
					"commit":  Commit,
					"date":    Date,
				})
			}
			fmt.Fprintf(a.streams.Out, "druido %s (commit %s, built %s)\n", Version, Commit, Date)
			return nil
		},
	}
}
