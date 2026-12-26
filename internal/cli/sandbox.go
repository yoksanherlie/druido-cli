package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
)

type createFlags struct {
	template             string
	cpu                  int
	memoryMB             int
	timeout              float64
	env                  []string
	meta                 []string
	workloadType         string
	strategy             string
	providers            []string
	region               string
	sizeFit              string
	egress               string
	volumes              []string
	autoFailover         bool
	syncAfterExec        bool
	checkpointBeforeExec bool
	maxFailovers         int
}

func (f *createFlags) register(cmd *cobra.Command) {
	fs := cmd.Flags()
	fs.StringVarP(&f.template, "template", "t", "", "Template alias or raw provider image/template")
	fs.IntVar(&f.cpu, "cpu", 0, "Requested vCPUs (>= 1)")
	fs.IntVar(&f.memoryMB, "memory-mb", 0, "Requested memory in MB (>= 128)")
	fs.Float64Var(&f.timeout, "timeout", 0, "Sandbox lifetime in seconds")
	fs.StringArrayVarP(&f.env, "env", "e", nil, "Sandbox environment variable KEY=VALUE (repeatable)")
	fs.StringArrayVar(&f.meta, "meta", nil, "Metadata label KEY=VALUE (repeatable)")
	fs.StringVar(&f.workloadType, "workload-type", "", "Workload type label for grouping stats")
	fs.StringVar(&f.strategy, "strategy", "", "Routing strategy: priority, cheapest, fastest, or reliable")
	fs.StringSliceVar(&f.providers, "provider", nil, "Allow-list of providers (repeatable or comma-separated)")
	fs.StringVar(&f.region, "region", "", "Preferred provider region")
	fs.StringVar(&f.sizeFit, "size-fit", "", "Size-fit policy: demote, strict, or off")
	fs.StringVar(&f.egress, "egress", "", "Outbound network policy: allow or none")
	fs.StringArrayVar(&f.volumes, "volume", nil, "Mount a volume: vol_id[:/path[:mode]] (repeatable)")
	fs.BoolVar(&f.autoFailover, "auto-failover", false, "Automatically fail over to another provider on compute loss")
	fs.BoolVar(&f.syncAfterExec, "sync-after-exec", false, "Flush mounted volumes after each exec and write_file")
	fs.BoolVar(&f.checkpointBeforeExec, "checkpoint-before-exec", false, "Take a checkpoint before each exec for idempotent replay")
	fs.IntVar(&f.maxFailovers, "max-failovers", 0, "Maximum automatic failovers (0 uses server default)")
}

func parseVolumeFlag(raw string) (client.MountRequest, error) {
	parts := strings.Split(raw, ":")
	if len(parts) > 3 || strings.TrimSpace(parts[0]) == "" {
		return client.MountRequest{}, fmt.Errorf("invalid --volume %q: expected vol_id[:/path[:mode]]", raw)
	}
	req := client.MountRequest{VolumeID: strings.TrimSpace(parts[0])}
	if len(parts) >= 2 && parts[1] != "" {
		if !strings.HasPrefix(parts[1], "/") {
			return client.MountRequest{}, fmt.Errorf("invalid --volume %q: mount path must be absolute", raw)
		}
		req.Path = parts[1]
	}
	if len(parts) == 3 && parts[2] != "" {
		req.Mode = client.MountMode(parts[2])
	}
	return req, nil
}

func (f *createFlags) buildRequest(cmd *cobra.Command) (client.CreateSandboxRequest, error) {
	req := client.CreateSandboxRequest{
		Template:     f.template,
		WorkloadType: f.workloadType,
	}
	if cmd.Flags().Changed("cpu") {
		v := f.cpu
		req.CPU = &v
	}
	if cmd.Flags().Changed("memory-mb") {
		v := f.memoryMB
		req.MemoryMB = &v
	}
	if cmd.Flags().Changed("timeout") {
		ts, err := client.SecondsToTimeoutS(f.timeout)
		if err != nil {
			return req, err
		}
		req.TimeoutS = &ts
	}
	var err error
	if req.Env, err = parseKeyValuePairs(f.env, "--env"); err != nil {
		return req, err
	}
	if req.Metadata, err = parseKeyValuePairs(f.meta, "--meta"); err != nil {
		return req, err
	}
	if f.strategy != "" || len(f.providers) > 0 || f.region != "" || f.sizeFit != "" {
		req.Routing = &client.RoutingOptions{
			Strategy:  client.RoutingStrategy(f.strategy),
			Providers: f.providers,
			Region:    f.region,
			SizeFit:   client.SizeFit(f.sizeFit),
		}
	}
	if f.egress != "" {
		req.Network = &client.NetworkOptions{Egress: client.NetworkEgress(f.egress)}
	}
	for _, raw := range f.volumes {
		m, err := parseVolumeFlag(raw)
		if err != nil {
			return req, err
		}
		req.Mounts = append(req.Mounts, m)
	}
	fs := cmd.Flags()
	if fs.Changed("auto-failover") || fs.Changed("sync-after-exec") || fs.Changed("checkpoint-before-exec") || fs.Changed("max-failovers") {
		req.Portability = &client.PortabilityPolicy{
			AutoFailover:         f.autoFailover,
			SyncAfterExec:        f.syncAfterExec,
			CheckpointBeforeExec: f.checkpointBeforeExec,
			MaxFailovers:         f.maxFailovers,
		}
	}
	return req, nil
}

