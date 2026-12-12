package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

func newTabWriter(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
}

func dashEmpty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func parseKeyValuePairs(items []string, flagName string) (map[string]string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(items))
	for _, item := range items {
		k, v, ok := strings.Cut(item, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("invalid %s %q: expected KEY=VALUE", flagName, item)
		}
		out[k] = v
	}
	return out, nil
}

// parseTimeOrRelative parses an RFC 3339 timestamp or a relative duration from now
// such as "30m", "1h", "24h", or "7d".
func parseTimeOrRelative(raw string, now time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC(), nil
	}
	if daysStr, ok := strings.CutSuffix(raw, "d"); ok {
		if days, err := strconv.ParseFloat(daysStr, 64); err == nil && days > 0 {
			return now.UTC().Add(-time.Duration(days * float64(24*time.Hour))), nil
		}
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return now.UTC().Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q: use RFC 3339 (e.g. 2026-01-01T00:00:00Z) or relative duration (e.g. 1h, 24h, 7d)", raw)
}
