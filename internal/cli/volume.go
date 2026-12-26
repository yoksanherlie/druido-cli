package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
)

func newVolumeCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "volume",
		Aliases: []string{"vol"},
		Short:   "Create, inspect, sync, checkpoint, fork, and manage persistent volumes",
	}
	cmd.AddCommand(
		newVolumeCreateCmd(app),
		newVolumeListCmd(app),
		newVolumeGetCmd(app),
		newVolumeDeleteCmd(app),
		newVolumeSyncCmd(app),
		newVolumeCheckpointCmd(app),
		newVolumeForkCmd(app),
		newVolumeFilesCmd(app),
	)
	return cmd
}

func (a *App) printVolume(vol client.Volume, quiet bool) error {
	if a.flagJSON {
		return a.writeJSON(vol)
	}
	if quiet {
		fmt.Fprintln(a.Streams.Out, vol.ID)
		return nil
	}
	tw := newTabWriter(a.Streams.Out)
	fmt.Fprintf(tw, "ID:\t%s\n", vol.ID)
	if vol.Name != "" {
		fmt.Fprintf(tw, "Name:\t%s\n", vol.Name)
	}
	fmt.Fprintf(tw, "State:\t%s\n", vol.State)
	fmt.Fprintf(tw, "Backend:\t%s\n", vol.Backend)
	if vol.Region != "" {
		fmt.Fprintf(tw, "Region:\t%s\n", vol.Region)
	}
	if vol.CredentialSource != "" {
		fmt.Fprintf(tw, "Credentials:\t%s\n", vol.CredentialSource)
	}
	fmt.Fprintf(tw, "Lease Epoch:\t%d\n", vol.LeaseEpoch)
	if vol.ActiveSandboxID != "" {
		fmt.Fprintf(tw, "Attached To:\t%s\n", vol.ActiveSandboxID)
	}
	fmt.Fprintf(tw, "Dirty:\t%t\n", vol.Dirty)
	if vol.LastSyncedAt != nil {
		fmt.Fprintf(tw, "Last Synced:\t%s\n", vol.LastSyncedAt.UTC().Format(time.RFC3339))
	}
	if vol.LastCheckpoint != "" {
		fmt.Fprintf(tw, "Last Checkpoint:\t%s\n", vol.LastCheckpoint)
	}
	fmt.Fprintf(tw, "Created:\t%s\n", vol.CreatedAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(tw, "Updated:\t%s\n", vol.UpdatedAt.UTC().Format(time.RFC3339))
	if len(vol.Metadata) > 0 {
		fmt.Fprintf(tw, "Metadata:\t%s\n", formatMap(vol.Metadata))
	}
	return tw.Flush()
}

func formatMap(m map[string]string) string {
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, ", ")
}

type volumeCreateFlags struct {
	name    string
	backend string
	region  string
	meta    []string
	quiet   bool
}

func (f *volumeCreateFlags) register(cmd *cobra.Command) {
	fs := cmd.Flags()
	fs.StringVar(&f.name, "name", "", "Optional unique volume name")
	fs.StringVar(&f.backend, "backend", "", "Storage backend (e.g. archil, local, fake)")
	fs.StringVar(&f.region, "region", "", "Preferred storage region")
	fs.StringArrayVar(&f.meta, "meta", nil, "Metadata label KEY=VALUE (repeatable)")
	fs.BoolVarP(&f.quiet, "quiet", "q", false, "Print only the volume ID")
}

func (f *volumeCreateFlags) buildRequest(fromVolumeID, fromCheckpoint string) (client.CreateVolumeRequest, error) {
	meta, err := parseKeyValuePairs(f.meta, "--meta")
	if err != nil {
		return client.CreateVolumeRequest{}, err
	}
	return client.CreateVolumeRequest{
		Name:           f.name,
		Backend:        f.backend,
		Region:         f.region,
		Metadata:       meta,
		FromVolumeID:   fromVolumeID,
		FromCheckpoint: fromCheckpoint,
	}, nil
}

func newVolumeCreateCmd(app *App) *cobra.Command {
	var vf volumeCreateFlags
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a persistent volume",
		RunE: func(cmd *cobra.Command, _ []string) error {
			req, err := vf.buildRequest("", "")
			if err != nil {
				return err
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}
			vol, err := c.CreateVolume(cmd.Context(), req)
			if err != nil {
				return err
			}
			return app.printVolume(vol, vf.quiet)
		},
	}
	vf.register(cmd)
	return cmd
}

