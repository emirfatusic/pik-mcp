package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/alecthomas/kong"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// WatchCmd manages saved searches and emits new/price-changed/removed items.
type WatchCmd struct {
	Add  WatchAddCmd  `cmd:"" help:"Save a named search."`
	Run  WatchRunCmd  `cmd:"" help:"Run saved search(es) and emit changes since the last run."`
	List WatchListCmd `cmd:"" help:"List saved searches."`
	Rm   WatchRmCmd   `cmd:"" aliases:"remove" help:"Remove a saved search."`
}

type WatchAddCmd struct {
	OutputFlags `embed:""`
	Name        string  `arg:"" help:"Watch name."`
	Search      string  `name:"search" required:"" help:"Search flags, e.g. \"-c 18 --canton 3 --price-to 9780 --fuel benzin\"."`
	MinDiscount float64 `name:"min-discount" help:"Optional deal benchmark threshold (%) to flag new/price-dropped listings below market median."`
	Force       bool    `name:"force" help:"Overwrite an existing watch."`
}

func (c *WatchAddCmd) Run(_ context.Context, _ port.OlxGateway, out io.Writer) error {
	if _, err := parseSearchFlags(c.Search); err != nil {
		return fmt.Errorf("invalid --search: %w", err)
	}
	store, err := service.DefaultWatchStore()
	if err != nil {
		return err
	}
	entry, err := store.Add(service.WatchAddOptions{
		Name:        c.Name,
		Search:      c.Search,
		MinDiscount: c.MinDiscount,
		Force:       c.Force,
	})
	if err != nil {
		return err
	}
	if inferFormat(c.OutputFlags) != "txt" {
		t, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer t.close()
		if err := rejectTabular(t, "olx watch add"); err != nil {
			return err
		}
		return writeJSONDoc(t.w, entry.ToInfo(), t.format == "json")
	}
	fmt.Fprintf(out, "saved watch %s\n", entry.Name)
	return nil
}

type WatchRunCmd struct {
	OutputFlags   `embed:""`
	HTTPFlags     `embed:""`
	Name          string        `arg:"" optional:"" help:"Watch name (omit when using --all)."`
	All           bool          `name:"all" help:"Evaluate all saved watches in one paced pass (sharing HTTP cache and rate limiter)."`
	Interval      time.Duration `name:"interval" help:"Poll continuously on this interval (e.g. 15m) until SIGINT/SIGTERM."`
	MinDiscount   *float64      `name:"min-discount" help:"Override deal benchmark threshold (%) for this run."`
	Notify        bool          `name:"notify" help:"Print one plain line per event (suitable for cron/shell hooks)."`
	Webhook       []string      `name:"webhook" help:"POST new and price_drop events to webhook URL (supports JSON, ntfy, Discord, Telegram; repeatable)."`
	WebhookFormat string        `name:"webhook-format" default:"auto" enum:"auto,json,ntfy,discord,telegram" help:"Webhook payload template: auto, json, ntfy, discord, or telegram."`
	Exec          string        `name:"exec" help:"Execute shell command per new/price_drop event (receives OLX_* env vars and JSON on stdin)."`
	Desktop       bool          `name:"desktop" aliases:"notify-desktop" help:"Send desktop notification via notify-send on new/price_drop events."`

	// sinkOverrides allows tests to inject mock HTTP/exec/desktop sinks.
	sinkOverrides *service.AlertSinkConfig
}