func formatMounts(mounts []client.SandboxMount) string {
	if len(mounts) == 0 {
		return "-"
	}
	parts := make([]string, len(mounts))
	for i, m := range mounts {
		parts[i] = fmt.Sprintf("%s:%s(%s)", m.VolumeID, m.Path, m.Mode)
	}
	return strings.Join(parts, ", ")
}

func formatPortability(p *client.PortabilityPolicy) string {
	if p == nil {
		return ""
	}
	var flags []string
	if p.AutoFailover {
		flags = append(flags, "auto_failover")
	}
	if p.SyncAfterExec {
		flags = append(flags, "sync_after_exec")
	}
	if p.CheckpointBeforeExec {
		flags = append(flags, "checkpoint_before_exec")
	}
	if p.MaxFailovers > 0 {
		flags = append(flags, fmt.Sprintf("max_failovers=%d", p.MaxFailovers))
	}
	return strings.Join(flags, ", ")
}

func writePortabilityFields(w io.Writer, sb client.Sandbox) {
	if sb.ComputeGeneration > 0 {
		fmt.Fprintf(w, "Generation:\t%d\n", sb.ComputeGeneration)
	}
	if sb.FailoverCount > 0 {
		fmt.Fprintf(w, "Failovers:\t%d\n", sb.FailoverCount)
	}
	if len(sb.Mounts) > 0 {
		fmt.Fprintf(w, "Mounts:\t%s\n", formatMounts(sb.Mounts))
	}
	if pol := formatPortability(sb.Portability); pol != "" {
		fmt.Fprintf(w, "Portability:\t%s\n", pol)
	}
}

func newSandboxCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "sandbox",
		Aliases: []string{"sbx"},
		Short:   "Create, inspect, list, and manage sandboxes",
	}
	cmd.AddCommand(
		newSandboxCreateCmd(app),
		newSandboxListCmd(app),
		newSandboxGetCmd(app),
		newSandboxTimeoutCmd(app),
		newSandboxMigrateCmd(app),
		newSandboxRecoverCmd(app),
		newSandboxDeleteCmd(app),
		newExecCmd(app),
	)
	return cmd
}

func newSandboxCreateCmd(app *App) *cobra.Command {
	var (
		cf    createFlags
		quiet bool
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new sandbox",
		RunE: func(cmd *cobra.Command, _ []string) error {
			req, err := cf.buildRequest(cmd)
			if err != nil {
				return err
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}
			res, err := c.CreateSandbox(cmd.Context(), req)
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(res)
			}
			if quiet {
				fmt.Fprintln(app.Streams.Out, res.ID)
				return nil
			}
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintf(tw, "ID:\t%s\n", res.ID)
			fmt.Fprintf(tw, "Provider:\t%s\n", res.Provider)
			if res.Region != "" {
				fmt.Fprintf(tw, "Region:\t%s\n", res.Region)
			}
			fmt.Fprintf(tw, "State:\t%s\n", res.State)
			fmt.Fprintf(tw, "Template:\t%s\n", res.Template)
			fmt.Fprintf(tw, "Resources:\t%d vCPU / %d MB\n", res.CPU, res.MemoryMB)
			fmt.Fprintf(tw, "Egress:\t%s\n", res.Network.Egress)
			fmt.Fprintf(tw, "Strategy:\t%s (attempts: %d, cold: %t)\n", res.Routing.Strategy, len(res.Routing.Attempts), res.Cold)
			writePortabilityFields(tw, res.Sandbox)
			fmt.Fprintf(tw, "Expires:\t%s\n", res.ExpiresAt.UTC().Format(time.RFC3339))
			return tw.Flush()
		},
	}
	cf.register(cmd)
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Print only the sandbox ID")
	return cmd
}

