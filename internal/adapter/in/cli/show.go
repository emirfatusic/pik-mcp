package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"text/tabwriter"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// ShowCmd prints the full detail of one or more listings. Aliases: listing, get.
type ShowCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`

	IDs       []string `arg:"" optional:"" name:"ids" help:"Listing IDs or OLX.ba article URLs."`
	IDsFile   string   `name:"ids-file" help:"File with one listing ID or URL per line ('-' reads stdin)."`
	Resume    bool   `name:"resume" help:"With --out, skip IDs already present in the output file."`
	NoImages  bool   `name:"no-images" help:"Do not print image URLs."`
	Specified bool   `name:"equipment-specified" help:"Hide equipment the seller did not declare."`
	Currency  string `name:"currency" default:"KM" enum:"KM,EUR" help:"Display currency for the human output."`
	Near      string `name:"near" help:"Show distance from this city or lat,lon."`
	Compact   bool   `name:"compact" help:"Print a compact comparison table in human mode."`
	NoLink    bool   `name:"no-link" help:"Omit the URL column in --compact mode."`
	Envelope  bool   `name:"envelope" help:"Wrap JSON output in {schema_version, items} regardless of listing count."`
}

func (c *ShowCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())

	ids, err := c.collectIDs()
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("no listing IDs given; pass IDs or --ids-file")
	}

	format := inferFormat(c.OutputFlags)
	stream := format == "jsonl"
	outPath := c.Out
	var existing []byte
	var existingIDs map[int]bool
	if c.Resume && outPath != "" {
		existingIDs, existing, err = readExistingDetails(outPath)
		if err != nil {
			return err
		}
		var kept []int
		for _, id := range ids {
			if !existingIDs[id] {
				kept = append(kept, id)
			}
		}
		ids = kept
		if len(ids) == 0 {
			if !c.Quiet {
				fmt.Fprintln(os.Stderr, "resume: nothing new")
			}
			return nil
		}
	}

	var streamW io.Writer
	if stream {
		if outPath != "" {
			flags := os.O_CREATE | os.O_WRONLY
			if c.Resume {
				flags |= os.O_APPEND
			} else {
				flags |= os.O_TRUNC
			}
			f, err := os.OpenFile(outPath, flags, 0o644)
			if err != nil {
				return fmt.Errorf("opening %s: %w", outPath, err)
			}
			streamW = f
			defer f.Close()
		} else {
			streamW = out
		}
	}

	var res *resolver
	var near *domain.GeoPoint
	if c.Near != "" {
		res = newResolver(ctx, gateway)
		near, err = res.ResolveNear(c.Near)
		if err != nil {
			return err
		}
	}

	type result struct {
		idx int
		doc *domain.DetailDoc
		raw domain.ListingDetail
		err error
	}
	results := make(chan result, len(ids))
	var wg sync.WaitGroup
	var done atomic.Int64
	showProgress := len(ids) > 20 && !c.Quiet
	for i, id := range ids {
		i, id := i, id
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := gateway.Listing(ctx, id)
			r := result{idx: i, err: err}
			if err == nil {
				r.raw = d
			}
			n := done.Add(1)
			if showProgress && (n%20 == 0 || int(n) == len(ids)) {
				fmt.Fprintf(os.Stderr, "\rdetails: %d/%d", n, len(ids))
			}
			results <- r
		}()
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	attrCache := make(map[int]domain.AttributeSet)
	ordered := make([]result, len(ids))
	var failures int
	for r := range results {
		if r.err != nil {
			ordered[r.idx] = r
			failures++
			fmt.Fprintf(os.Stderr, "\nwarning: listing %d: %v\n", ids[r.idx], r.err)
			continue
		}
		service.NormalizeListingAttributeTypesWithCache(ctx, gateway, attrCache, &r.raw)
		r.doc = domain.NewDetailDoc(r.raw)
		ordered[r.idx] = r
		if stream {
			doc := r.doc
			if near != nil {
				applyDetailDistance(doc, &r.raw, near)
			}
			if err := writeDetailLine(streamW, doc, splitFields(c.Fields), c.Slim); err != nil {
				return err
			}
		}
	}
	if showProgress {
		fmt.Fprintln(os.Stderr)
	}
	if failures > 0 && c.Out != "" {
		fmt.Fprintf(os.Stderr, "show: %d of %d listings failed\n", failures, len(ids))
	}

	if !stream {
		var docs []*domain.DetailDoc
		var raws []domain.ListingDetail
		for _, r := range ordered {
			if r.err != nil {
				continue
			}
			if near != nil {
				applyDetailDistance(r.doc, &r.raw, near)
			}
			docs = append(docs, r.doc)
			raws = append(raws, r.raw)
		}
		if err := c.writeDetails(out, format, existing, docs, raws); err != nil {
			return err
		}
	}

	if failures > 0 {
		return fmt.Errorf("%d of %d listings failed", failures, len(ids))
	}
	return nil
}

func (c *ShowCmd) collectIDs() ([]int, error) {
	ids := make([]int, 0, len(c.IDs))
	for _, raw := range c.IDs {
		id, err := domain.ParseListingID(raw)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if c.IDsFile == "" {
		return dedupeInts(ids), nil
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
		fields := strings.Fields(line)
		for _, f := range fields {
			id, err := domain.ParseListingID(f)
			if err != nil {
				return nil, fmt.Errorf("invalid listing ID or URL %q in %s: %w", f, c.IDsFile, err)
			}
			ids = append(ids, id)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", c.IDsFile, err)
	}
	return dedupeInts(ids), nil
}

func (c *ShowCmd) writeDetails(out io.Writer, format string, existing []byte, docs []*domain.DetailDoc, raws []domain.ListingDetail) error {
	target, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer target.close()
	fields := splitFields(c.Fields)

	switch format {
	case "json":
		if c.Envelope {
			arr := make([]any, 0, len(docs))
			for _, d := range docs {
				m, err := project(d, fields)
				if err != nil {
					return err
				}
				arr = append(arr, m)
			}
			if c.Resume && len(existing) > 0 {
				merged, err := mergeEnvelopeJSON(existing, arr)
				if err != nil {
					return err
				}
				arr = merged
			}
			return target.writeJSON(map[string]any{
				"schema_version": domain.SchemaVersion,
				"items":          arr,
			}, true)
		}
		if len(docs) == 0 {
			return target.writeJSON([]any{}, true)
		}
		if c.Resume && len(existing) > 0 {
			merged, err := mergeDetailJSON(existing, docs, fields)
			if err != nil {
				return err
			}
			return target.writeJSON(merged, true)
		}
		if len(docs) == 1 {
			return writeDetailJSON(target.w, docs[0], fields, true, c.Slim)
		}
		arr := make([]any, 0, len(docs))
		for _, d := range docs {
			m, err := project(d, fields)
			if err != nil {
				return err
			}
			arr = append(arr, m)
		}
		return target.writeJSON(arr, true)
	case "csv", "tsv":
		return writeDetailsCSV(target, raws, fields)
	default:
		if c.Compact {
			printCompactDetails(target.w, raws, c.Currency, c.Wide, c.NoLink)
			return nil
		}
		for i := range docs {
			if i > 0 {
				fmt.Fprintln(target.w, strings.Repeat("─", 72))
			}
			printDetail(target.w, raws[i], c.NoImages, c.Specified, c.Currency)
		}
		return nil
	}
}

func writeDetailLine(w io.Writer, d *domain.DetailDoc, fields []string, slim bool) error {
	var payload any = d
	if len(fields) > 0 {
		m, err := project(d, fields)
		if err != nil {
			return err
		}
		payload = m
	}
	if slim {
		return writeSlimJSONItem(w, payload, false, hasFieldName(fields, "images"))
	}
	return writeJSONDoc(w, payload, false)
}

func writeDetailJSON(w io.Writer, d *domain.DetailDoc, fields []string, indent, slim bool) error {
	var payload any = d
	if len(fields) > 0 {
		m, err := project(d, fields)
		if err != nil {
			return err
		}
		payload = m
	}
	if slim {
		return writeSlimJSON(w, payload, indent, hasFieldName(fields, "images"))
	}
	return writeJSONDoc(w, payload, indent)
}

func applyDetailDistance(doc *domain.DetailDoc, raw *domain.ListingDetail, near *domain.GeoPoint) {
	if doc == nil || near == nil {
		return
	}
	city := raw.MainCity()
	if city == nil {
		return
	}
	lat, lon, ok := city.Location.Float()
	if !ok {
		return
	}
	dist := domain.HaversineKM(near.Lat, near.Lon, lat, lon)
	doc.DistanceKM = &dist
	raw.DistanceKM = &dist
}

func readExistingDetails(path string) (map[int]bool, []byte, error) {
	ids := map[int]bool{}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ids, nil, nil
		}
		return nil, nil, fmt.Errorf("resume: reading %s: %w", path, err)
	}
	var arr []any
	if err := json.Unmarshal(raw, &arr); err == nil {
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok {
				if id, ok := numericID(m["id"]); ok {
					ids[id] = true
				}
			}
		}
		return ids, raw, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		if id, ok := numericID(obj["id"]); ok {
			ids[id] = true
		}
		if items, ok := obj["items"].([]any); ok {
			for _, item := range items {
				if m, ok := item.(map[string]any); ok {
					if id, ok := numericID(m["id"]); ok {
						ids[id] = true
					}
				}
			}
		}
		return ids, raw, nil
	}
	// JSON Lines.
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err == nil {
			if id, ok := numericID(m["id"]); ok {
				ids[id] = true
			}
		}
	}
	return ids, raw, nil
}

func mergeDetailJSON(existing []byte, docs []*domain.DetailDoc, fields []string) (any, error) {
	var prev any
	if err := json.Unmarshal(existing, &prev); err != nil {
		return nil, fmt.Errorf("resume: existing output is not valid JSON: %w", err)
	}
	add := make([]any, 0, len(docs))
	for _, d := range docs {
		m, err := project(d, fields)
		if err != nil {
			return nil, err
		}
		add = append(add, m)
	}
	switch v := prev.(type) {
	case []any:
		return append(v, add...), nil
	case map[string]any:
		if items, ok := v["items"].([]any); ok {
			return append(items, add...), nil
		}
		return append([]any{v}, add...), nil
	default:
		return append([]any{v}, add...), nil
	}
}

func mergeEnvelopeJSON(existing []byte, add []any) ([]any, error) {
	var prev any
	if err := json.Unmarshal(existing, &prev); err != nil {
		return nil, fmt.Errorf("resume: existing output is not valid JSON: %w", err)
	}
	switch v := prev.(type) {
	case map[string]any:
		if items, ok := v["items"].([]any); ok {
			return append(items, add...), nil
		}
		return append([]any{v}, add...), nil
	case []any:
		return append(v, add...), nil
	default:
		return append([]any{v}, add...), nil
	}
}

func numericID(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case string:
		i, err := strconv.Atoi(n)
		return i, err == nil
	}
	return 0, false
}

func writeDetailsCSV(t outputTarget, raws []domain.ListingDetail, fields []string) error {
	if len(fields) == 0 {
		fields = []string{"id", "title", "price", "year", "km", "fuel", "power_kw", "city", "seller", "available", "url"}
	}
	t.fields = fields
	// Reuse the search CSV renderer through schema rows.
	items := make([]domain.SearchItem, 0, len(raws))
	for _, d := range raws {
		ad := domain.Ad{ID: d.ID, CategoryID: d.CategoryID, Title: d.Title, Price: d.Price, Available: d.Available, Status: d.Status, Images: d.Images}
		if c := d.MainCity(); c != nil {
			ad.CityID, ad.CityName, ad.CantonID = c.ID, c.Name, c.CantonID
		}
		items = append(items, domain.NewSearchItem(ad, &d))
	}
	return writeSearchCSV(t, items, renderOptions{Currency: domain.CurrencyKM})
}

func printDetail(w io.Writer, d domain.ListingDetail, noImages, specified bool, currency string) {
	attrs := d.TriStateAttributes()
	fmt.Fprintln(w, d.Title)
	city := d.MainCity()
	loc := ""
	if city != nil {
		loc = city.Name
		if city.CantonID != 0 {
			loc += fmt.Sprintf(" · canton %d", city.CantonID)
		}
	}
	if d.DistanceKM != nil {
		loc += fmt.Sprintf(" · %.0f km away", *d.DistanceKM)
	}
	fmt.Fprintf(w, "%s · %s%s\n\n", domain.FormatMoney(d.Price, currency), loc, statusLabel(d.IsAvailable(), d.Status))

	if hasVehicleSummary(d, attrs) {
		fmt.Fprintf(w, "Vehicle      fuel %s · %s · %s kW (%s hp) · %s · %s doors · %s\n",
			attrString(attrs, "gorivo"), engineString(attrs, "kubikaza"),
			attrString(attrs, "kilovata-kw"), attrString(attrs, "konjskih-snaga"),
			attrString(attrs, "transmisija"), attrString(attrs, "broj-vrata"), attrString(attrs, "tip"))
		registered := triLabel(attrs["registrovan"])
		if v, ok := attrs["registrovan-do"]; ok && v != nil {
			registered = fmt.Sprint(v)
		}
		fmt.Fprintf(w, "Papers       registered: %s · customs cleared: %s · plates: %s\n",
			registered, triLabel(attrs["ocarinjen"]), attrString(attrs, "strane-tablice"))
		fmt.Fprintf(w, "Equipment    AC %s · tempomat %s · ABS %s · ESP %s   (— = seller did not declare)\n",
			triLabel(attrs["klima"]), triLabel(attrs["tempomat"]), triLabel(attrs["abs"]), triLabel(attrs["esp"]))
	}
	fmt.Fprintf(w, "Price        %s%s\n", domain.FormatMoney(d.Price, currency), discountLine(d, currency))
	if d.User.Username != "" || d.User.Type != "" {
		medals := ""
		if len(d.User.Medals) > 0 {
			medals = fmt.Sprintf(" · %d medals", len(d.User.Medals))
		}
		response := ""
		if d.User.AvgResponseTime > 0 {
			response = fmt.Sprintf(" · responds in ~%dh", d.User.AvgResponseTime)
		}
		fmt.Fprintf(w, "Seller       %s · %s%s%s\n", normaliseSeller(d.User.Type), d.User.Username, medals, response)
	}
	if desc := d.DescriptionText(); desc != "" {
		fmt.Fprintf(w, "Description  %s\n", indentLines(desc, 13))
	}
	if !noImages && len(d.Images) > 0 {
		fmt.Fprintf(w, "Images       %d · %s\n", len(d.Images), firstImage(d.Images))
	}
	detailParts := []string{fmt.Sprintf("id %d", d.ID)}
	if d.Status != "" {
		detailParts = append(detailParts, "status "+d.Status)
	}
	if d.ListingType != "" {
		detailParts = append(detailParts, "type "+d.ListingType)
	}
	detailParts = append(detailParts, fmt.Sprintf("views %d", d.Views))
	if d.Brand.Name != "" {
		detailParts = append(detailParts, "brand "+d.Brand.Name)
	}
	if d.Model.Name != "" {
		detailParts = append(detailParts, "model "+d.Model.Name)
	}
	if d.Category.Name != "" {
		detailParts = append(detailParts, "category "+d.Category.Name)
	}
	fmt.Fprintf(w, "Details      %s\n", strings.Join(detailParts, " · "))
	if d.CreatedAt > 0 {
		if d.Additional.UpdatedAt > 0 {
			fmt.Fprintf(w, "Dates        created %s · updated %s\n",
				unixDate(d.CreatedAt), unixDate(d.Additional.UpdatedAt))
		} else {
			fmt.Fprintf(w, "Dates        created %s\n", unixDate(d.CreatedAt))
		}
	}

	// Every attribute, grouped, with honest tri-state rendering.
	for _, g := range d.AttributeGroups() {
		var lines []string
		for _, a := range g.Attributes {
			v := valueLabel(a, specified)
			if v == "" {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s %s", a.Name, v))
		}
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintln(w)
		fmt.Fprintf(w, "%s\n", g.Name)
		for _, line := range lines {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
}

func printDetailLink(w io.Writer, d domain.ListingDetail) {
	fmt.Fprintln(w, d.URL())
}

func statusLabel(available bool, status string) string {
	if available {
		return " · available"
	}
	s := strings.ToLower(strings.TrimSpace(status))
	switch s {
	case "reserved":
		return " · RESERVED"
	case "", "active", "sold":
		return " · SOLD"
	default:
		return " · " + s
	}
}

func attrString(attrs map[string]any, code string) string {
	v, ok := attrs[code]
	if !ok || v == nil {
		return "—"
	}
	switch t := v.(type) {
	case float64:
		return trimFloat(t)
	case bool:
		if t {
			return "yes"
		}
		return "no"
	default:
		return fmt.Sprint(t)
	}
}

func engineString(attrs map[string]any, code string) string {
	v, ok := attrs[code]
	if !ok || v == nil {
		return "—"
	}
	if f, ok := v.(float64); ok {
		return trimFloat(f) + " l"
	}
	return fmt.Sprint(v)
}

func valueLabel(a domain.Attribute, specified bool) string {
	v := a.Value
	if s, ok := v.(string); ok {
		switch strings.ToLower(s) {
		case "true":
			return "✓"
		case "false":
			if specified {
				return ""
			}
			return "— (not declared)"
		}
	}
	if v == nil && specified {
		return ""
	}
	if v == nil {
		return "—"
	}
	return fmt.Sprint(v)
}

func discountLine(d domain.ListingDetail, currency string) string {
	if d.RegularPrice == nil {
		return " · no discount history"
	}
	return fmt.Sprintf(" · was %s", domain.FormatMoney(*d.RegularPrice, currency))
}

func indentLines(s string, pad int) string {
	lines := strings.Split(s, "\n")
	if len(lines) == 0 {
		return s
	}
	prefix := strings.Repeat(" ", pad)
	return strings.Join(lines, "\n"+prefix)
}

func firstImage(images []string) string {
	if len(images) == 0 {
		return ""
	}
	return images[0]
}

func hasVehicleSummary(d domain.ListingDetail, attrs map[string]any) bool {
	if d.CategoryID == 18 {
		return true
	}
	for _, k := range []string{
		"gorivo", "kubikaza", "kilovata-kw", "konjskih-snaga",
		"transmisija", "broj-vrata", "tip",
		"registrovan", "registrovan-do", "ocarinjen", "strane-tablice",
		"klima", "tempomat", "abs", "esp",
	} {
		if _, ok := attrs[k]; ok {
			return true
		}
	}
	return false
}

func unixDate(unix int64) string {
	if unix <= 0 {
		return "—"
	}
	return time.Unix(unix, 0).Format("2006-01-02")
}

func normaliseSeller(t string) string {
	if t == "shop" {
		return "shop"
	}
	return "private"
}

func printCompactDetails(w io.Writer, raws []domain.ListingDetail, currency string, wide bool, noLink bool) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if noLink {
		fmt.Fprintln(tw, "ID\tPRICE\tCITY\tPHOTOS\tTITLE\tDESCRIPTION")
	} else {
		fmt.Fprintln(tw, "ID\tPRICE\tCITY\tPHOTOS\tTITLE\tDESCRIPTION\tURL")
	}
	for _, d := range raws {
		price := "Po dogovoru"
		if !d.PriceByAgreement && d.Price > 0 {
			price = domain.FormatMoney(d.Price, currency)
		}
		city := "-"
		if c := d.MainCity(); c != nil && c.Name != "" {
			city = c.Name
		}
		desc := strings.Join(strings.Fields(d.DescriptionText()), " ")
		title := d.Title
		if !wide {
			title = truncate(title, 48)
			desc = truncate(desc, 64)
		}
		if noLink {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%s\t%s\n", d.ID, price, city, len(d.Images), title, desc)
		} else {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%s\t%s\t%s\n", d.ID, price, city, len(d.Images), title, desc, d.URL())
		}
	}
	tw.Flush()
}
