package domain

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Watch event type constants emitted by ComputeWatchDiff.
const (
	WatchEventNew          = "new"
	WatchEventPriceChanged = "price_changed"
	WatchEventRemoved      = "removed"
)

// WatchQuery stores structured search parameters for a saved watch so watches
// can be created and executed uniformly across CLI and MCP.
type WatchQuery struct {
	Keyword           string   `json:"keyword,omitempty"`
	OrKeywords        []string `json:"or_keywords,omitempty"`
	CategoryIDs       []int    `json:"category_ids,omitempty"`
	BrandIDs          []int    `json:"brand_ids,omitempty"`
	ModelIDs          []int    `json:"model_ids,omitempty"`
	PriceFrom         *int     `json:"price_from,omitempty"`
	PriceTo           *int     `json:"price_to,omitempty"`
	CantonIDs         []int    `json:"canton_ids,omitempty"`
	CityIDs           []int    `json:"city_ids,omitempty"`
	AttrSpecs         []string `json:"attrs,omitempty"`
	State             string   `json:"state,omitempty"`
	ListingType       string   `json:"listing_type,omitempty"`
	SortBy            string   `json:"sort_by,omitempty"`
	SortOrder         string   `json:"sort_order,omitempty"`
	Fuel              string   `json:"fuel,omitempty"`
	Transmission      string   `json:"transmission,omitempty"`
	MinYear           *int     `json:"min_year,omitempty"`
	MaxYear           *int     `json:"max_year,omitempty"`
	MinKM             *int     `json:"min_km,omitempty"`
	MaxKM             *int     `json:"max_km,omitempty"`
	MinPower          *int     `json:"min_power,omitempty"`
	MaxPower          *int     `json:"max_power,omitempty"`
	MinRAMGB          *int     `json:"min_ram_gb,omitempty"`
	MaxRAMGB          *int     `json:"max_ram_gb,omitempty"`
	MinSSDGB          *int     `json:"min_ssd_gb,omitempty"`
	CPU               string   `json:"cpu,omitempty"`
	MinCPUGen         *int     `json:"min_cpu_gen,omitempty"`
	RAMType           string   `json:"ram_type,omitempty"`
	SellerType        string   `json:"seller_type,omitempty"`
	MinPhotos         int      `json:"min_photos,omitempty"`
	HasDescription    bool     `json:"has_description,omitempty"`
	DescContains      []string `json:"desc_contains,omitempty"`
	DescExcludes      []string `json:"desc_excludes,omitempty"`
	TitleContains     []string `json:"title_contains,omitempty"`
	ExcludeTitle      []string `json:"exclude_title,omitempty"`
	Require           []string `json:"require,omitempty"`
	Delivery          bool     `json:"delivery,omitempty"`
	HasPrice          bool     `json:"has_price,omitempty"`
	StrictCity        bool     `json:"strict_city,omitempty"`
	ExcludeNoise      bool     `json:"exclude_noise,omitempty"`
	ExcludeForeign    bool     `json:"exclude_foreign,omitempty"`
	OnlyDiscounted    bool     `json:"only_discounted,omitempty"`
	QueryMinDiscount  float64  `json:"query_min_discount,omitempty"`
	Dedupe            *bool    `json:"dedupe,omitempty"`
	DedupeCrossSeller bool     `json:"dedupe_cross_seller,omitempty"`
	IncludeSold       bool     `json:"include_sold,omitempty"`
	OnlySold          bool     `json:"only_sold,omitempty"`
	MaxPages          int      `json:"max_pages,omitempty"`
}