func (c *WatchRunCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	name := strings.TrimSpace(c.Name)
	if !c.All && name == "" {
		return fmt.Errorf("watch name is required (or pass --all to run all saved watches)")
	}
	if c.All && name != "" {
		return fmt.Errorf("cannot specify both a watch name and --all")
	}
	if c.Interval < 0 {
		return fmt.Errorf("--interval must be positive")
	}
	if c.MinDiscount != nil && (*c.MinDiscount < 0 || *c.MinDiscount >= 100) {
		return fmt.Errorf("--min-discount must be between 0 and 99")
	}

	store, err := service.DefaultWatchStore()
	if err != nil {
		return err
	}

	httpOpts := c.HTTPFlags.options()
	if c.Interval > 0 && !httpOpts.NoCache && !httpOpts.Offline && httpOpts.CacheTTL >= c.Interval {
		// Ensure subsequent polling ticks fetch fresh search pages rather than
		// hitting the default 15m cache, while still sharing cache within a pass.
		ttl := c.Interval / 2
		if ttl < time.Second {
			ttl = time.Second
		}
		httpOpts.CacheTTL = ttl
	}
	port.Configure(gateway, httpOpts)

	runCtx := ctx
	var stopSignal context.CancelFunc
	if c.Interval > 0 {
		runCtx, stopSignal = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stopSignal()
	}

	sinkCfg := service.AlertSinkConfig{
		Webhooks:      c.Webhook,
		WebhookFormat: c.WebhookFormat,
		ExecCmd:       c.Exec,
		Desktop:       c.Desktop,
	}
	if c.sinkOverrides != nil {
		if c.sinkOverrides.HTTPClient != nil {
			sinkCfg.HTTPClient = c.sinkOverrides.HTTPClient
		}
		if c.sinkOverrides.ExecRunner != nil {
			sinkCfg.ExecRunner = c.sinkOverrides.ExecRunner
		}
		if c.sinkOverrides.DesktopNotifier != nil {
			sinkCfg.DesktopNotifier = c.sinkOverrides.DesktopNotifier
		}
	}

	runOpts := service.WatchRunOptions{
		MinDiscount:  c.MinDiscount,
		SearchRunner: c.cliSearchRunner(),
	}

	runPass := func() error {
		if c.All {
			res, err := service.RunAllWatches(runCtx, gateway, store, runOpts)
			if err != nil {
				return err
			}
			for _, werr := range res.Errors {
				fmt.Fprintf(os.Stderr, "watch %s error: %s\n", werr.Watch, werr.Error)
			}
			if err := c.renderAll(out, res); err != nil {
				return err
			}
			for _, wres := range res.Watches {
				for _, serr := range service.DispatchWatchAlerts(runCtx, wres.Watch, wres.Events, sinkCfg) {
					fmt.Fprintf(os.Stderr, "alert warning (%s): %v\n", wres.Watch, serr)
				}
			}
			return nil
		}

		res, err := service.RunWatch(runCtx, gateway, store, name, runOpts)
		if err != nil {
			return err
		}
		if err := c.renderSingle(out, res); err != nil {
			return err
		}
		for _, serr := range service.DispatchWatchAlerts(runCtx, res.Watch, res.Events, sinkCfg) {
			fmt.Fprintf(os.Stderr, "alert warning (%s): %v\n", res.Watch, serr)
		}
		return nil
	}

	if c.Interval <= 0 {
		return runPass()
	}

	if err := runPass(); err != nil && runCtx.Err() == nil {
		return err
	}
	ticker := time.NewTicker(c.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-runCtx.Done():
			return nil
		case <-ticker.C:
			if err := runPass(); err != nil {
				if runCtx.Err() != nil {
					return nil
				}
				fmt.Fprintf(os.Stderr, "watch pass error: %v\n", err)
			}
		}
	}
}

func (c *WatchRunCmd) cliSearchRunner() service.WatchSearchFunc {
	return func(ctx context.Context, gateway port.OlxGateway, entry *domain.WatchEntry) ([]domain.Ad, error) {
		cmd, err := parseSearchFlags(entry.Search)
		if err != nil {
			return nil, fmt.Errorf("watch %q has invalid search: %w", entry.Name, err)
		}
		var ads []domain.Ad
		cmd.OutputFlags = OutputFlags{JSON: true, Quiet: c.Quiet}
		cmd.HTTPFlags = c.HTTPFlags
		cmd.All = true
		cmd.Dedupe = true
		cmd.ShowDuplicates = false
		cmd.skipConfigure = true
		cmd.collectedAds = &ads
		if err := cmd.Run(ctx, gateway, io.Discard); err != nil {
			return nil, err
		}
		return ads, nil
	}
}

func (c *WatchRunCmd) isStructuredOutput() bool {
	return c.JSON || c.JSONL || c.Format == "json" || c.Format == "jsonl" || c.Out != ""
}

func (c *WatchRunCmd) renderSingle(out io.Writer, res domain.WatchRunResult) error {
	if c.isStructuredOutput() {
		target, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer target.close()
		if err := rejectTabular(target, "olx watch run"); err != nil {
			return err
		}
		if len(res.Events) == 0 && target.format == "jsonl" {
			return nil
		}
		if target.format == "jsonl" {
			for _, e := range res.Events {
				if err := writeJSONDoc(target.w, e, false); err != nil {
					return err
				}
			}
			return nil
		}
		return writeJSONDoc(target.w, res, true)
	}

	c.renderHumanEvents(out, res.Events)
	if len(res.Events) == 0 {
		fmt.Fprintf(out, "%s: no changes\n", res.Watch)
	}
	return nil
}

