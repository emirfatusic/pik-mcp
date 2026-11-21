package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

const (
	bulkConfirmThreshold = 5
	bulkMaxRPS           = 2
	bulkMaxConcurrency   = 2
)

// BulkFlags are shared safety and reporting flags for bulk listing mutations.
type BulkFlags struct {
	DryRun      bool   `name:"dry-run" help:"Compute plan and print diff without making write calls."`
	Yes         bool   `name:"yes" short:"y" help:"Skip interactive confirmation prompt (required in non-TTY / CI for >5 mutations)."`
	StopOnError bool   `name:"stop-on-error" help:"Abort remaining items on first API error."`
	Report      string `name:"report" help:"Write per-item JSONL execution report to FILE."`
}

// ListingsSyncCmd reconciles a CSV/JSON/JSONL catalog sheet against the
// authenticated seller's active and inactive listings by SKU.
type ListingsSyncCmd struct {
	HTTPFlags    `embed:""`
	BulkFlags    `embed:""`
	File         string `name:"file" short:"f" required:"" help:"Path to catalog CSV, JSON, or JSONL file."`
	Publish      bool   `name:"publish" help:"Publish newly created DRAFT listings (and upload listed images)."`
	AllowPublish bool   `name:"allow-publish" help:"Allow updating existing DRAFT/inactive listings (PUT auto-publishes them on OLX.ba)."`
	JSON         bool   `name:"json" help:"Emit JSON summary output."`
}

func (c *ListingsSyncCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, bulkHTTPOptions(c.HTTPFlags))
	rows, err := service.ParseCatalogFile(c.File)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("catalog file %s contains no rows", c.File)
	}

	ctx, stop := bulkSignalContext(ctx)
	defer stop()

	if !c.DryRun && !c.Yes {
		plan, err := service.SyncCatalog(ctx, gateway, service.SyncCatalogOptions{
			Rows:         rows,
			Publish:      c.Publish,
			AllowPublish: c.AllowPublish,
			DryRun:       true,
		})
		if err != nil {
			return err
		}
		if err := confirmBulkPlan(plan, c.Yes, false); err != nil {
			return err
		}
	}

	rw, err := openBulkReportWriter(c.Report)
	if err != nil {
		return err
	}
	defer rw.Close()

	summary, err := service.SyncCatalog(ctx, gateway, service.SyncCatalogOptions{
		Rows:         rows,
		Publish:      c.Publish,
		AllowPublish: c.AllowPublish,
		DryRun:       c.DryRun,
		StopOnError:  c.StopOnError,
		OnItem:       rw.WriteItem,
	})
	if err != nil {
		return err
	}
	return finalizeBulkOutput(out, summary, c.JSON, rw.Close())
}

func (c *ListingsRefreshCmd) runBulk(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, bulkHTTPOptions(c.HTTPFlags))

	var minAge time.Duration
	if strings.TrimSpace(c.MinAge) != "" {
		d, err := domain.ParseAgeDuration(c.MinAge)
		if err != nil {
			return fmt.Errorf("invalid --min-age %q: %w", c.MinAge, err)
		}
		minAge = d
	}

	ctx, stop := bulkSignalContext(ctx)
	defer stop()

	opts := service.BulkRefreshOptions{
		FreeOnly:      c.FreeOnly,
		CategoryID:    c.Category,
		TitleContains: c.TitleContains,
		MinAge:        minAge,
		DryRun:        c.DryRun,
		StopOnError:   c.StopOnError,
	}

	if !c.DryRun && !c.Yes {
		planOpts := opts
		planOpts.DryRun = true
		plan, err := service.BulkRefresh(ctx, gateway, planOpts)
		if err != nil {
			return err
		}
		if err := confirmBulkPlan(plan, c.Yes, false); err != nil {
			return err
		}
	}

	rw, err := openBulkReportWriter(c.Report)
	if err != nil {
		return err
	}
	defer rw.Close()
	opts.OnItem = rw.WriteItem

	summary, err := service.BulkRefresh(ctx, gateway, opts)
	if err != nil {
		return err
	}
	return finalizeBulkOutput(out, summary, c.JSON, rw.Close())
}

