package cli

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// ListingsStatsCmd shows per-listing engagement analytics (`pik listings stats <id>`).
type ListingsStatsCmd struct {
	HTTPFlags `embed:""`
	Listing   string `arg:"" name:"listing" help:"Listing ID or OLX URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
	CSV       bool   `name:"csv" help:"Emit daily views as CSV."`
}

func (c *ListingsStatsCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAnalyticsGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing analytics")
	}
	id, err := domain.ParseListingID(c.Listing)
	if err != nil {
		return err
	}
	stats, err := ag.ListingAnalytics(ctx, id)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, stats)
	}
	if c.CSV {
		w := csv.NewWriter(out)
		_ = w.Write([]string{"date", "views", "sponsored_views"})
		for _, v := range stats.Views {
			_ = w.Write([]string{v.Date, strconv.Itoa(v.Count), strconv.Itoa(v.Sponsored)})
		}
		w.Flush()
		return w.Error()
	}

	fmt.Fprintf(out, "Analytics for listing #%d:\n", stats.ListingID)
	fmt.Fprintf(out, "  Total views (30d):  %d (sponsored: %d)\n", stats.TotalViews, stats.TotalSponsoredViews)
	fmt.Fprintf(out, "  Live:               %d now, %d today\n", stats.Live.Now, stats.Live.Today)
	if len(stats.Platforms) > 0 {
		fmt.Fprintln(out, "  Platforms:")
		for _, p := range stats.Platforms {
			fmt.Fprintf(out, "    - %s: %d\n", p.Label, p.Count)
		}
	}
	if len(stats.Sources) > 0 {
		fmt.Fprintln(out, "  Sources:")
		for _, s := range stats.Sources {
			fmt.Fprintf(out, "    - %s: %d\n", s.Label, s.Count)
		}
	}
	if len(stats.Keywords) > 0 {
		fmt.Fprintln(out, "  Top keywords:")
		for _, k := range stats.Keywords {
			fmt.Fprintf(out, "    - %q: %d\n", k.Keyword, k.Count)
		}
	}
	return nil
}

// CreditsCmd groups PIK credit ledger commands (`pik credits history`).
type CreditsCmd struct {
	History CreditsHistoryCmd `cmd:"" aliases:"ls,list" default:"withargs" help:"List PIK credit transaction history."`
}

// CreditsHistoryCmd lists authenticated PIK credit ledger entries.
type CreditsHistoryCmd struct {
	HTTPFlags `embed:""`
	Page      int  `name:"page" default:"1" help:"Result page (1-based)."`
	JSON      bool `name:"json" help:"Emit JSON output."`
	JSONL     bool `name:"jsonl" aliases:"ndjson" help:"Emit JSON Lines (one transaction per line)."`
	CSV       bool `name:"csv" help:"Emit CSV output."`
}

func (c *CreditsHistoryCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAnalyticsGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support credit transaction history")
	}
	res, err := ag.CreditTransactions(ctx, c.Page)
	if err != nil {
		return err
	}
	if c.JSONL {
		for _, tx := range res.Transactions {
			if err := writeJSONLine(out, tx); err != nil {
				return err
			}
		}
		return nil
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	if c.CSV {
		w := csv.NewWriter(out)
		_ = w.Write([]string{"id", "date", "type", "amount", "listing_id", "title"})
		for _, tx := range res.Transactions {
			lid := ""
			if tx.ListingID != nil {
				lid = strconv.Itoa(*tx.ListingID)
			}
			_ = w.Write([]string{
				strconv.Itoa(tx.ID),
				formatUnixShort(tx.CreatedAt),
				tx.Type,
				strconv.FormatFloat(tx.Amount, 'f', -1, 64),
				lid,
				tx.Title,
			})
		}
		w.Flush()
		return w.Error()
	}
	if len(res.Transactions) == 0 {
		fmt.Fprintln(out, "No credit transactions found.")
		return nil
	}
	fmt.Fprintf(out, "PIK credit transactions (page %d/%d, total %d):\n", res.Page, res.LastPage, res.Total)
	for _, tx := range res.Transactions {
		sign := "+"
		if tx.Amount < 0 {
			sign = ""
		}
		fmt.Fprintf(out, "[%s] %s%.2f  (%s)  %s\n", formatUnixShort(tx.CreatedAt), sign, tx.Amount, tx.Type, tx.Title)
	}
	return nil
}