// HasAny reports whether at least one search filter or keyword is populated.
func (q WatchQuery) HasAny() bool {
	return strings.TrimSpace(q.Keyword) != "" ||
		len(q.OrKeywords) > 0 ||
		len(q.CategoryIDs) > 0 ||
		len(q.BrandIDs) > 0 ||
		len(q.ModelIDs) > 0 ||
		q.PriceFrom != nil ||
		q.PriceTo != nil ||
		len(q.CantonIDs) > 0 ||
		len(q.CityIDs) > 0 ||
		len(q.AttrSpecs) > 0 ||
		strings.TrimSpace(q.State) != "" ||
		strings.TrimSpace(q.ListingType) != "" ||
		strings.TrimSpace(q.Fuel) != "" ||
		strings.TrimSpace(q.Transmission) != "" ||
		q.MinYear != nil || q.MaxYear != nil ||
		q.MinKM != nil || q.MaxKM != nil ||
		q.MinPower != nil || q.MaxPower != nil ||
		q.MinRAMGB != nil || q.MaxRAMGB != nil ||
		q.MinSSDGB != nil ||
		strings.TrimSpace(q.CPU) != "" ||
		q.MinCPUGen != nil ||
		strings.TrimSpace(q.RAMType) != "" ||
		strings.TrimSpace(q.SellerType) != "" ||
		q.MinPhotos > 0 ||
		q.HasDescription ||
		len(q.DescContains) > 0 ||
		len(q.DescExcludes) > 0 ||
		len(q.TitleContains) > 0 ||
		len(q.ExcludeTitle) > 0 ||
		len(q.Require) > 0 ||
		q.Delivery ||
		q.HasPrice ||
		q.StrictCity ||
		q.ExcludeNoise ||
		q.ExcludeForeign ||
		q.OnlyDiscounted ||
		q.QueryMinDiscount > 0 ||
		q.IncludeSold ||
		q.OnlySold
}

// DisplayString renders a concise CLI-style summary of the structured query.
func (q WatchQuery) DisplayString() string {
	var parts []string
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		if strings.ContainsAny(kw, " \t") {
			parts = append(parts, strconv.Quote(kw))
		} else {
			parts = append(parts, kw)
		}
	}
	for _, okw := range q.OrKeywords {
		if okw = strings.TrimSpace(okw); okw != "" {
			parts = append(parts, "--or", strconv.Quote(okw))
		}
	}
	for _, id := range q.CategoryIDs {
		parts = append(parts, "-c", strconv.Itoa(id))
	}
	for _, id := range q.BrandIDs {
		parts = append(parts, "--brand", strconv.Itoa(id))
	}
	for _, id := range q.ModelIDs {
		parts = append(parts, "--model", strconv.Itoa(id))
	}
	for _, id := range q.CantonIDs {
		parts = append(parts, "--canton", strconv.Itoa(id))
	}
	for _, id := range q.CityIDs {
		parts = append(parts, "--city", strconv.Itoa(id))
	}
	if q.PriceFrom != nil {
		parts = append(parts, "--price-from", strconv.Itoa(*q.PriceFrom))
	}
	if q.PriceTo != nil {
		parts = append(parts, "--price-to", strconv.Itoa(*q.PriceTo))
	}
	if q.State != "" {
		parts = append(parts, "--state", q.State)
	}
	if q.ListingType != "" {
		parts = append(parts, "--listing-type", q.ListingType)
	}
	if q.Fuel != "" {
		parts = append(parts, "--fuel", q.Fuel)
	}
	if q.Transmission != "" {
		parts = append(parts, "--transmission", q.Transmission)
	}
	if q.MinYear != nil {
		parts = append(parts, "--min-year", strconv.Itoa(*q.MinYear))
	}
	if q.MaxYear != nil {
		parts = append(parts, "--max-year", strconv.Itoa(*q.MaxYear))
	}
	if q.MinKM != nil {
		parts = append(parts, "--min-km", strconv.Itoa(*q.MinKM))
	}
	if q.MaxKM != nil {
		parts = append(parts, "--max-km", strconv.Itoa(*q.MaxKM))
	}
	if q.MinRAMGB != nil {
		parts = append(parts, "--min-ram", strconv.Itoa(*q.MinRAMGB))
	}
	if q.MaxRAMGB != nil {
		parts = append(parts, "--max-ram", strconv.Itoa(*q.MaxRAMGB))
	}
	if q.MinSSDGB != nil {
		parts = append(parts, "--min-ssd", strconv.Itoa(*q.MinSSDGB))
	}
	if q.CPU != "" {
		parts = append(parts, "--cpu", q.CPU)
	}
	if q.MinCPUGen != nil {
		parts = append(parts, "--min-cpu-gen", strconv.Itoa(*q.MinCPUGen))
	}
	if q.RAMType != "" {
		parts = append(parts, "--ram-type", q.RAMType)
	}
	for _, spec := range q.AttrSpecs {
		if spec = strings.TrimSpace(spec); spec != "" {
			parts = append(parts, "--attr", spec)
		}
	}
	if q.HasPrice {
		parts = append(parts, "--has-price")
	}
	if q.StrictCity {
		parts = append(parts, "--strict-city")
	}
	if q.ExcludeNoise {
		parts = append(parts, "--exclude-noise")
	}
	if q.ExcludeForeign {
		parts = append(parts, "--exclude-foreign")
	}
	if q.SortBy != "" {
		parts = append(parts, "--sort-by", q.SortBy)
	}
	if q.SortOrder != "" {
		parts = append(parts, "--sort-order", q.SortOrder)
	}
	if len(parts) == 0 {
		return "(all listings)"
	}
	return strings.Join(parts, " ")
}

