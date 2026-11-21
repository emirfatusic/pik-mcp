package cli

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// CompareCmd compares 2 to 10 OLX.ba listings side by side.
type CompareCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	IDs          []string `arg:"" optional:"" name:"ids" help:"2 to 10 listing IDs or OLX.ba article URLs."`
	IDsFile      string   `name:"ids-file" help:"File with one listing ID or URL per line ('-' reads stdin)."`
	OnlyDiff     bool     `name:"only-diff" help:"Show only rows where compared listings differ."`
	Near         string   `name:"near" help:"Include distance in km from this city or lat,lon."`
	Currency     string   `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency (KM or EUR)."`
	IncludeEmpty bool     `name:"include-empty" help:"Show attributes where all compared listings are unspecified."`
}

func (c *CompareCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())

	rawIDs, err := c.collectRawIDs()
	if err != nil {
		return err
	}

	doc, err := service.CompareListings(ctx, gateway, service.CompareOptions{
		IDs:          rawIDs,
		OnlyDiff:     c.OnlyDiff,
		Near:         c.Near,
		Currency:     c.Currency,
		IncludeEmpty: c.IncludeEmpty,
	})
	if err != nil {
		return err
	}

	if !c.Quiet {
		for _, w := range doc.Warnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}
	}

	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()

	switch target.format {
	case "json":
		return target.writeJSON(doc, true)
	case "jsonl":
		return target.writeJSON(doc, false)
	case "csv", "tsv":
		return writeCompareCSV(target, doc)
	default:
		useColor := !c.NoColor && os.Getenv("NO_COLOR") == "" && target.closer == nil
		wide := c.Wide || c.NoTrunc
		printCompareTable(target.w, doc, useColor, wide)
		return nil
	}
}

func (c *CompareCmd) collectRawIDs() ([]string, error) {
	rawIDs := make([]string, 0, len(c.IDs))
	rawIDs = append(rawIDs, c.IDs...)
	if c.IDsFile == "" {
		return rawIDs, nil
	}
	var r io.Reader
	if c.IDsFile == "-" {
		r = os.Stdin
	} else {
		f, err := os.Open(c.IDsFile)
		if err != nil {
			return nil, fmt.Errorf("opening %s: %w", c.IDsFile, err)
		}
		defer f.Close()
		r = f
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rawIDs = append(rawIDs, strings.Fields(line)...)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", c.IDsFile, err)
	}
	return rawIDs, nil
}

