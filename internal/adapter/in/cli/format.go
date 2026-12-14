package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const maxNameWidth = 60

// defaultSearchFields is the decision-grade default table for vehicle searches.
var defaultSearchFields = []string{
	"id", "title", "year", "km", "fuel", "engine_cc", "power_kw",
	"price", "city", "distance_km", "registered_until", "available",
	"seller", "age",
}

// defaultGeneralFields is the compact default table for non-vehicle categories.
var defaultGeneralFields = []string{
	"id", "title", "brand", "state", "price", "city",
	"distance_km", "available", "seller", "age",
}

// defaultTechFields is the decision-grade default table for laptops and electronics.
var defaultTechFields = []string{
	"id", "title", "tech.cpu", "tech.ram_gb", "tech.ssd_gb",
	"state", "price", "city", "available", "seller", "age",
}

var fieldHeaders = map[string]string{
	"id": "ID", "title": "TITLE", "year": "YEAR", "km": "KM", "fuel": "FUEL",
	"engine_cc": "CC", "power_kw": "KW", "transmission": "GEAR", "price": "PRICE",
	"city": "CITY", "canton": "CANTON", "distance_km": "DIST",
	"registered_until": "REG", "available": "AVAIL", "status": "STATUS",
	"seller": "SELLER", "seller.type": "SELLER", "age": "AGE", "created_at": "DATE", "updated_at": "UPDATED", "bumped_at": "BUMPED",
	"url": "LINK", "state": "STATE", "photo_count": "PHOTOS",
	"brand": "BRAND", "model": "MODEL", "body": "BODY", "doors": "DOORS",
	"listing_type": "TYPE", "duplicate_of": "DUP", "discount": "DISCOUNT",
	"price_eur": "PRICE EUR", "similarity_score": "SCORE",
	"tech.cpu": "CPU", "tech.cpu_model": "CPU", "tech.cpu_tier": "CPU", "tech.cpu_vendor": "CPU", "tech.cpu_gen": "GEN",
	"tech.ram_gb": "RAM", "tech.ram_type": "RAM TYPE",
	"tech.ssd_gb": "SSD", "tech.storage_type": "STORAGE",
	"tech.display_inch": "DISPLAY", "tech.resolution": "RES",
}

func hasVehicleFields(items []domain.SearchItem) bool {
	for _, it := range items {
		if it.Category != nil && it.Category.ID != 0 && !domain.IsVehicleCategory(it.Category.ID) {
			continue
		}
		if it.Year != nil || it.KM != nil || it.Fuel != nil || it.EngineCC != nil || it.PowerKW != nil || it.RegisteredUntil != nil {
			return true
		}
	}
	return false
}

func hasTechFields(items []domain.SearchItem) bool {
	for _, it := range items {
		if it.Tech != nil {
			return true
		}
		if it.Category != nil && domain.IsTechCategory(it.Category.ID) {
			return true
		}
	}
	return false
}

func printPriceStatsSummary(w io.Writer, ps *domain.PriceStats, currency string) {
	if ps == nil {
		return
	}
	fmt.Fprintf(w, "price stats (%d ads): min %s | p25 %s | median %s | p75 %s | avg %s | max %s\n",
		ps.Count,
		domain.FormatMoney(ps.Min, currency),
		domain.FormatMoney(ps.P25, currency),
		domain.FormatMoney(ps.Median, currency),
		domain.FormatMoney(ps.P75, currency),
		domain.FormatMoney(ps.Mean, currency),
		domain.FormatMoney(ps.Max, currency),
	)
	if ps.Active != nil && ps.Sold != nil {
		fmt.Fprintf(w, "  availability: active (%d) median %s (p25 %s – p75 %s) | sold (%d) median %s (p25 %s – p75 %s)\n",
			ps.Active.Count,
			domain.FormatMoney(ps.Active.Median, currency), domain.FormatMoney(ps.Active.P25, currency), domain.FormatMoney(ps.Active.P75, currency),
			ps.Sold.Count,
			domain.FormatMoney(ps.Sold.Median, currency), domain.FormatMoney(ps.Sold.P25, currency), domain.FormatMoney(ps.Sold.P75, currency),
		)
	}
	if ps.Private != nil && ps.Shop != nil {
		fmt.Fprintf(w, "  seller type: private (%d) median %s (p25 %s – p75 %s) | shop (%d) median %s (p25 %s – p75 %s)\n",
			ps.Private.Count,
			domain.FormatMoney(ps.Private.Median, currency), domain.FormatMoney(ps.Private.P25, currency), domain.FormatMoney(ps.Private.P75, currency),
			ps.Shop.Count,
			domain.FormatMoney(ps.Shop.Median, currency), domain.FormatMoney(ps.Shop.P25, currency), domain.FormatMoney(ps.Shop.P75, currency),
		)
	}
}

