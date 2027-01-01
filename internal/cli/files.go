package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

func (a *app) writeStreamToDest(rc io.Reader, outputPath string, meta map[string]any, label string) error {
	if outputPath != "" && outputPath != "-" {
		f, err := os.Create(outputPath)
		if err != nil {
			return fmt.Errorf("create output file %s: %w", outputPath, err)
		}
		n, copyErr := io.Copy(f, rc)
		closeErr := f.Close()
		if copyErr != nil {
			return fmt.Errorf("write %s: %w", outputPath, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close %s: %w", outputPath, closeErr)
		}
		if a.flagJSON {
			meta["output"] = outputPath
			meta["bytes"] = n
			return a.writeJSON(meta)
		}
		fmt.Fprintf(a.streams.Out, "Downloaded %d bytes (%s) to %s\n", n, label, outputPath)
		return nil
	}
	if _, err := io.Copy(a.streams.Out, rc); err != nil {
		return fmt.Errorf("stream file to stdout: %w", err)
	}
	return nil
}

func (a *app) openInputSource(inputPath string) (io.Reader, func(), error) {
	if inputPath == "" || inputPath == "-" {
		return a.streams.In, func() {}, nil
	}
	f, err := os.Open(inputPath)
	if err != nil {
		return nil, func() {}, fmt.Errorf("open input file %s: %w", inputPath, err)
	}
	return f, func() { _ = f.Close() }, nil
}

func newFilesCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "files",
		Aliases: []string{"fs"},
		Short:   "Read and write files inside a sandbox",
	}
	cmd.AddCommand(
		newFilesReadCmd(a),
		newFilesWriteCmd(a),
	)
	return cmd
}

func newFilesReadCmd(a *app) *cobra.Command {
	var (
		outputPath string
		label      string
	)
	cmd := &cobra.Command{
		Use:     "read <sandbox-id> <remote-path>",
		Aliases: []string{"cat"},
		Short:   "Download a file from a sandbox to stdout or a local path",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := a.client()
			if err != nil {
				return err
			}
			rc, err := c.ReadFile(cmd.Context(), args[0], args[1], label)
			if err != nil {
				return err
			}
			defer rc.Close()
			return a.writeStreamToDest(rc, outputPath, map[string]any{
				"sandbox_id": args[0],
				"path":       args[1],
			}, args[0]+":"+args[1])
		},
	}
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Write file contents to a local path instead of stdout")
	cmd.Flags().StringVar(&label, "label", "", "Operation label for grouping stats")
	return cmd
}

func newFilesWriteCmd(a *app) *cobra.Command {
	var (
		inputPath string
		label     string
	)
	cmd := &cobra.Command{
		Use:     "write <sandbox-id> <remote-path>",
		Aliases: []string{"cp"},
		Short:   "Upload a local file or stdin into a sandbox",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			src, closeSrc, err := a.openInputSource(inputPath)
			if err != nil {
				return err
			}
			defer closeSrc()

			c, _, err := a.client()
			if err != nil {
				return err
			}
			if err := c.WriteFile(cmd.Context(), args[0], args[1], label, src); err != nil {
				return err
			}
			if a.flagJSON {
				return a.writeJSON(map[string]any{
					"sandbox_id": args[0],
					"path":       args[1],
					"written":    true,
				})
			}
			fmt.Fprintf(a.streams.Out, "Wrote %s:%s\n", args[0], args[1])
			return nil
		},
	}
	cmd.Flags().StringVarP(&inputPath, "file", "f", "", "Local file path to upload (defaults to stdin)")
	cmd.Flags().StringVar(&label, "label", "", "Operation label for grouping stats")
	return cmd
}