func newSandboxListCmd(app *App) *cobra.Command {
	var (
		state    string
		provider string
		limit    int
		quiet    bool
	)
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List sandboxes",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			items, err := c.ListSandboxes(cmd.Context(), client.ListSandboxesOptions{
				State:    client.SandboxState(state),
				Provider: provider,
				Limit:    limit,
			})
			if err != nil {
				return err
			}
			if app.flagJSON {
				if items == nil {
					items = []client.Sandbox{}
				}
				return app.writeJSON(items)
			}
			if quiet {
				for _, sb := range items {
					fmt.Fprintln(app.Streams.Out, sb.ID)
				}
				return nil
			}
			if len(items) == 0 {
				fmt.Fprintln(app.Streams.Out, "No sandboxes found.")
				return nil
			}
			now := time.Now().UTC()
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintln(tw, "ID\tSTATE\tPROVIDER\tGEN\tTEMPLATE\tSIZE\tEGRESS\tMOUNTS\tEXPIRES")
			for _, sb := range items {
				exp := "-"
				if sb.State == client.StateEnded && sb.EndReason != "" {
					exp = string(sb.EndReason)
				} else if !sb.ExpiresAt.IsZero() {
					if d := sb.ExpiresAt.Sub(now); d <= 0 {
						exp = "expired"
					} else {
						exp = d.Round(time.Second).String()
					}
				}
				gen := sb.ComputeGeneration
				if gen <= 0 {
					gen = 1
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%dvCPU/%dMB\t%s\t%s\t%s\n",
					sb.ID, sb.State, sb.Provider, gen, sb.Template, sb.CPU, sb.MemoryMB, sb.Network.Egress, formatMounts(sb.Mounts), exp)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "Filter by state: running, stopped, or ended")
	cmd.Flags().StringVar(&provider, "provider", "", "Filter by provider name")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of sandboxes (1-1000)")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Print only sandbox IDs")
	return cmd
}

func newSandboxGetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "get <sandbox-id>",
		Aliases: []string{"info"},
		Short:   "Get detailed status and metadata for a sandbox",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			sb, err := c.GetSandbox(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(sb)
			}
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintf(tw, "ID:\t%s\n", sb.ID)
			fmt.Fprintf(tw, "State:\t%s\n", sb.State)
			fmt.Fprintf(tw, "Provider:\t%s\n", sb.Provider)
			if sb.Region != "" {
				fmt.Fprintf(tw, "Region:\t%s\n", sb.Region)
			}
			fmt.Fprintf(tw, "Template:\t%s\n", sb.Template)
			fmt.Fprintf(tw, "Resources:\t%d vCPU / %d MB\n", sb.CPU, sb.MemoryMB)
			fmt.Fprintf(tw, "Timeout:\t%ds\n", sb.TimeoutS)
			fmt.Fprintf(tw, "Workload:\t%s\n", sb.WorkloadType)
			fmt.Fprintf(tw, "Strategy:\t%s\n", sb.Strategy)
			fmt.Fprintf(tw, "Egress:\t%s\n", sb.Network.Egress)
			writePortabilityFields(tw, sb)
			fmt.Fprintf(tw, "Created:\t%s\n", sb.CreatedAt.UTC().Format(time.RFC3339))
			fmt.Fprintf(tw, "Expires:\t%s\n", sb.ExpiresAt.UTC().Format(time.RFC3339))
			if sb.EndedAt != nil {
				fmt.Fprintf(tw, "Ended:\t%s (%s)\n", sb.EndedAt.UTC().Format(time.RFC3339), sb.EndReason)
			}
			if sb.EstCostUSD != nil {
				fmt.Fprintf(tw, "Est. Cost:\t$%.6f\n", *sb.EstCostUSD)
			}
			if len(sb.Metadata) > 0 {
				fmt.Fprintf(tw, "Metadata:\t%s\n", formatMap(sb.Metadata))
			}
			return tw.Flush()
		},
	}
}

func newSandboxTimeoutCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "timeout <sandbox-id> <seconds>",
		Short: "Reset a sandbox's remaining lifetime (in seconds from now)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			sec, err := strconv.ParseFloat(args[1], 64)
			if err != nil {
				return fmt.Errorf("invalid timeout %q: %w", args[1], err)
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}
			sb, err := c.SetSandboxTimeout(cmd.Context(), args[0], sec)
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(sb)
			}
			fmt.Fprintf(app.Streams.Out, "Updated %s timeout to %ds (expires %s)\n",
				sb.ID, sb.TimeoutS, sb.ExpiresAt.UTC().Format(time.RFC3339))
			return nil
		},
	}
}