func runBulkLifecycleCommand(
	ctx context.Context,
	gateway port.OlxGateway,
	out io.Writer,
	httpFlags HTTPFlags,
	bulkFlags BulkFlags,
	idsFile, action string,
	alwaysConfirm, asJSON bool,
) error {
	port.Configure(gateway, bulkHTTPOptions(httpFlags))
	ids, err := readIDsFromFile(idsFile)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("ids file %s contains no listing IDs", idsFile)
	}

	ctx, stop := bulkSignalContext(ctx)
	defer stop()

	if !bulkFlags.DryRun && (alwaysConfirm || !bulkFlags.Yes) {
		plan, err := service.BulkLifecycle(ctx, gateway, service.BulkLifecycleOptions{
			Action:     action,
			ListingIDs: ids,
			DryRun:     true,
		})
		if err != nil {
			return err
		}
		if err := confirmBulkPlan(plan, bulkFlags.Yes, alwaysConfirm); err != nil {
			return err
		}
	}

	rw, err := openBulkReportWriter(bulkFlags.Report)
	if err != nil {
		return err
	}
	defer rw.Close()

	summary, err := service.BulkLifecycle(ctx, gateway, service.BulkLifecycleOptions{
		Action:      action,
		ListingIDs:  ids,
		DryRun:      bulkFlags.DryRun,
		StopOnError: bulkFlags.StopOnError,
		OnItem:      rw.WriteItem,
	})
	if err != nil {
		return err
	}
	return finalizeBulkOutput(out, summary, asJSON, rw.Close())
}

func (c *ListingsDiscountSetCmd) runBulk(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, bulkHTTPOptions(c.HTTPFlags))
	ids, err := readIDsFromFile(c.IDsFile)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("ids file %s contains no listing IDs", c.IDsFile)
	}

	ctx, stop := bulkSignalContext(ctx)
	defer stop()

	opts := service.BulkDiscountOptions{
		ListingIDs:  ids,
		Percent:     c.Percent,
		FixedPrice:  c.Price,
		Days:        c.Days,
		DryRun:      c.DryRun,
		StopOnError: c.StopOnError,
	}

	if !c.DryRun && !c.Yes {
		planOpts := opts
		planOpts.DryRun = true
		plan, err := service.BulkDiscount(ctx, gateway, planOpts)
		if err != nil {
			return err
		}
		if err := confirmBulkPlan(plan, c.Yes, false); err != nil {
			return err
		}
	}

	rw, err := openBulkReportWriter(c.Report)
	if err != nil {
		return err
	}
	defer rw.Close()
	opts.OnItem = rw.WriteItem

	summary, err := service.BulkDiscount(ctx, gateway, opts)
	if err != nil {
		return err
	}
	return finalizeBulkOutput(out, summary, c.JSON, rw.Close())
}

func (c *ListingsUpdateCmd) runBatch(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, bulkHTTPOptions(c.HTTPFlags))
	rows, err := service.ParseBulkUpdateFile(c.Batch)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("batch file %s contains no rows", c.Batch)
	}

	ctx, stop := bulkSignalContext(ctx)
	defer stop()

	opts := service.BulkUpdateOptions{
		Rows:         rows,
		DryRun:       c.DryRun,
		AllowPublish: c.AllowPublish,
		StopOnError:  c.StopOnError,
	}

	if !c.DryRun && !c.Yes {
		planOpts := opts
		planOpts.DryRun = true
		plan, err := service.BulkUpdate(ctx, gateway, planOpts)
		if err != nil {
			return err
		}
		if err := confirmBulkPlan(plan, c.Yes, false); err != nil {
			return err
		}
	}

	rw, err := openBulkReportWriter(c.Report)
	if err != nil {
		return err
	}
	defer rw.Close()
	opts.OnItem = rw.WriteItem

	summary, err := service.BulkUpdate(ctx, gateway, opts)
	if err != nil {
		return err
	}
	return finalizeBulkOutput(out, summary, c.JSON, rw.Close())
}

func bulkHTTPOptions(f HTTPFlags) port.HTTPOptions {
	opts := f.options()
	if opts.RPS <= 0 || opts.RPS > bulkMaxRPS {
		opts.RPS = bulkMaxRPS
	}
	if opts.Concurrency <= 0 || opts.Concurrency > bulkMaxConcurrency {
		opts.Concurrency = bulkMaxConcurrency
	}
	return opts
}

func bulkSignalContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
}

func readIDsFromFile(path string) ([]int, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("--ids-file path is empty")
	}
	if path == "-" {
		return service.ParseListingIDsReader(authStdin)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening --ids-file %s: %w", path, err)
	}
	defer f.Close()
	return service.ParseListingIDsReader(f)
}

func confirmBulkPlan(plan service.BulkSummary, yes, alwaysConfirm bool) error {
	mutations := plan.MutationCount()
	if mutations == 0 {
		return nil
	}
	if !alwaysConfirm && mutations <= bulkConfirmThreshold {
		return nil
	}
	if !yes {
		printBulkTable(authStderr, plan)
	}
	prompt := fmt.Sprintf("Proceed with %d bulk %s mutation(s)?", mutations, plan.Operation)
	if alwaysConfirm {
		prompt = fmt.Sprintf("Permanently %s %d listing(s)? This cannot be undone.", plan.Operation, mutations)
	}
	return confirmAction(yes, prompt)
}

