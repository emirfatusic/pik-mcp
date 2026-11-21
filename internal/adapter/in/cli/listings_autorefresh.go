package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

const (
	autoRefreshMinAuthBackoff = 15 * time.Minute
	autoRefreshMaxAuthBackoff = 6 * time.Hour
)

// ListingsAutoRefreshCmd runs a quota-aware auto-refresh scheduler that bumps
// the stalest eligible active listings strictly within the free refresh quota.
type ListingsAutoRefreshCmd struct {
	HTTPFlags     `embed:""`
	Once          bool          `name:"once" help:"Run a single auto-refresh pass and exit (ideal for cron or systemd timers)."`
	Interval      time.Duration `name:"interval" help:"Run continuously on this interval with graceful SIGINT/SIGTERM shutdown (e.g. 4h, 6h)."`
	MinAge        string        `name:"min-age" default:"24h" help:"Skip listings bumped more recently than this duration (e.g. 24h, 48h, 7d)."`
	MaxPerRun     int           `name:"max-per-run" help:"Maximum number of listings to bump per pass (0 = unlimited up to free quota)."`
	ReserveFree   int           `name:"reserve-free" default:"0" help:"Keep N free refreshes untouched for manual use."`
	Category      []int         `name:"category" help:"Restrict to listings in these category IDs (repeatable or comma-separated)."`
	Include       []int         `name:"include" help:"Only consider these listing IDs (repeatable or comma-separated)."`
	Exclude       []int         `name:"exclude" help:"Never auto-refresh these listing IDs (repeatable or comma-separated)."`
	Window        string        `name:"window" help:"Optional local time-of-day window HH:MM-HH:MM (e.g. 08:00-21:00)."`
	DryRun        bool          `name:"dry-run" help:"Preview which listings would be bumped without making write calls."`
	JSON          bool          `name:"json" help:"Emit JSON output."`
	Webhook       []string      `name:"webhook" help:"Webhook URL(s) notified on completed bumps or auth expiry (ntfy, Discord, Telegram, or JSON)."`
	WebhookFormat string        `name:"webhook-format" default:"auto" enum:"auto,json,ntfy,discord,telegram" help:"Webhook payload format: auto, json, ntfy, discord, or telegram."`
}

func (c *ListingsAutoRefreshCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	if c.Once && c.Interval > 0 {
		return fmt.Errorf("pass either --once or --interval, not both")
	}
	if c.Interval < 0 {
		return fmt.Errorf("--interval must be positive")
	}
	if c.MaxPerRun < 0 {
		return fmt.Errorf("--max-per-run cannot be negative")
	}
	if c.ReserveFree < 0 {
		return fmt.Errorf("--reserve-free cannot be negative")
	}

	minAge := service.DefaultAutoRefreshMinAge
	if strings.TrimSpace(c.MinAge) != "" {
		d, err := domain.ParseAgeDuration(c.MinAge)
		if err != nil {
			return fmt.Errorf("invalid --min-age %q: %w", c.MinAge, err)
		}
		if d < 0 {
			return fmt.Errorf("--min-age cannot be negative")
		}
		minAge = d
	}

	windowStart, windowEnd, err := service.ParseTimeWindow(c.Window)
	if err != nil {
		return err
	}

	httpOpts := bulkHTTPOptions(c.HTTPFlags)
	port.Configure(gateway, httpOpts)

	runCtx, stop := bulkSignalContext(ctx)
	defer stop()

	profile := resolveActiveProfile(runCtx, gateway)
	svc := service.NewAutoRefreshService(gateway)
	cfg := service.AutoRefreshConfig{
		Profile:     profile,
		MinAge:      minAge,
		MaxPerRun:   c.MaxPerRun,
		ReserveFree: c.ReserveFree,
		CategoryIDs: c.Category,
		IncludeIDs:  c.Include,
		ExcludeIDs:  c.Exclude,
		WindowStart: windowStart,
		WindowEnd:   windowEnd,
		DryRun:      c.DryRun,
		RPS:         httpOpts.RPS,
	}

	// One-shot mode (--once or default when --interval is omitted).
	if c.Interval == 0 {
		res, runErr := svc.RunOnce(runCtx, cfg)
		if runErr != nil {
			if !c.DryRun && (res.AuthExpired || service.IsUnauthorizedError(runErr)) {
				c.dispatchWebhooks(runCtx, res, runErr.Error())
			}
			return runErr
		}
		if err := renderAutoRefreshResult(out, res, c.JSON, true); err != nil {
			return err
		}
		if !c.DryRun && len(res.Refreshed) > 0 {
			c.dispatchWebhooks(runCtx, res, "")
		}
		return nil
	}

	// Continuous daemon mode (--interval).
	var authBackoff time.Duration
	for {
		res, runErr := svc.RunOnce(runCtx, cfg)
		if runErr != nil {
			if runCtx.Err() != nil {
				return nil
			}
			if res.AuthExpired || service.IsUnauthorizedError(runErr) {
				if !c.DryRun {
					c.dispatchWebhooks(runCtx, res, runErr.Error())
				}
				if authBackoff == 0 {
					authBackoff = c.Interval
					if authBackoff < autoRefreshMinAuthBackoff {
						authBackoff = autoRefreshMinAuthBackoff
					}
				} else {
					authBackoff *= 2
					if authBackoff > autoRefreshMaxAuthBackoff {
						authBackoff = autoRefreshMaxAuthBackoff
					}
				}
				fmt.Fprintf(authStderr, "auto-refresh auth error: %v (backing off for %s)\n", runErr, authBackoff)
				if !waitForTimerOrCancel(runCtx, authBackoff) {
					return nil
				}
				continue
			}
			fmt.Fprintf(authStderr, "auto-refresh pass error: %v\n", runErr)
		} else {
			authBackoff = 0
			if err := renderAutoRefreshResult(out, res, c.JSON, false); err != nil {
				fmt.Fprintf(authStderr, "auto-refresh output error: %v\n", err)
			}
			if !c.DryRun && len(res.Refreshed) > 0 {
				c.dispatchWebhooks(runCtx, res, "")
			}
		}

		if !waitForTimerOrCancel(runCtx, c.Interval) {
			return nil
		}
	}
}

