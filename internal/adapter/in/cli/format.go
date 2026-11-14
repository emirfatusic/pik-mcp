package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const maxNameWidth = 60

// defaultSearchFields is the decision-grade default table.
var defaultSearchFields = []string{
	"id", "title", "year", "km", "fuel", "engine_cc", "power_kw",
	"price", "city", "distance_km", "registered_until", "available",
	"seller", "created_at",
}

var fieldHeaders = map[string]string{
	"id": "ID", "title": "TITLE", "year": "YEAR", "km": "KM", "fuel": "FUEL",
	"engine_cc": "CC", "power_kw": "KW", "transmission": "GEAR", "price": "PRICE",
	"city": "CITY", "canton": "CANTON", "distance_km": "DIST",
	"registered_until": "REG", "available": "AVAIL", "status": "STATUS",
	"seller": "SELLER", "created_at": "DATE", "updated_at": "UPDATED",
	"url": "LINK", "state": "STATE", "photo_count": "PHOTOS",
	"brand": "BRAND", "model": "MODEL", "body": "BODY", "doors": "DOORS",
	"listing_type": "TYPE", "duplicate_of": "DUP", "discount": "DISCOUNT",
	"price_eur": "PRICE EUR", "similarity_score": "SCORE",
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
		fields = append([]string{}, defaultSearchFields...)
		usingDefault := true
		if opts.IncludeSold {
			fields = append(fields[:12], append([]string{"status"}, fields[12:]...)...)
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
	if stats.Pages > 0 {
		fmt.Fprintf(w, "\npage %d/%d — %d results", stats.CurrentPage, stats.Pages, stats.Total)
		if stats.Fetched > 0 && stats.Fetched != stats.Total {
			fmt.Fprintf(w, " (%d fetched)", stats.Fetched)
		}
		fmt.Fprintln(w)
	}
	if stats.Pages > 0 && stats.CurrentPage < stats.Pages {
		fmt.Fprintf(w, "next page: %s -p %d\n", cmdLine, stats.CurrentPage+1)
	}
	if stats.CurrentPage > 1 {
		fmt.Fprintf(w, "prev page: %s -p %d\n", cmdLine, stats.CurrentPage-1)
	}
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