// printAds renders search results as a table, followed by pagination hints.
func printAds(w io.Writer, items []domain.SearchItem, stats domain.PageStats, cmdLine string, opts renderOptions, fields []string, noLink bool) {
	if len(items) == 0 {
		fmt.Fprintln(w, "no results")
		return
	}

	if opts.URLOnly {
		for _, item := range items {
			fmt.Fprintln(w, item.URL)
		}
		return
	}

	if len(fields) == 0 {
		usingDefault := true
		if hasVehicleFields(items) {
			fields = append([]string{}, defaultSearchFields...)
			if opts.IncludeSold {
				fields = append(fields[:12], append([]string{"status"}, fields[12:]...)...)
			}
		} else if hasTechFields(items) {
			fields = append([]string{}, defaultTechFields...)
			if opts.IncludeSold {
				fields = append(fields[:9], append([]string{"status"}, fields[9:]...)...)
			}
		} else {
			fields = append([]string{}, defaultGeneralFields...)
			if opts.IncludeSold {
				fields = append(fields[:8], append([]string{"status"}, fields[8:]...)...)
			}
		}
		if opts.ShowDiscount {
			fields = append(fields, "discount")
		}
		if !noLink && usingDefault {
			fields = append(fields, "url")
		}
	}
	if noLink {
		fields = removeField(fields, "url")
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	headers := make([]string, len(fields))
	for i, f := range fields {
		headers[i] = fieldHeaders[f]
		if headers[i] == "" {
			if strings.HasPrefix(f, "attributes.") {
				headers[i] = strings.ToUpper(strings.TrimPrefix(f, "attributes."))
			} else {
				headers[i] = strings.ToUpper(f)
			}
		}
	}
	fmt.Fprintln(tw, strings.Join(headers, "\t"))
	for _, item := range items {
		row := make([]string, len(fields))
		for i, f := range fields {
			row[i] = tableField(item, f, opts)
			if !opts.Wide && f == "title" {
				row[i] = truncate(row[i], maxNameWidth)
			}
		}
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	tw.Flush()

	printPagination(w, stats, cmdLine)
}

func printPagination(w io.Writer, stats domain.PageStats, cmdLine string) {
	startPage := stats.CurrentPage
	if stats.PagesFetched > 1 {
		startPage = max(1, stats.CurrentPage-stats.PagesFetched+1)
	}
	if stats.Pages > 0 {
		resultWord := "results"
		if stats.Total == 1 {
			resultWord = "result"
		}
		switch {
		case stats.PagesFetched > 1 && startPage == 1 && stats.CurrentPage >= stats.Pages:
			fmt.Fprintf(w, "\nall %d pages — %d %s", stats.Pages, stats.Total, resultWord)
		case stats.PagesFetched > 1:
			fmt.Fprintf(w, "\npages %d–%d/%d — %d %s", startPage, stats.CurrentPage, stats.Pages, stats.Total, resultWord)
		default:
			fmt.Fprintf(w, "\npage %d/%d — %d %s", stats.CurrentPage, stats.Pages, stats.Total, resultWord)
		}
		hasFiltered := !stats.Limited && stats.Matched > 0 && stats.Fetched > 0 && stats.Matched < stats.Fetched
		if stats.Fetched > 0 && stats.Fetched != stats.Total {
			if hasFiltered {
				fmt.Fprintf(w, " (%d fetched, %d matched)", stats.Fetched, stats.Matched)
			} else {
				fmt.Fprintf(w, " (%d fetched)", stats.Fetched)
			}
		} else if hasFiltered {
			fmt.Fprintf(w, " (%d matched)", stats.Matched)
		}
		if stats.Limited && stats.Matched > stats.Returned {
			fmt.Fprint(w, " — "+formatLimitTruncation(stats.Returned, stats.Matched, stats.Limit))
		}
		fmt.Fprintln(w)
	} else if stats.Limited && stats.Matched > stats.Returned {
		fmt.Fprintf(w, "\n%s\n", formatLimitTruncation(stats.Returned, stats.Matched, stats.Limit))
	}
	if stats.Pages > 0 && stats.CurrentPage < stats.Pages {
		fmt.Fprintf(w, "next page: %s -p %d\n", cmdLine, stats.CurrentPage+1)
	}
	if startPage > 1 {
		fmt.Fprintf(w, "prev page: %s -p %d\n", cmdLine, startPage-1)
	}
}

func formatLimitTruncation(returned, matched, limit int) string {
	if limit > 0 {
		return fmt.Sprintf("showing %d of %d matching ads (--limit %d)", returned, matched, limit)
	}
	return fmt.Sprintf("showing %d of %d matching ads", returned, matched)
}

func removeField(fields []string, drop string) []string {
	out := fields[:0]
	for _, f := range fields {
		if normaliseField(f) != drop {
			out = append(out, f)
		}
	}
	return out
}

func containsField(fields []string, want string) bool {
	for _, f := range fields {
		if normaliseField(f) == want {
			return true
		}
	}
	return false
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