func (c *ListingsAutoRefreshCmd) dispatchWebhooks(ctx context.Context, res service.AutoRefreshRunResult, errMsg string) {
	for _, rawURL := range c.Webhook {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			continue
		}
		if err := service.DispatchAutoRefreshWebhook(ctx, rawURL, c.WebhookFormat, res, errMsg, nil); err != nil {
			fmt.Fprintf(authStderr, "auto-refresh webhook warning (%s): %v\n", rawURL, err)
		}
	}
}

func resolveActiveProfile(ctx context.Context, gateway port.OlxGateway) string {
	if ag, ok := port.AsAuthGateway(gateway); ok {
		if st, err := ag.AuthStatus(ctx, false); err == nil && strings.TrimSpace(st.ActiveProfile) != "" {
			return st.ActiveProfile
		}
	}
	return strings.TrimSpace(os.Getenv("OLX_PROFILE"))
}

func waitForTimerOrCancel(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func renderAutoRefreshResult(out io.Writer, res service.AutoRefreshRunResult, asJSON, prettyJSON bool) error {
	if asJSON {
		return writeJSONDoc(out, res, prettyJSON)
	}
	if res.OutsideWindow {
		fmt.Fprintf(out, "Auto-refresh skipped: current local time is outside configured --window.\n")
		return nil
	}
	mode := "Auto-refresh"
	if res.DryRun {
		mode = "DRY RUN: auto-refresh"
	}
	fmt.Fprintf(out, "%s: %d refreshed, %d skipped, %d error(s) (free quota: %d/%d used before, budget: %d)\n",
		mode, len(res.Refreshed), res.Skipped, len(res.Errors), res.FreeUsedBefore, res.FreeLimit, res.Budget)

	if len(res.Refreshed) > 0 || len(res.Errors) > 0 {
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tTITLE\tDETAIL")
		for _, item := range res.Refreshed {
			detail := item.Message
			if detail == "" {
				detail = item.URL
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", item.ListingID, item.Status, item.Title, detail)
		}
		for _, item := range res.Errors {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", item.ListingID, item.Status, item.Title, item.Error)
		}
		_ = tw.Flush()
	}
	if res.StoppedReason != "" {
		fmt.Fprintf(out, "Stopped early: %s\n", res.StoppedReason)
	}
	return nil
}