func writeCompareCSV(t outputTarget, doc domain.CompareDocument) error {
	cw := csv.NewWriter(t.w)
	if t.format == "tsv" {
		cw.Comma = '\t'
	}
	currency := compareCurrency(doc)
	header := make([]string, 0, 3+len(doc.Listings))
	header = append(header, "key", "label", "kind")
	for i, l := range doc.Listings {
		header = append(header, fmt.Sprintf("#%d %s (%d)", i+1, l.Title, l.ID))
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, row := range doc.Rows {
		rec := make([]string, 0, 3+len(doc.Listings))
		rec = append(rec, row.Key, row.Label, row.Kind)
		for i := range doc.Listings {
			var v any
			if i < len(row.Values) {
				v = row.Values[i]
			}
			rec = append(rec, formatCompareCSVValue(row.Key, v, currency))
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func formatCompareCSVValue(key string, v any, currency string) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case bool:
		return strconv.FormatBool(t)
	case float64:
		if key == "price" || key == "price_per_m2" {
			if currency == domain.CurrencyEUR {
				return fmt.Sprintf("%.2f", t)
			}
			return trimFloat(t)
		}
		return trimFloat(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	default:
		return fmt.Sprint(t)
	}
}

func compareCurrency(doc domain.CompareDocument) string {
	if len(doc.Listings) > 0 && doc.Listings[0].Currency != "" {
		return doc.Listings[0].Currency
	}
	return domain.CurrencyKM
}

func printCompareTable(w io.Writer, doc domain.CompareDocument, useColor, wide bool) {
	currency := compareCurrency(doc)
	numCols := 1 + len(doc.Listings)

	headers := make([]string, numCols)
	headers[0] = "Attribute"
	for i, l := range doc.Listings {
		title := l.Title
		if !wide {
			title = truncate(title, 24)
		}
		headers[i+1] = fmt.Sprintf("#%d %s (%d)", i+1, title, l.ID)
	}

	type cell struct {
		text   string
		isBest bool
	}
	grid := make([][]cell, 0, len(doc.Rows))
	for _, row := range doc.Rows {
		line := make([]cell, numCols)
		line[0] = cell{text: row.Label}
		for i := range doc.Listings {
			var v any
			if i < len(row.Values) {
				v = row.Values[i]
			}
			txt := formatCompareHumanValue(row.Key, v, currency, wide)
			best := row.BestIndex != nil && *row.BestIndex == i
			if best {
				txt += " *"
			}
			line[i+1] = cell{text: txt, isBest: best}
		}
		grid = append(grid, line)
	}

	widths := make([]int, numCols)
	for c, h := range headers {
		widths[c] = utf8.RuneCountInString(h)
	}
	for _, row := range grid {
		for c, cell := range row {
			if n := utf8.RuneCountInString(cell.text); n > widths[c] {
				widths[c] = n
			}
		}
	}

	// Render header row.
	var hdr strings.Builder
	for c, h := range headers {
		if c > 0 {
			hdr.WriteString("  ")
		}
		padded := padRight(h, widths[c])
		if useColor {
			hdr.WriteString("\x1b[1m" + padded + "\x1b[0m")
		} else {
			hdr.WriteString(padded)
		}
	}
	fmt.Fprintln(w, strings.TrimRight(hdr.String(), " "))

	// Render separator line.
	var sep strings.Builder
	for c, width := range widths {
		if c > 0 {
			sep.WriteString("  ")
		}
		sep.WriteString(strings.Repeat("─", width))
	}
	fmt.Fprintln(w, sep.String())

	// Render data rows.
	for _, row := range grid {
		var line strings.Builder
		for c, cell := range row {
			if c > 0 {
				line.WriteString("  ")
			}
			padded := padRight(cell.text, widths[c])
			if useColor && cell.isBest {
				line.WriteString("\x1b[32m" + padded + "\x1b[0m")
			} else {
				line.WriteString(padded)
			}
		}
		fmt.Fprintln(w, strings.TrimRight(line.String(), " "))
	}

	if len(doc.Rows) == 0 {
		fmt.Fprintln(w, "(no differing rows)")
	}

	// Footer with full URLs.
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Links:")
	for i, l := range doc.Listings {
		fmt.Fprintf(w, "  #%d %s\n", i+1, l.URL)
	}
}

func padRight(s string, width int) string {
	n := utf8.RuneCountInString(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

func formatCompareHumanValue(key string, v any, currency string, wide bool) string {
	if v == nil {
		if key == "price" {
			return "Po dogovoru"
		}
		return "—"
	}
	switch key {
	case "price":
		if f, ok := toFloat64(v); ok {
			return formatCompareMoney(f, currency)
		}
	case "price_per_m2":
		if f, ok := toFloat64(v); ok {
			return formatCompareMoney(f, currency) + "/m²"
		}
	case "distance_km":
		if f, ok := toFloat64(v); ok {
			return fmt.Sprintf("%.1f km", f)
		}
	case "attr:kilometra-a", "attr:kilometraza", "attr:km":
		if f, ok := toFloat64(v); ok {
			return groupThousands(int(math.Round(f))) + " km"
		}
	}

	switch t := v.(type) {
	case bool:
		if t {
			return "✓"
		}
		return "✗"
	case float64:
		return trimFloat(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return "—"
		}
		if !wide {
			s = truncate(s, 36)
		}
		return s
	default:
		s := fmt.Sprint(t)
		if !wide {
			s = truncate(s, 36)
		}
		return s
	}
}

func formatCompareMoney(amount float64, currency string) string {
	if currency == domain.CurrencyEUR {
		return fmt.Sprintf("%.2f EUR", amount)
	}
	return groupThousands(int(math.Round(amount))) + " KM"
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}
