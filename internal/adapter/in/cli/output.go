package cli

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// OutputFlags are shared by every command that emits data.
type OutputFlags struct {
	JSON    bool   `name:"json" help:"Machine-readable JSON document with a stable schema."`
	JSONL   bool   `name:"jsonl" aliases:"ndjson" help:"Machine-readable JSON Lines (one item per line)."`
	Fields  string `name:"fields" help:"Comma-separated field projection, e.g. id,title,price,year,km,city."`
	Out     string `name:"out" help:"Write to FILE; format inferred from the extension or --format."`
	Format  string `name:"format" help:"Output format (default: infer from --out, else table/JSON)."`
	NoColor bool   `name:"no-color" help:"Disable ANSI colours (NO_COLOR is also honoured)."`
	Wide    bool   `name:"wide" help:"Do not truncate columns."`
	NoTrunc bool   `name:"no-truncate" help:"Do not truncate columns."`
	Slim    bool   `name:"slim" help:"Omit null/empty fields, image URLs, and per-item schema_version in JSON/JSONL output."`
	Quiet   bool   `name:"quiet" short:"q" help:"Suppress diagnostic messages on stderr."`
}

// HTTPFlags configure pacing, retries, cache and verbosity.
type HTTPFlags struct {
	Timeout     string  `name:"timeout" default:"20s" help:"Per-request timeout (e.g. 15s)."`
	Concurrency int     `name:"concurrency" default:"2" help:"Maximum concurrent requests (hard cap 4)."`
	RPS         float64 `name:"rps" default:"2" help:"Requests per second (default 2)."`
	CacheDir    string  `name:"cache" help:"Cache directory (default: XDG cache /olx-ba/http)."`
	CacheTTL    string  `name:"cache-ttl" default:"15m" help:"Cache lifetime, e.g. 15m or 1h."`
	NoCache     bool    `name:"no-cache" help:"Bypass the response cache."`
	Offline     bool    `name:"offline" help:"Work only from cached responses."`
	Verbose     bool    `name:"verbose" short:"v" help:"Show request/retry details on stderr."`
}

// maxConcurrency is the documented hard cap.
const maxConcurrency = 4

func (f HTTPFlags) options() port.HTTPOptions {
	opts := port.DefaultHTTPOptions()
	if d, err := domain.ParseAgeDuration(f.Timeout); err == nil && d > 0 {
		opts.Timeout = d
	}
	if f.Concurrency > 0 {
		opts.Concurrency = min(f.Concurrency, maxConcurrency)
	}
	if f.RPS > 0 {
		opts.RPS = f.RPS
	}
	opts.CacheDir = f.CacheDir
	if d, err := domain.ParseAgeDuration(f.CacheTTL); err == nil {
		opts.CacheTTL = d
	}
	opts.NoCache = f.NoCache
	opts.Offline = f.Offline
	opts.Verbose = f.Verbose
	opts.Log = os.Stderr
	return opts
}

type renderOptions struct {
	Currency     string
	IncludeSold  bool
	ShowDiscount bool
	Wide         bool
	NoLink       bool
	URLOnly      bool
}

// outputTarget decides between stdout, a file, and the output format.
type outputTarget struct {
	w      io.Writer
	closer io.Closer
	format string
	fields []string
	human  bool
	slim   bool
}

var fieldAliases = map[string]string{
	"cc": "engine_cc", "engine": "engine_cc",
	"kw": "power_kw", "power": "power_kw",
	"dist": "distance_km", "distance": "distance_km",
	"reg": "registered_until", "registered": "registered_until",
	"avail": "available", "availability": "available",
	"date": "created_at", "created": "created_at",
	"renewed_at": "bumped_at", "renewed": "bumped_at", "bumped": "bumped_at",
	"link": "url", "photos": "photo_count", "photo_count": "photo_count",
	"seller_type": "seller.type",
	"brand_name":  "brand", "model_name": "model",
	"engine_cc": "engine_cc", "power_kw": "power_kw",
	"score": "similarity_score",
	"desc":  "description", "snippet": "description",
	"area": "area_m2", "kvadrata": "area_m2", "m2": "area_m2",
	"pm2": "price_per_m2", "price_m2": "price_per_m2", "km_m2": "price_per_m2",
}