func newVolumeForkCmd(app *App) *cobra.Command {
	var (
		vf         volumeCreateFlags
		checkpoint string
	)
	cmd := &cobra.Command{
		Use:   "fork <volume-id>",
		Short: "Fork a new volume from an existing volume or checkpoint",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req, err := vf.buildRequest(args[0], checkpoint)
			if err != nil {
				return err
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}
			vol, err := c.CreateVolume(cmd.Context(), req)
			if err != nil {
				return err
			}
			return app.printVolume(vol, vf.quiet)
		},
	}
	vf.register(cmd)
	cmd.Flags().StringVar(&checkpoint, "checkpoint", "", "Checkpoint name to fork from")
	return cmd
}

func newVolumeListCmd(app *App) *cobra.Command {
	var (
		backend string
		state   string
		limit   int
		quiet   bool
	)
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List persistent volumes",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			items, err := c.ListVolumes(cmd.Context(), client.ListVolumesOptions{
				Backend: backend,
				State:   client.VolumeState(state),
				Limit:   limit,
			})
			if err != nil {
				return err
			}
			if app.flagJSON {
				if items == nil {
					items = []client.Volume{}
				}
				return app.writeJSON(items)
			}
			if quiet {
				for _, v := range items {
					fmt.Fprintln(app.Streams.Out, v.ID)
				}
				return nil
			}
			if len(items) == 0 {
				fmt.Fprintln(app.Streams.Out, "No volumes found.")
				return nil
			}
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintln(tw, "ID\tNAME\tSTATE\tBACKEND\tREGION\tSOURCE\tATTACHED\tEPOCH\tDIRTY")
			for _, v := range items {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%t\n",
					v.ID, dashEmpty(v.Name), v.State, v.Backend, dashEmpty(v.Region),
					dashEmpty(string(v.CredentialSource)), dashEmpty(v.ActiveSandboxID), v.LeaseEpoch, v.Dirty)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().StringVar(&backend, "backend", "", "Filter by storage backend")
	cmd.Flags().StringVar(&state, "state", "", "Filter by state: creating, ready, deleting, or deleted")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of volumes (1-1000)")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Print only volume IDs")
	return cmd
}

func newVolumeGetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "get <volume-id>",
		Aliases: []string{"info"},
		Short:   "Get detailed status and attachment info for a volume",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			vol, err := c.GetVolume(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return app.printVolume(vol, false)
		},
	}
}

func newVolumeDeleteCmd(app *App) *cobra.Command {
	var (
		force     bool
		missingOK bool
	)
	cmd := &cobra.Command{
		Use:     "delete <volume-id> [volume-id...]",
		Aliases: []string{"rm"},
		Short:   "Delete one or more persistent volumes",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			deleted := make([]string, 0, len(args))
			for _, id := range args {
				if err := c.DeleteVolume(cmd.Context(), id, force, missingOK); err != nil {
					return err
				}
				deleted = append(deleted, id)
			}
			if app.flagJSON {
				return app.writeJSON(map[string]any{"deleted": deleted})
			}
			for _, id := range deleted {
				fmt.Fprintf(app.Streams.Out, "Deleted %s\n", id)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Force-revoke an orphaned attachment and delete")
	cmd.Flags().BoolVar(&missingOK, "missing-ok", false, "Do not fail if a volume does not exist (404)")
	return cmd
}

func newVolumeSyncCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "sync <volume-id>",
		Short: "Flush and mark a volume synced",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			vol, err := c.SyncVolume(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return app.printVolume(vol, false)
		},
	}
}

func newVolumeCheckpointCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "checkpoint",
		Aliases: []string{"chk"},
		Short:   "Create and list immutable volume checkpoints",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "create <volume-id> <name>",
			Short: "Create a named checkpoint for a volume",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				c, _, err := app.client()
				if err != nil {
					return err
				}
				chk, err := c.CreateVolumeCheckpoint(cmd.Context(), args[0], args[1])
				if err != nil {
					return err
				}
				if app.flagJSON {
					return app.writeJSON(chk)
				}
				tw := newTabWriter(app.Streams.Out)
				fmt.Fprintf(tw, "ID:\t%s\n", chk.ID)
				fmt.Fprintf(tw, "Volume:\t%s\n", chk.VolumeID)
				fmt.Fprintf(tw, "Name:\t%s\n", chk.Name)
				fmt.Fprintf(tw, "Created:\t%s\n", chk.CreatedAt.UTC().Format(time.RFC3339))
				return tw.Flush()
			},
		},
		&cobra.Command{
			Use:     "list <volume-id>",
			Aliases: []string{"ls"},
			Short:   "List checkpoints of a volume",
			Args:    cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				c, _, err := app.client()
				if err != nil {
					return err
				}
				items, err := c.ListVolumeCheckpoints(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if app.flagJSON {
					if items == nil {
						items = []client.VolumeCheckpoint{}
					}
					return app.writeJSON(items)
				}
				if len(items) == 0 {
					fmt.Fprintln(app.Streams.Out, "No checkpoints found.")
					return nil
				}
				tw := newTabWriter(app.Streams.Out)
				fmt.Fprintln(tw, "ID\tNAME\tCREATED")
				for _, chk := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\n", chk.ID, chk.Name, chk.CreatedAt.UTC().Format(time.RFC3339))
				}
				return tw.Flush()
			},
		},
	)
	return cmd
}

func newVolumeFilesCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "files",
		Aliases: []string{"fs"},
		Short:   "List, read, and write files directly inside a volume",
	}
	cmd.AddCommand(
		newVolumeFilesListCmd(app),
		newVolumeFilesReadCmd(app),
		newVolumeFilesWriteCmd(app),
	)
	return cmd
}

func newVolumeFilesListCmd(app *App) *cobra.Command {
	var dirFlag string
	cmd := &cobra.Command{
		Use:     "list <volume-id> [dir]",
		Aliases: []string{"ls"},
		Short:   "List entries in a volume directory",
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := dirFlag
			if len(args) == 2 {
				dir = args[1]
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}
			entries, err := c.ListVolumeFiles(cmd.Context(), args[0], dir)
			if err != nil {
				return err
			}
			if app.flagJSON {
				if entries == nil {
					entries = []client.VolumeFileEntry{}
				}
				return app.writeJSON(entries)
			}
			if len(entries) == 0 {
				fmt.Fprintln(app.Streams.Out, "No files found.")
				return nil
			}
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintln(tw, "TYPE\tSIZE\tMODIFIED\tPATH")
			for _, e := range entries {
				kind := "file"
				if e.IsDir {
					kind = "dir"
				}
				mod := "-"
				if e.ModTime != nil {
					mod = e.ModTime.UTC().Format(time.RFC3339)
				}
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", kind, e.Size, mod, e.Path)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().StringVar(&dirFlag, "dir", "", "Volume-relative directory to list")
	return cmd
}

func newVolumeFilesReadCmd(app *App) *cobra.Command {
	var outputPath string
	cmd := &cobra.Command{
		Use:     "read <volume-id> <remote-path>",
		Aliases: []string{"cat"},
		Short:   "Download a file directly from a volume to stdout or a local path",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			rc, err := c.ReadVolumeFile(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}
			defer rc.Close()
			return app.writeStreamToDest(rc, outputPath, map[string]any{
				"volume_id": args[0],
				"path":      args[1],
			}, args[0]+":"+args[1])
		},
	}
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Write file contents to a local path instead of stdout")
	return cmd
}

func newVolumeFilesWriteCmd(app *App) *cobra.Command {
	var inputPath string
	cmd := &cobra.Command{
		Use:     "write <volume-id> <remote-path>",
		Aliases: []string{"cp"},
		Short:   "Upload a local file or stdin directly into a volume",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			src, closeSrc, err := app.openInputSource(inputPath)
			if err != nil {
				return err
			}
			defer closeSrc()

			c, _, err := app.client()
			if err != nil {
				return err
			}
			if err := c.WriteVolumeFile(cmd.Context(), args[0], args[1], src); err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(map[string]any{
					"volume_id": args[0],
					"path":      args[1],
					"written":   true,
				})
			}
			fmt.Fprintf(app.Streams.Out, "Wrote %s:%s\n", args[0], args[1])
			return nil
		},
	}
	cmd.Flags().StringVarP(&inputPath, "file", "f", "", "Local file path to upload (defaults to stdin)")
	return cmd
}