// WatchSnapshot captures the persisted state of one listing from a previous run.
type WatchSnapshot struct {
	ID        int     `json:"id"`
	Title     string  `json:"title"`
	Price     float64 `json:"price"`
	URL       string  `json:"url"`
	Available bool    `json:"available"`
}

// WatchDealMatch records optional deal benchmark metrics when a watch event beats
// the category/model market median by at least the watch's min_discount threshold.
type WatchDealMatch struct {
	BenchmarkPrice float64 `json:"benchmark_price"`
	DiscountPct    float64 `json:"discount_pct"`
	PeerCount      int     `json:"peer_count"`
	BenchmarkScope string  `json:"benchmark_scope,omitempty"`
	Unit           string  `json:"unit,omitempty"`
}

// WatchEvent describes a change detected between watch runs.
type WatchEvent struct {
	SchemaVersion int             `json:"schema_version"`
	Type          string          `json:"type"` // new, price_changed, removed
	Name          string          `json:"watch"`
	ID            int             `json:"id"`
	Title         string          `json:"title,omitempty"`
	URL           string          `json:"url,omitempty"`
	Price         float64         `json:"price,omitempty"`
	OldPrice      float64         `json:"old_price,omitempty"`
	Available     bool            `json:"available"`
	At            string          `json:"at"`
	IsDeal        bool            `json:"is_deal,omitempty"`
	Deal          *WatchDealMatch `json:"deal,omitempty"`
}

// IsPriceDrop reports whether this event represents a strict price reduction
// between two explicit positive prices.
func (e WatchEvent) IsPriceDrop() bool {
	return e.Type == WatchEventPriceChanged && e.OldPrice > 0 && e.Price > 0 && e.Price < e.OldPrice
}

// IsAlertable reports whether this event should trigger buyer alert sinks
// (new listings and price drops).
func (e WatchEvent) IsAlertable() bool {
	return e.Type == WatchEventNew || e.IsPriceDrop()
}

// WatchEntry is one saved watch persisted in watches.json.
type WatchEntry struct {
	Name          string                   `json:"name"`
	Search        string                   `json:"search,omitempty"`
	Query         *WatchQuery              `json:"query,omitempty"`
	MinDiscount   float64                  `json:"min_discount,omitempty"`
	Webhooks      []string                 `json:"webhooks,omitempty"`
	WebhookFormat string                   `json:"webhook_format,omitempty"`
	LastRun       string                   `json:"last_run,omitempty"`
	UnseenEvents  []WatchEvent             `json:"unseen_events,omitempty"`
	Listings      map[string]WatchSnapshot `json:"listings"`
}

// EffectiveSearch returns the human-readable search summary for display.
func (e *WatchEntry) EffectiveSearch() string {
	if e == nil {
		return ""
	}
	if s := strings.TrimSpace(e.Search); s != "" {
		return s
	}
	if e.Query != nil {
		return e.Query.DisplayString()
	}
	return ""
}

// WatchFile is the root JSON payload stored at watches.json.
type WatchFile struct {
	Watches map[string]*WatchEntry `json:"watches"`
}

// WatchInfo is the summary representation returned by watch list/add operations.
type WatchInfo struct {
	SchemaVersion int         `json:"schema_version"`
	Name          string      `json:"name"`
	Search        string      `json:"search,omitempty"`
	Query         *WatchQuery `json:"query,omitempty"`
	MinDiscount   float64     `json:"min_discount,omitempty"`
	Webhooks      []string    `json:"webhooks,omitempty"`
	WebhookFormat string      `json:"webhook_format,omitempty"`
	LastRun       string      `json:"last_run,omitempty"`
	Listings      int         `json:"listings"`
	UnseenCount   int         `json:"unseen_count,omitempty"`
}