func newSandboxMigrateCmd(app *App) *cobra.Command {
	var (
		providers      []string
		region         string
		strategy       string
		excludeCurrent bool
		force          bool
	)
	cmd := &cobra.Command{
		Use:   "migrate <sandbox-id>",
		Short: "Live-migrate a portable sandbox to another provider",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := client.MigrateSandboxRequest{
				Providers: providers,
				Region:    region,
				Strategy:  client.RoutingStrategy(strategy),
				Force:     force,
			}
			if cmd.Flags().Changed("exclude-current") {
				v := excludeCurrent
				req.ExcludeCurrent = &v
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}
			res, err := c.MigrateSandbox(cmd.Context(), args[0], req)
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(res)
			}
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintf(tw, "ID:\t%s\n", res.Sandbox.ID)
			fmt.Fprintf(tw, "Previous:\t%s\n", res.PreviousProvider)
			fmt.Fprintf(tw, "Provider:\t%s\n", res.Sandbox.Provider)
			if res.Sandbox.Region != "" {
				fmt.Fprintf(tw, "Region:\t%s\n", res.Sandbox.Region)
			}
			fmt.Fprintf(tw, "Generation:\t%d\n", res.ComputeGeneration)
			fmt.Fprintf(tw, "Strategy:\t%s (attempts: %d)\n", res.Routing.Strategy, len(res.Routing.Attempts))
			if len(res.Sandbox.Mounts) > 0 {
				fmt.Fprintf(tw, "Mounts:\t%s\n", formatMounts(res.Sandbox.Mounts))
			}
			return tw.Flush()
		},
	}
	fs := cmd.Flags()
	fs.StringSliceVar(&providers, "provider", nil, "Allow-list of target providers (repeatable or comma-separated)")
	fs.StringVar(&region, "region", "", "Preferred target provider region")
	fs.StringVar(&strategy, "strategy", "", "Routing strategy: priority, cheapest, fastest, or reliable")
	fs.BoolVar(&excludeCurrent, "exclude-current", true, "Exclude the sandbox's current provider from routing")
	fs.BoolVar(&force, "force", false, "Force migration even if an exec is in flight")
	return cmd
}

func newSandboxRecoverCmd(app *App) *cobra.Command {
	var (
		providers         []string
		region            string
		strategy          string
		timeout           float64
		restoreCheckpoint string
	)
	cmd := &cobra.Command{
		Use:   "recover <sandbox-id>",
		Short: "Recover a stopped or lost portable sandbox onto fresh compute",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := client.RecoverSandboxRequest{
				Providers:         providers,
				Region:            region,
				Strategy:          client.RoutingStrategy(strategy),
				RestoreCheckpoint: restoreCheckpoint,
			}
			if cmd.Flags().Changed("timeout") {
				ts, err := client.SecondsToTimeoutS(timeout)
				if err != nil {
					return err
				}
				req.TimeoutS = &ts
			}
			c, _, err := app.client()
			if err != nil {
				return err
			}
			res, err := c.RecoverSandbox(cmd.Context(), args[0], req)
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(res)
			}
			tw := newTabWriter(app.Streams.Out)
			fmt.Fprintf(tw, "ID:\t%s\n", res.Sandbox.ID)
			fmt.Fprintf(tw, "Provider:\t%s\n", res.Sandbox.Provider)
			if res.Sandbox.Region != "" {
				fmt.Fprintf(tw, "Region:\t%s\n", res.Sandbox.Region)
			}
			fmt.Fprintf(tw, "State:\t%s\n", res.Sandbox.State)
			fmt.Fprintf(tw, "Volume Dirty:\t%t\n", res.VolumeDirty)
			writePortabilityFields(tw, res.Sandbox)
			fmt.Fprintf(tw, "Expires:\t%s\n", res.Sandbox.ExpiresAt.UTC().Format(time.RFC3339))
			return tw.Flush()
		},
	}
	fs := cmd.Flags()
	fs.StringSliceVar(&providers, "provider", nil, "Allow-list of target providers (repeatable or comma-separated)")
	fs.StringVar(&region, "region", "", "Preferred target provider region")
	fs.StringVar(&strategy, "strategy", "", "Routing strategy: priority, cheapest, fastest, or reliable")
	fs.Float64Var(&timeout, "timeout", 0, "Sandbox lifetime in seconds")
	fs.StringVar(&restoreCheckpoint, "restore-checkpoint", "", "Checkpoint name to restore on writable mounts before booting")
	return cmd
}

func newSandboxDeleteCmd(app *App) *cobra.Command {
	var missingOK bool
	cmd := &cobra.Command{
		Use:     "delete <sandbox-id> [sandbox-id...]",
		Aliases: []string{"rm"},
		Short:   "Destroy one or more sandboxes",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := app.client()
			if err != nil {
				return err
			}
			deleted := make([]string, 0, len(args))
			for _, id := range args {
				if err := c.DeleteSandbox(cmd.Context(), id, missingOK); err != nil {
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
	cmd.Flags().BoolVar(&missingOK, "missing-ok", false, "Do not fail if a sandbox does not exist (404)")
	return cmd
}