func (c *WatchRunCmd) renderAll(out io.Writer, res domain.WatchRunAllResult) error {
	if c.isStructuredOutput() {
		target, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer target.close()
		if err := rejectTabular(target, "olx watch run"); err != nil {
			return err
		}
		if target.format == "jsonl" {
			for _, e := range res.Events {
				if err := writeJSONDoc(target.w, e, false); err != nil {
					return err
				}
			}
			return nil
		}
		return writeJSONDoc(target.w, res, true)
	}

	if len(res.Watches) == 0 && len(res.Errors) == 0 {
		fmt.Fprintln(out, "no saved watches")
		return nil
	}
	for _, w := range res.Watches {
		if len(w.Events) == 0 {
			fmt.Fprintf(out, "%s: no changes\n", w.Watch)
			continue
		}
		if !c.Notify {
			fmt.Fprintf(out, "== %s (%d events) ==\n", w.Watch, len(w.Events))
		}
		c.renderHumanEvents(out, w.Events)
	}
	return nil
}

func (c *WatchRunCmd) renderHumanEvents(out io.Writer, events []domain.WatchEvent) {
	for _, e := range events {
		if c.Notify {
			fmt.Fprintln(out, notifyLine(e))
			continue
		}
		dealSuffix := ""
		if e.IsDeal && e.Deal != nil {
			dealSuffix = fmt.Sprintf("  [DEAL -%.0f%% vs median %.0f %s]", e.Deal.DiscountPct, e.Deal.BenchmarkPrice, e.Deal.Unit)
		}
		switch e.Type {
		case domain.WatchEventNew:
			fmt.Fprintf(out, "NEW       %d  %s  %s%s\n", e.ID, domain.FormatMoney(e.Price, domain.CurrencyKM), e.Title, dealSuffix)
		case domain.WatchEventPriceChanged:
			fmt.Fprintf(out, "PRICE     %d  %s → %s  %s%s\n", e.ID,
				domain.FormatMoney(e.OldPrice, domain.CurrencyKM), domain.FormatMoney(e.Price, domain.CurrencyKM), e.Title, dealSuffix)
		case domain.WatchEventRemoved:
			fmt.Fprintf(out, "REMOVED   %d  %s\n", e.ID, e.Title)
		}
	}
}

func notifyLine(e domain.WatchEvent) string {
	switch e.Type {
	case domain.WatchEventNew:
		return fmt.Sprintf("NEW %d %.0f %s", e.ID, e.Price, e.URL)
	case domain.WatchEventPriceChanged:
		return fmt.Sprintf("PRICE %d %.0f %.0f %s", e.ID, e.OldPrice, e.Price, e.URL)
	default:
		return fmt.Sprintf("REMOVED %d %s", e.ID, e.URL)
	}
}

type WatchListCmd struct {
	OutputFlags `embed:""`
}

func (c *WatchListCmd) Run(_ context.Context, _ port.OlxGateway, out io.Writer) error {
	store, err := service.DefaultWatchStore()
	if err != nil {
		return err
	}
	infos, err := store.List()
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx watch list"); err != nil {
		return err
	}
	if len(t.fields) == 0 && !t.human {
		if t.format == "jsonl" {
			return writeJSONLines(t.w, infos)
		}
		return writeJSONDoc(t.w, map[string]any{"schema_version": domain.SchemaVersion, "watches": infos}, true)
	}
	for _, info := range infos {
		extra := ""
		if info.MinDiscount > 0 {
			extra += fmt.Sprintf("  deal>=%.0f%%", info.MinDiscount)
		}
		if info.UnseenCount > 0 {
			extra += fmt.Sprintf("  %d unseen", info.UnseenCount)
		}
		fmt.Fprintf(t.w, "%-24s %d listings  last run %s%s\n    %s\n", info.Name, info.Listings, orNever(info.LastRun), extra, info.Search)
	}
	return nil
}

type WatchRmCmd struct {
	OutputFlags `embed:""`
	Name        string `arg:"" help:"Watch name."`
}

func (c *WatchRmCmd) Run(_ context.Context, _ port.OlxGateway, out io.Writer) error {
	store, err := service.DefaultWatchStore()
	if err != nil {
		return err
	}
	if err := store.Remove(c.Name); err != nil {
		return err
	}
	if inferFormat(c.OutputFlags) != "txt" {
		t, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer t.close()
		if err := rejectTabular(t, "olx watch rm"); err != nil {
			return err
		}
		return writeJSONDoc(t.w, map[string]any{
			"schema_version": domain.SchemaVersion,
			"removed":        c.Name,
		}, t.format == "json")
	}
	fmt.Fprintf(out, "removed watch %s\n", c.Name)
	return nil
}

func parseSearchFlags(s string) (*SearchCmd, error) {
	args, err := service.SplitShellArgs(s)
	if err != nil {
		return nil, err
	}
	var cmd SearchCmd
	parser, err := kong.New(&cmd, kong.Name("olx search"))
	if err != nil {
		return nil, err
	}
	if _, err := parser.Parse(args); err != nil {
		return nil, err
	}
	return &cmd, nil
}

func orNever(s string) string {
	if s == "" {
		return "never"
	}
	return s
}