func fieldsNeedDetails(fields []string) bool {
	for _, f := range fields {
		switch f {
		case "attributes", "detail", "description", "short_description",
			"delivery", "shipping", "free_delivery",
			"updated_at", "views",
			"seller.username", "seller.avg_response_time", "seller.delivery_enabled", "seller.medals":
			return true
		}
		if strings.HasPrefix(f, "attributes.") || strings.HasPrefix(f, "detail.") {
			return true
		}
	}
	return false
}

func normaliseField(f string) string {
	f = strings.ToLower(strings.TrimSpace(f))
	if alias, ok := fieldAliases[f]; ok {
		return alias
	}
	return f
}

func splitFields(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, normaliseField(f))
		}
	}
	return out
}

func inferFormat(flags OutputFlags) string {
	if flags.Format != "" {
		return flags.Format
	}
	if flags.JSONL {
		return "jsonl"
	}
	if flags.JSON {
		return "json"
	}
	if flags.Out != "" {
		switch strings.ToLower(filepath.Ext(flags.Out)) {
		case ".json":
			return "json"
		case ".jsonl", ".ndjson":
			return "jsonl"
		case ".csv":
			return "csv"
		case ".tsv":
			return "tsv"
		case ".txt":
			return "txt"
		}
		return "json"
	}
	return "txt"
}

func openOutput(flags OutputFlags, fallback io.Writer) (outputTarget, error) {
	format := inferFormat(flags)
	switch format {
	case "txt", "json", "jsonl", "csv", "tsv":
	default:
		return outputTarget{}, fmt.Errorf("unknown --format %q (use json, jsonl, csv, tsv or txt)", format)
	}
	if fallback == nil {
		fallback = os.Stdout
	}
	t := outputTarget{
		w:      fallback,
		format: format,
		fields: splitFields(flags.Fields),
		human:  format == "txt",
		slim:   flags.Slim,
	}
	if flags.Out != "" {
		f, err := os.Create(flags.Out)
		if err != nil {
			return outputTarget{}, fmt.Errorf("creating %s: %w", flags.Out, err)
		}
		t.w = f
		t.closer = f
	}
	return t, nil
}

func (t outputTarget) close() {
	if t.closer != nil {
		t.closer.Close() //nolint:errcheck
	}
}

// writeJSONLines emits one object per line for --jsonl/--ndjson.
func writeJSONLines[T any](w io.Writer, items []T) error {
	for _, item := range items {
		if err := writeJSONDoc(w, item, false); err != nil {
			return err
		}
	}
	return nil
}

// rejectTabular keeps commands that only have text and JSON documents from
// writing JSON into a .csv or .tsv file. Search, show and watch events have
// real tabular renderers; taxonomy and attribute listings do not.
func rejectTabular(t outputTarget, command string) error {
	if t.format == "csv" || t.format == "tsv" {
		return fmt.Errorf("%s supports text or JSON output, not %s", command, t.format)
	}
	return nil
}

func writeJSONDoc(w io.Writer, v any, indent bool) error {
	enc := json.NewEncoder(w)
	if indent {
		enc.SetIndent("", "  ")
	}
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("encoding JSON: %w", err)
	}
	return nil
}

func (t outputTarget) writeJSON(v any, indent bool) error {
	if !t.slim {
		return writeJSONDoc(t.w, v, indent)
	}
	return writeSlimJSON(t.w, v, indent, hasFieldName(t.fields, "images"))
}

func writeSlimJSON(w io.Writer, v any, indent, keepImages bool) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encoding JSON: %w", err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return fmt.Errorf("encoding JSON: %w", err)
	}
	return writeJSONDoc(w, slimValue(decoded, 0, keepImages), indent)
}

func slimValue(v any, depth int, keepImages bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if depth > 0 && k == "schema_version" {
				continue
			}
			if k == "images" && !keepImages {
				continue
			}
			sv := slimValue(val, depth+1, keepImages)
			if sv == nil {
				continue
			}
			if m, ok := sv.(map[string]any); ok && len(m) == 0 {
				continue
			}
			if arr, ok := sv.([]any); ok && len(arr) == 0 && depth > 0 {
				continue
			}
			out[k] = sv
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, elem := range x {
			out = append(out, slimValue(elem, depth+1, keepImages))
		}
		return out
	default:
		return v
	}
}