func finalizeBulkOutput(out io.Writer, summary service.BulkSummary, asJSON bool, reportCloseErr error) error {
	if err := renderBulkSummary(out, summary, asJSON); err != nil {
		return err
	}
	if reportCloseErr != nil {
		return fmt.Errorf("writing --report file: %w", reportCloseErr)
	}
	if !summary.DryRun && summary.Failed > 0 {
		return fmt.Errorf("bulk %s completed with %d failed item(s)", summary.Operation, summary.Failed)
	}
	return nil
}

func renderBulkSummary(out io.Writer, summary service.BulkSummary, asJSON bool) error {
	if asJSON {
		return writeJSONDoc(out, summary, true)
	}
	printBulkTable(out, summary)
	return nil
}

func printBulkTable(out io.Writer, summary service.BulkSummary) {
	if summary.DryRun {
		if summary.Operation == "sync" {
			var creates, updates int
			for _, it := range summary.Items {
				if it.Status == "dry_run" {
					switch it.Action {
					case "create":
						creates++
					case "update":
						updates++
					}
				}
			}
			fmt.Fprintf(out, "DRY RUN (sync): CREATE: %d, UPDATE: %d, SKIP: %d, FAILED: %d (total: %d)\n",
				creates, updates, summary.Skipped, summary.Failed, summary.Total)
		} else {
			fmt.Fprintf(out, "DRY RUN (%s): PLANNED: %d, SKIP: %d, FAILED: %d (total: %d)\n",
				summary.Operation, summary.Succeeded, summary.Skipped, summary.Failed, summary.Total)
		}
	} else {
		cancelled := ""
		if summary.Cancelled {
			cancelled = " [CANCELLED]"
		}
		fmt.Fprintf(out, "Bulk %s complete%s: %d succeeded, %d skipped, %d failed (total: %d)\n",
			summary.Operation, cancelled, summary.Succeeded, summary.Skipped, summary.Failed, summary.Total)
	}

	for _, w := range summary.Warnings {
		fmt.Fprintf(authStderr, "WARNING: %s\n", w)
	}

	if len(summary.Items) == 0 {
		return
	}

	hasSKU := false
	hasPrice := false
	for _, it := range summary.Items {
		if it.SKU != "" {
			hasSKU = true
		}
		if it.OldPrice != nil || it.NewPrice != nil {
			hasPrice = true
		}
	}

	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	header := []string{"#", "ID"}
	if hasSKU {
		header = append(header, "SKU")
	}
	header = append(header, "ACTION", "STATUS")
	if hasPrice {
		header = append(header, "PRICE")
	}
	header = append(header, "DETAIL")
	fmt.Fprintln(tw, strings.Join(header, "\t"))

	for _, it := range summary.Items {
		idStr := "-"
		if it.ListingID > 0 {
			idStr = fmt.Sprintf("%d", it.ListingID)
		}
		cols := []string{fmt.Sprintf("%d", it.Index+1), idStr}
		if hasSKU {
			sku := it.SKU
			if sku == "" {
				sku = "-"
			}
			cols = append(cols, sku)
		}
		cols = append(cols, it.Action, it.Status)
		if hasPrice {
			cols = append(cols, formatBulkPriceDelta(it.OldPrice, it.NewPrice))
		}
		detail := it.Error
		if detail == "" {
			detail = it.Message
		}
		if detail == "" {
			detail = it.Title
		}
		cols = append(cols, detail)
		fmt.Fprintln(tw, strings.Join(cols, "\t"))
	}
	_ = tw.Flush()
}

func formatBulkPriceDelta(oldP, newP *float64) string {
	switch {
	case oldP != nil && newP != nil:
		return fmt.Sprintf("%.2f -> %.2f KM", *oldP, *newP)
	case newP != nil:
		return fmt.Sprintf("%.2f KM", *newP)
	case oldP != nil:
		return fmt.Sprintf("%.2f KM", *oldP)
	default:
		return "-"
	}
}

type bulkReportWriter struct {
	f      *os.File
	bw     *bufio.Writer
	err    error
	closed bool
}

func openBulkReportWriter(path string) (*bulkReportWriter, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return &bulkReportWriter{}, nil
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("creating report directory: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening --report %s: %w", path, err)
	}
	return &bulkReportWriter{
		f:  f,
		bw: bufio.NewWriter(f),
	}, nil
}

func (w *bulkReportWriter) WriteItem(item service.BulkItemResult) {
	if w == nil || w.bw == nil || w.err != nil {
		return
	}
	line, err := json.Marshal(item)
	if err != nil {
		w.err = err
		return
	}
	line = append(line, '\n')
	if _, err := w.bw.Write(line); err != nil {
		w.err = err
		return
	}
	if err := w.bw.Flush(); err != nil {
		w.err = err
	}
}

func (w *bulkReportWriter) Close() error {
	if w == nil || w.f == nil || w.closed {
		return w.err
	}
	w.closed = true
	flushErr := w.bw.Flush()
	closeErr := w.f.Close()
	if w.err != nil {
		return w.err
	}
	if flushErr != nil {
		return flushErr
	}
	return closeErr
}
