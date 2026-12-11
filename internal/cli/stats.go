package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/yoksanherlie/druido-cli/internal/client"
)

func newStatsCmd(app *App) *cobra.Command {
	var (
		sinceStr   string
		untilStr   string
		groupByStr string
	)
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Show operation latency, failure rate, cost, and routing strategy analytics",
		RunE: func(cmd *cobra.Command, _ []string) error {
			now := time.Now().UTC()
			var opts client.GetStatsOptions

			if sinceStr != "" {
				t, err := parseTimeOrRelative(sinceStr, now)
				if err != nil {
					return fmt.Errorf("--since: %w", err)
				}
				opts.Since = &t
			}
			if untilStr != "" {
				t, err := parseTimeOrRelative(untilStr, now)
				if err != nil {
					return fmt.Errorf("--until: %w", err)
				}
				opts.Until = &t
			}
			if cmd.Flags().Changed("group-by") {
				var dims []client.GroupByDimension
				if strings.TrimSpace(groupByStr) != "" {
					for _, raw := range strings.Split(groupByStr, ",") {
						d := client.GroupByDimension(strings.TrimSpace(raw))
						switch d {
						case client.GroupByProvider, client.GroupByRegion, client.GroupByWorkloadType, client.GroupByLabel:
							dims = append(dims, d)
						default:
							return fmt.Errorf("invalid --group-by dimension %q: must be provider, region, workload_type, or label", raw)
						}
					}
				} else {
					dims = []client.GroupByDimension{}
				}
				opts.GroupBy = &dims
			}

			c, _, err := app.client()
			if err != nil {
				return err
			}
			report, err := c.GetStats(cmd.Context(), opts)
			if err != nil {
				return err
			}
			if app.flagJSON {
				return app.writeJSON(report)
			}

			fmt.Fprintf(app.Streams.Out, "Window: %s -> %s\n",
				report.Since.UTC().Format(time.RFC3339), report.Until.UTC().Format(time.RFC3339))

			if len(report.Operations) == 0 && len(report.Cost) == 0 && len(report.Strategies) == 0 {
				fmt.Fprintln(app.Streams.Out, "No operations recorded in this window.")
				return nil
			}

			if len(report.Operations) > 0 {
				fmt.Fprintln(app.Streams.Out, "\nOperations:")
				tw := newTabWriter(app.Streams.Out)
				fmt.Fprintln(tw, "PROVIDER\tWORKLOAD\tLABEL\tOP\tCOUNT\tFAIL_RATE\tP50_MS\tP95_MS")
				for _, op := range report.Operations {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%.1f%%\t%.1f\t%.1f\n",
						dashEmpty(op.Provider), dashEmpty(op.WorkloadType), dashEmpty(op.Label),
						op.Op, op.Count, op.FailureRate*100, op.LatencyMS.P50, op.LatencyMS.P95)
				}
				if err := tw.Flush(); err != nil {
					return err
				}
			}

			if len(report.Cost) > 0 {
				fmt.Fprintln(app.Streams.Out, "\nCost:")
				tw := newTabWriter(app.Streams.Out)
				fmt.Fprintln(tw, "PROVIDER\tWORKLOAD\tSANDBOXES\tEXECS\tTOTAL_USD\tUSD_PER_EXEC")
				for _, cost := range report.Cost {
					total := cost.TotalCostUSD
					fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\t%s\n",
						dashEmpty(cost.Provider), dashEmpty(cost.WorkloadType),
						cost.Sandboxes, cost.SuccessfulExecs,
						formatCost(&total), formatCost(cost.CostPerSuccessfulExecUSD))
				}
				if err := tw.Flush(); err != nil {
					return err
				}
			}

			if len(report.Strategies) > 0 {
				fmt.Fprintln(app.Streams.Out, "\nStrategies:")
				tw := newTabWriter(app.Streams.Out)
				fmt.Fprintln(tw, "STRATEGY\tCHOSEN\tDECISIONS\tSUCCESSES\tFAILOVERS\tCREATE_P50_MS")
				for _, s := range report.Strategies {
					fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%.1f\n",
						s.Strategy, dashEmpty(s.Chosen), s.Decisions, s.Successes, s.Failovers, s.CreateLatencyMS.P50)
				}
				if err := tw.Flush(); err != nil {
					return err
				}
			}

			return nil
		},
	}
	cmd.Flags().StringVar(&sinceStr, "since", "", "Start of window: RFC 3339 or relative duration (e.g. 1h, 24h, 7d)")
	cmd.Flags().StringVar(&untilStr, "until", "", "End of window: RFC 3339 or relative duration")
	cmd.Flags().StringVar(&groupByStr, "group-by", "", "Comma-separated dimensions (provider,region,workload_type,label); empty \"\" for single overall group")
	return cmd
}

func dashEmpty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