func hasFieldName(fields []string, target string) bool {
	for _, f := range fields {
		if f == target {
			return true
		}
	}
	return false
}

// projectItems applies --fields to search items for machine output.
func projectItems(items []domain.SearchItem, fields []string) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		m, err := project(item, fields)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func project(v any, fields []string) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return m, nil
	}
	projected := make(map[string]any, len(fields))
	for _, f := range fields {
		parts := strings.Split(f, ".")
		if val, ok := lookupField(m, parts); ok {
			setMap(projected, parts, val)
		}
	}
	return projected, nil
}

func lookupField(m map[string]any, parts []string) (any, bool) {
	if val, ok := lookupMap(m, parts); ok {
		return val, true
	}
	if len(parts) >= 2 && parts[0] == "attributes" {
		return lookupMap(m, append([]string{"detail"}, parts...))
	}
	if len(parts) == 1 {
		switch parts[0] {
		case "description", "short_description", "shipping", "free_delivery":
			return lookupMap(m, append([]string{"detail"}, parts...))
		}
	}
	return nil, false
}

func lookupMap(m map[string]any, path []string) (any, bool) {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[p]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func setMap(m map[string]any, path []string, val any) {
	if len(path) == 1 {
		m[path[0]] = val
		return
	}
	next, _ := m[path[0]].(map[string]any)
	if next == nil {
		next = map[string]any{}
		m[path[0]] = next
	}
	setMap(next, path[1:], val)
}

// writeSearchDocument emits one JSON document (or JSONL stream).
func writeSearchDocument(t outputTarget, items []domain.SearchItem, stats domain.PageStats, reports []domain.FilterReport, facets []domain.Facet) error {
	if t.format == "jsonl" {
		for _, item := range items {
			if len(t.fields) > 0 {
				m, err := project(item, t.fields)
				if err != nil {
					return err
				}
				if err := t.writeJSON(m, false); err != nil {
					return err
				}
				continue
			}
			if err := t.writeJSON(item, false); err != nil {
				return err
			}
		}
		return nil
	}
	doc := domain.SearchDocument{SchemaVersion: domain.SchemaVersion, Meta: stats, Filters: reports, Facets: facets}
	if items == nil {
		items = []domain.SearchItem{}
	}
	if len(t.fields) > 0 {
		projected, err := projectItems(items, t.fields)
		if err != nil {
			return err
		}
		// Preserve an array of projections under items.
		raw := map[string]any{
			"schema_version": domain.SchemaVersion,
			"items":          projected,
			"meta":           stats,
		}
		if len(reports) > 0 {
			raw["filters"] = reports
		}
		if len(facets) > 0 {
			raw["facets"] = facets
		}
		return t.writeJSON(raw, true)
	}
	doc.Items = items
	return t.writeJSON(doc, true)
}

var csvFields = []string{
	"id", "title", "year", "km", "fuel", "engine_cc", "power_kw", "transmission",
	"price", "city", "distance_km", "registered_until", "available", "status",
	"seller", "created_at", "url",
}

// writeSearchCSV emits RFC 4180 CSV/TSV.
func writeSearchCSV(t outputTarget, items []domain.SearchItem, opts renderOptions) error {
	fields := t.fields
	if len(fields) == 0 {
		fields = csvFields
	}
	cw := csv.NewWriter(t.w)
	if t.format == "tsv" {
		cw.Comma = '\t'
	}
	if err := cw.Write(fields); err != nil {
		return err
	}
	for _, item := range items {
		row := make([]string, len(fields))
		for i, f := range fields {
			row[i] = csvField(item, f, opts)
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// tableField renders one field of a search item for tables and CSV.
func tableField(item domain.SearchItem, field string, opts renderOptions) string {
	switch normaliseField(field) {
	case "id":
		return strconv.Itoa(item.ID)
	case "title":
		return item.Title
	case "url":
		return item.URL
	case "year":
		return intString(item.Year)
	case "km":
		return intGrouped(item.KM)
	case "fuel":
		return stringValue(item.Fuel)
	case "engine_cc":
		if item.EngineCC == nil {
			return "?"
		}
		return trimFloat(*item.EngineCC)
	case "power_kw":
		return intString(item.PowerKW)
	case "transmission":
		return stringValue(item.Transmission)
	case "body":
		return stringValue(item.Body)
	case "doors":
		return stringValue(item.Doors)
	case "registered_until":
		if item.RegisteredUntil != nil {
			return *item.RegisteredUntil
		}
		if item.Registered != nil {
			if *item.Registered {
				return "yes"
			}
			return "—"
		}
		return "?"
	case "registered":
		return triLabel(item.Registered)
	case "price":
		return domain.FormatMoney(item.Price.Amount, opts.Currency)
	case "price_eur":
		return domain.FormatMoney(item.Price.Amount, domain.CurrencyEUR)
	case "area_m2":
		if item.AreaM2 == nil {
			return "?"
		}
		return trimFloat(*item.AreaM2) + " m2"
	case "price_per_m2":
		if item.PricePerM2 == nil {
			return "?"
		}
		amt := *item.PricePerM2
		if opts.Currency == domain.CurrencyEUR {
			amt = domain.KMToEUR(amt)
		}
		return domain.FormatMoney(amt, opts.Currency) + "/m2"
	case "city":
		if item.City == nil {
			return "?"
		}
		return item.City.Name
	case "canton":
		if item.City == nil {
			return "?"
		}
		return item.City.Canton
	case "distance_km":
		if item.DistanceKM == nil {
			return "?"
		}
		return strconv.Itoa(int(*item.DistanceKM + 0.5))
	case "available":
		catID := 0
		if item.Category != nil {
			catID = item.Category.ID
		}
		if domain.IsEffectivelyAvailable(catID, item.Available, item.Status) {
			return "yes"
		}
		if item.Status == "reserved" {
			return "RESERVED"
		}
		if item.Status == "" {
			return "?"
		}
		return "SOLD"
	case "status":
		return item.Status
	case "seller":
		s := item.Seller.Type
		if item.Seller.Username != "" {
			s += ":" + item.Seller.Username
		}
		return s
	case "seller.type":
		return item.Seller.Type
	case "state":
		return item.State
	case "photo_count":
		return strconv.Itoa(item.PhotoCount)
	case "created_at":
		if item.CreatedAt == nil {
			return "?"
		}
		return shortDate(*item.CreatedAt)
	case "updated_at":
		if item.UpdatedAt == nil {
			return "?"
		}
		return shortDate(*item.UpdatedAt)
	case "bumped_at":
		if item.BumpedAt == nil {
			return "?"
		}
		return shortDate(*item.BumpedAt)
	case "brand":
		if item.Brand == nil {
			return "?"
		}
		return item.Brand.Name
	case "model":
		if item.Model == nil {
			return "?"
		}
		return item.Model.Name
	case "listing_type":
		return item.ListingType
	case "duplicate_of":
		if item.DuplicateOf == nil {
			return ""
		}
		return strconv.Itoa(*item.DuplicateOf)
	case "delivery":
		if item.Delivery == nil {
			return "?"
		}
		if *item.Delivery {
			return "yes"
		}
		return "no"
	case "description":
		if item.Detail == nil {
			return "?"
		}
		desc := strings.Join(strings.Fields(item.Detail.Description), " ")
		if desc == "" {
			return "—"
		}
		if !opts.Wide && len([]rune(desc)) > 80 {
			r := []rune(desc)
			return string(r[:79]) + "…"
		}
		return desc
	case "similarity_score":
		if item.SimilarityScore == nil {
			return ""
		}
		return trimFloat(*item.SimilarityScore)
	case "discount":
		if !item.Price.HasDiscount || item.Price.Regular == nil {
			return ""
		}
		old := *item.Price.Regular
		out := fmt.Sprintf("%s → %s", domain.FormatMoney(old, opts.Currency), domain.FormatMoney(item.Price.Amount, opts.Currency))
		if old > 0 {
			out += fmt.Sprintf(" (−%.0f%%)", (old-item.Price.Amount)/old*100)
		}
		if item.CreatedAt != nil {
			if t, err := time.Parse(time.RFC3339, *item.CreatedAt); err == nil {
				days := int(time.Since(t).Hours() / 24)
				if days <= 0 {
					out += " · today"
				} else {
					out += fmt.Sprintf(" · %dd", days)
				}
			}
		}
		return out
	}
	if s, ok := projectedScalar(item, field); ok {
		return s
	}
	return "?"
}

// projectedScalar renders an arbitrary dotted field from the same schema the
// JSON projection uses, so --fields price.amount works in tables and CSV too.
func projectedScalar(v any, field string) (string, bool) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", false
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", false
	}
	val, ok := lookupField(m, strings.Split(field, "."))
	if !ok {
		return "", false
	}
	switch t := val.(type) {
	case nil:
		return "", true
	case float64:
		return trimFloat(t), true
	case bool:
		return strconv.FormatBool(t), true
	case string:
		return t, true
	default:
		return fmt.Sprint(t), true
	}
}

func triLabel(v any) string {
	switch t := v.(type) {
	case bool:
		if t {
			return "✓"
		}
		return "✗"
	case nil:
		return "—"
	default:
		return fmt.Sprint(t)
	}
}

// csvField renders machine-friendly CSV values: no thousands separators,
// no "?" placeholders, and bare numbers for numeric columns.
func csvField(item domain.SearchItem, field string, opts renderOptions) string {
	switch normaliseField(field) {
	case "price":
		amount := item.Price.Amount
		if opts.Currency == domain.CurrencyEUR {
			amount = domain.KMToEUR(amount)
		}
		return strconv.FormatFloat(amount, 'f', -1, 64)
	case "price_eur":
		return strconv.FormatFloat(domain.KMToEUR(item.Price.Amount), 'f', -1, 64)
	case "km":
		if item.KM == nil {
			return ""
		}
		return strconv.Itoa(*item.KM)
	case "year":
		if item.Year == nil {
			return ""
		}
		return strconv.Itoa(*item.Year)
	case "power_kw":
		if item.PowerKW == nil {
			return ""
		}
		return strconv.Itoa(*item.PowerKW)
	case "engine_cc":
		if item.EngineCC == nil {
			return ""
		}
		return trimFloat(*item.EngineCC)
	case "distance_km":
		if item.DistanceKM == nil {
			return ""
		}
		return trimFloat(*item.DistanceKM)
	case "area_m2":
		if item.AreaM2 == nil {
			return ""
		}
		return trimFloat(*item.AreaM2)
	case "price_per_m2":
		if item.PricePerM2 == nil {
			return ""
		}
		amt := *item.PricePerM2
		if opts.Currency == domain.CurrencyEUR {
			amt = domain.KMToEUR(amt)
		}
		return strconv.FormatFloat(amt, 'f', 2, 64)
	case "available":
		catID := 0
		if item.Category != nil {
			catID = item.Category.ID
		}
		return strconv.FormatBool(domain.IsEffectivelyAvailable(catID, item.Available, item.Status))
	case "registered_until":
		if item.RegisteredUntil != nil {
			return *item.RegisteredUntil
		}
		if item.Registered != nil {
			return strconv.FormatBool(*item.Registered)
		}
		return ""
	case "registered":
		if item.Registered == nil {
			return ""
		}
		return strconv.FormatBool(*item.Registered)
	}
	v := tableField(item, field, opts)
	if v == "?" {
		return ""
	}
	return v
}

func intString(v *int) string {
	if v == nil {
		return "?"
	}
	return strconv.Itoa(*v)
}

func intGrouped(v *int) string {
	if v == nil {
		return "?"
	}
	return groupThousands(*v)
}

func groupThousands(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, ".")
	if neg {
		return "-" + out
	}
	return out
}

func stringValue(v *string) string {
	if v == nil || *v == "" {
		return "?"
	}
	return *v
}

func trimFloat(f float64) string {
	if f == float64(int64(f)) {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func shortDate(rfc3339 string) string {
	if len(rfc3339) >= 10 {
		return rfc3339[:10]
	}
	return rfc3339
}

func openURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

func copyText(text string) error {
	type candidate struct {
		name string
		args []string
	}
	var candidates []candidate
	switch runtime.GOOS {
	case "darwin":
		candidates = []candidate{{"pbcopy", nil}}
	case "windows":
		candidates = []candidate{{"clip", nil}}
	default:
		candidates = []candidate{
			{"wl-copy", nil},
			{"xclip", []string{"-selection", "clipboard"}},
			{"xsel", []string{"--clipboard", "--input"}},
		}
	}
	var last error
	for _, c := range candidates {
		cmd := exec.Command(c.name, c.args...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return nil
		} else {
			last = err
		}
	}
	if last == nil {
		last = fmt.Errorf("no clipboard utility found")
	}
	return last
}