// ToInfo converts a WatchEntry into its summary WatchInfo representation.
func (e *WatchEntry) ToInfo() WatchInfo {
	var webhooks []string
	if len(e.Webhooks) > 0 {
		webhooks = append([]string(nil), e.Webhooks...)
	}
	return WatchInfo{
		SchemaVersion: SchemaVersion,
		Name:          e.Name,
		Search:        e.EffectiveSearch(),
		Query:         e.Query,
		MinDiscount:   e.MinDiscount,
		Webhooks:      webhooks,
		WebhookFormat: e.WebhookFormat,
		LastRun:       e.LastRun,
		Listings:      len(e.Listings),
		UnseenCount:   len(e.UnseenEvents),
	}
}

// WatchRunResult summarizes a single watch execution.
type WatchRunResult struct {
	SchemaVersion int          `json:"schema_version"`
	Watch         string       `json:"watch"`
	RanAt         string       `json:"ran_at"`
	TotalListings int          `json:"total_listings"`
	Events        []WatchEvent `json:"events"`
	NewCount      int          `json:"new_count"`
	PriceChanged  int          `json:"price_changed_count"`
	RemovedCount  int          `json:"removed_count"`
	DealCount     int          `json:"deal_count,omitempty"`
}

// WatchRunError records a per-watch failure during a multi-watch (--all) run.
type WatchRunError struct {
	Watch string `json:"watch"`
	Error string `json:"error"`
}

// WatchRunAllResult summarizes evaluating all saved watches in one pass.
type WatchRunAllResult struct {
	SchemaVersion int              `json:"schema_version"`
	RanAt         string           `json:"ran_at"`
	Watches       []WatchRunResult `json:"watches"`
	Events        []WatchEvent     `json:"events"`
	Errors        []WatchRunError  `json:"errors,omitempty"`
}

// ComputeWatchDiff diffs current listings against prev snapshots and returns the
// next snapshot map plus deterministically sorted WatchEvents.
func ComputeWatchDiff(watchName string, prev map[string]WatchSnapshot, ads []Ad, now time.Time) (map[string]WatchSnapshot, []WatchEvent) {
	ts := now.UTC().Format(time.RFC3339)
	next := make(map[string]WatchSnapshot, len(ads))
	for _, ad := range ads {
		next[fmt.Sprint(ad.ID)] = WatchSnapshot{
			ID:        ad.ID,
			Title:     ad.Title,
			Price:     ad.Price,
			URL:       ad.URL(),
			Available: ad.IsAvailable(),
		}
	}

	events := make([]WatchEvent, 0)
	for key, snap := range next {
		old, seen := prev[key]
		switch {
		case !seen:
			events = append(events, WatchEvent{
				SchemaVersion: SchemaVersion,
				Type:          WatchEventNew,
				Name:          watchName,
				ID:            snap.ID,
				Title:         snap.Title,
				URL:           snap.URL,
				Price:         snap.Price,
				Available:     snap.Available,
				At:            ts,
			})
		case old.Price != snap.Price:
			events = append(events, WatchEvent{
				SchemaVersion: SchemaVersion,
				Type:          WatchEventPriceChanged,
				Name:          watchName,
				ID:            snap.ID,
				Title:         snap.Title,
				URL:           snap.URL,
				Price:         snap.Price,
				OldPrice:      old.Price,
				Available:     snap.Available,
				At:            ts,
			})
		}
	}
	for key, old := range prev {
		if _, still := next[key]; still {
			continue
		}
		events = append(events, WatchEvent{
			SchemaVersion: SchemaVersion,
			Type:          WatchEventRemoved,
			Name:          watchName,
			ID:            old.ID,
			Title:         old.Title,
			URL:           old.URL,
			Price:         old.Price,
			Available:     old.Available,
			At:            ts,
		})
	}

	sort.Slice(events, func(i, j int) bool {
		if events[i].Type != events[j].Type {
			return events[i].Type < events[j].Type
		}
		return events[i].ID < events[j].ID
	})
	return next, events
}
