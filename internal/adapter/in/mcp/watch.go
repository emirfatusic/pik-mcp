package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

type watchListArgs struct {
	Name string `json:"name,omitempty" jsonschema:"optional watch name to inspect (including its unseen events)"`
}

type watchListOutput struct {
	SchemaVersion int                 `json:"schema_version"`
	Watches       []domain.WatchInfo  `json:"watches"`
	UnseenEvents  []domain.WatchEvent `json:"unseen_events,omitempty"`
}

type watchAddArgs struct {
	Name              string   `json:"name" jsonschema:"unique watch name"`
	Search            string   `json:"search,omitempty" jsonschema:"optional CLI-style search flags, e.g. '-c 18 --canton 3 --price-to 9780 --fuel benzin'"`
	Keyword           string   `json:"keyword,omitempty" jsonschema:"search keyword, e.g. 'golf 7'"`
	CategoryID        int      `json:"category_id,omitempty" jsonschema:"single category ID from list_categories"`
	CategoryIDs       []int    `json:"category_ids,omitempty" jsonschema:"multiple category IDs from list_categories"`
	BrandID           int      `json:"brand_id,omitempty" jsonschema:"brand ID from list_brands"`
	ModelID           int      `json:"model_id,omitempty" jsonschema:"model ID from list_models"`
	PriceFrom         int      `json:"price_from,omitempty" jsonschema:"minimum price in KM"`
	PriceTo           int      `json:"price_to,omitempty" jsonschema:"maximum price in KM"`
	CantonID          int      `json:"canton_id,omitempty" jsonschema:"canton ID from list_locations"`
	CityID            int      `json:"city_id,omitempty" jsonschema:"city ID from list_cities"`
	Attributes        string   `json:"attributes,omitempty" jsonschema:"validated attribute filters, semicolon-separated CODE:VALUE"`
	Attrs             []string `json:"attrs,omitempty" jsonschema:"validated attribute filters as separate CODE:VALUE strings"`
	State             string   `json:"state,omitempty" jsonschema:"item condition: 'new' or 'used'"`
	ListingType       string   `json:"listing_type,omitempty" jsonschema:"listing type: 'sell', 'buy' or 'rent'"`
	Fuel              string   `json:"fuel,omitempty" jsonschema:"fuel: benzin, dizel, plin, hibrid, elektro"`
	Transmission      string   `json:"transmission,omitempty" jsonschema:"manual or automatic"`
	MinYear           int      `json:"min_year,omitempty" jsonschema:"minimum year"`
	MaxYear           int      `json:"max_year,omitempty" jsonschema:"maximum year"`
	MinKM             int      `json:"min_km,omitempty" jsonschema:"minimum mileage"`
	MaxKM             int      `json:"max_km,omitempty" jsonschema:"maximum mileage"`
	MinRAMGB          int      `json:"min_ram_gb,omitempty" jsonschema:"minimum RAM in GB (derived from title/detail for tech listings)"`
	MaxRAMGB          int      `json:"max_ram_gb,omitempty" jsonschema:"maximum RAM in GB (derived from title/detail for tech listings)"`
	MinSSDGB          int      `json:"min_ssd_gb,omitempty" jsonschema:"minimum SSD capacity in GB (derived from title/detail for tech listings)"`
	CPU               string   `json:"cpu,omitempty" jsonschema:"CPU filter: vendor, tier, or model, e.g. 'i5', 'i7', 'ryzen5', 'ryzen7', 'm1'"`
	MinCPUGen         int      `json:"min_cpu_gen,omitempty" jsonschema:"minimum CPU generation (e.g. 10 for Intel >= 10th gen or Ryzen >= 4000)"`
	RAMType           string   `json:"ram_type,omitempty" jsonschema:"RAM type filter, e.g. 'ddr4', 'ddr5', 'lpddr5'"`
	HasPrice          bool     `json:"has_price,omitempty" jsonschema:"require explicit positive price"`
	StrictCity        bool     `json:"strict_city,omitempty" jsonschema:"exclude listings whose title or address names another city"`
	ExcludeNoise      bool     `json:"exclude_noise,omitempty" jsonschema:"exclude replicas, broken, wanted, or reserved listings"`
	ExcludeForeign    bool     `json:"exclude_foreign,omitempty" jsonschema:"exclude foreign-plate vehicles ('stranac')"`
	DedupeCrossSeller bool     `json:"dedupe_cross_seller,omitempty" jsonschema:"collapse cross-seller/agency duplicates"`
	IncludeSold       bool     `json:"include_sold,omitempty" jsonschema:"include sold/reserved listings"`
	MaxPages          int      `json:"max_pages,omitempty" jsonschema:"max result pages to scan per run (default 10, max 50)"`
	MinDiscount       float64  `json:"min_discount,omitempty" jsonschema:"optional deal benchmark threshold (%) to flag new/price-dropped listings beating market median"`
	Webhooks          []string `json:"webhooks,omitempty" jsonschema:"optional HTTPS webhook URL(s) for new/price_drop alerts (ntfy, Discord, Telegram, or JSON; private/local targets are rejected)"`
	WebhookFormat     string   `json:"webhook_format,omitempty" jsonschema:"optional webhook payload format: auto, json, ntfy, discord, or telegram"`
	Force             bool     `json:"force,omitempty" jsonschema:"overwrite an existing watch with the same name"`
}

type watchUpdateArgs struct {
	Name              string   `json:"name" jsonschema:"existing watch name to update in place (preserves seen listings, unseen events, and price history)"`
	Search            *string  `json:"search,omitempty" jsonschema:"optional CLI-style search flags replacing the existing query, e.g. '-c 18 --canton 3 --price-to 15000'"`
	Keyword           *string  `json:"keyword,omitempty" jsonschema:"updated search keyword (empty string clears keyword)"`
	CategoryID        *int     `json:"category_id,omitempty" jsonschema:"single category ID from list_categories (0 clears categories)"`
	CategoryIDs       []int    `json:"category_ids,omitempty" jsonschema:"replace category IDs list (empty array clears)"`
	BrandID           *int     `json:"brand_id,omitempty" jsonschema:"brand ID from list_brands (0 clears brand)"`
	ModelID           *int     `json:"model_id,omitempty" jsonschema:"model ID from list_models (0 clears model)"`
	PriceFrom         *int     `json:"price_from,omitempty" jsonschema:"minimum price in KM (0 clears)"`
	PriceTo           *int     `json:"price_to,omitempty" jsonschema:"maximum price in KM (0 clears)"`
	CantonID          *int     `json:"canton_id,omitempty" jsonschema:"canton ID from list_locations (0 clears)"`
	CityID            *int     `json:"city_id,omitempty" jsonschema:"city ID from list_cities (0 clears)"`
	Attributes        *string  `json:"attributes,omitempty" jsonschema:"validated attribute filters, semicolon-separated CODE:VALUE (empty string clears)"`
	Attrs             []string `json:"attrs,omitempty" jsonschema:"replace validated attribute filters as CODE:VALUE strings (empty array clears)"`
	State             *string  `json:"state,omitempty" jsonschema:"item condition: 'new' or 'used' (empty string clears)"`
	ListingType       *string  `json:"listing_type,omitempty" jsonschema:"listing type: 'sell', 'buy' or 'rent' (empty string clears)"`
	Fuel              *string  `json:"fuel,omitempty" jsonschema:"fuel: benzin, dizel, plin, hibrid, elektro (empty string clears)"`
	Transmission      *string  `json:"transmission,omitempty" jsonschema:"manual or automatic (empty string clears)"`
	MinYear           *int     `json:"min_year,omitempty" jsonschema:"minimum year (0 clears)"`
	MaxYear           *int     `json:"max_year,omitempty" jsonschema:"maximum year (0 clears)"`
	MinKM             *int     `json:"min_km,omitempty" jsonschema:"minimum mileage (0 clears)"`
	MaxKM             *int     `json:"max_km,omitempty" jsonschema:"maximum mileage (0 clears)"`
	MinRAMGB          *int     `json:"min_ram_gb,omitempty" jsonschema:"minimum RAM in GB (0 clears)"`
	MaxRAMGB          *int     `json:"max_ram_gb,omitempty" jsonschema:"maximum RAM in GB (0 clears)"`
	MinSSDGB          *int     `json:"min_ssd_gb,omitempty" jsonschema:"minimum SSD capacity in GB (0 clears)"`
	CPU               *string  `json:"cpu,omitempty" jsonschema:"CPU filter: vendor, tier, or model (empty string clears)"`
	MinCPUGen         *int     `json:"min_cpu_gen,omitempty" jsonschema:"minimum CPU generation (0 clears)"`
	RAMType           *string  `json:"ram_type,omitempty" jsonschema:"RAM type filter (empty string clears)"`
	HasPrice          *bool    `json:"has_price,omitempty" jsonschema:"require explicit positive price"`
	StrictCity        *bool    `json:"strict_city,omitempty" jsonschema:"exclude listings whose title or address names another city"`
	ExcludeNoise      *bool    `json:"exclude_noise,omitempty" jsonschema:"exclude replicas, broken, wanted, or reserved listings"`
	ExcludeForeign    *bool    `json:"exclude_foreign,omitempty" jsonschema:"exclude foreign-plate vehicles ('stranac')"`
	DedupeCrossSeller *bool    `json:"dedupe_cross_seller,omitempty" jsonschema:"collapse cross-seller/agency duplicates"`
	IncludeSold       *bool    `json:"include_sold,omitempty" jsonschema:"include sold/reserved listings"`
	MaxPages          *int     `json:"max_pages,omitempty" jsonschema:"max result pages to scan per run (default 10, max 50; 0 resets to default)"`
	MinDiscount       *float64 `json:"min_discount,omitempty" jsonschema:"deal benchmark threshold (%) to flag new/price-dropped listings beating market median (0 disables)"`
	Webhooks          []string `json:"webhooks,omitempty" jsonschema:"HTTPS webhook URL(s) for new/price_drop alerts (ntfy, Discord, Telegram, or JSON; empty array clears; private/local targets are rejected)"`
	WebhookFormat     *string  `json:"webhook_format,omitempty" jsonschema:"webhook payload format: auto, json, ntfy, discord, or telegram"`
}

type watchPruneArgs struct {
	OlderThan string `json:"older_than,omitempty" jsonschema:"delete history records older than this duration, e.g. '90d', '180d', or '720h' (default '180d')"`
	DryRun    bool   `json:"dry_run,omitempty" jsonschema:"preview how many records would be removed without modifying history files"`
}

type watchRunArgs struct {
	Name        string   `json:"name,omitempty" jsonschema:"saved watch name to run (omit when all=true)"`
	All         bool     `json:"all,omitempty" jsonschema:"evaluate all saved watches in one paced pass"`
	MinDiscount *float64 `json:"min_discount,omitempty" jsonschema:"optional deal benchmark threshold (%) override for this run"`
}

type watchRemoveArgs struct {
	Name string `json:"name" jsonschema:"saved watch name to remove"`
}

type watchRemoveOutput struct {
	SchemaVersion int    `json:"schema_version"`
	Removed       string `json:"removed"`
}

type watchHistoryArgs struct {
	Watch     string `json:"watch,omitempty" jsonschema:"saved watch name to query market median and volume trend"`
	ListingID int    `json:"listing_id,omitempty" jsonschema:"listing ID to query recorded price trajectory"`
	Since     string `json:"since,omitempty" jsonschema:"optional duration filter, e.g. '7d', '30d', or '24h'"`
}

func (a watchAddArgs) toWatchQuery() *domain.WatchQuery {
	catIDs := append([]int{}, a.CategoryIDs...)
	if a.CategoryID > 0 {
		found := false
		for _, id := range catIDs {
			if id == a.CategoryID {
				found = true
				break
			}
		}
		if !found {
			catIDs = append(catIDs, a.CategoryID)
		}
	}
	var brandIDs, modelIDs, cantonIDs, cityIDs []int
	if a.BrandID > 0 {
		brandIDs = []int{a.BrandID}
	}
	if a.ModelID > 0 {
		modelIDs = []int{a.ModelID}
	}
	if a.CantonID > 0 {
		cantonIDs = []int{a.CantonID}
	}
	if a.CityID > 0 {
		cityIDs = []int{a.CityID}
	}
	var priceFrom, priceTo, minYear, maxYear, minKM, maxKM *int
	if a.PriceFrom > 0 {
		v := a.PriceFrom
		priceFrom = &v
	}
	if a.PriceTo > 0 {
		v := a.PriceTo
		priceTo = &v
	}
	if a.MinYear > 0 {
		v := a.MinYear
		minYear = &v
	}
	if a.MaxYear > 0 {
		v := a.MaxYear
		maxYear = &v
	}
	if a.MinKM > 0 {
		v := a.MinKM
		minKM = &v
	}
	if a.MaxKM > 0 {
		v := a.MaxKM
		maxKM = &v
	}
	var minRAMGB, maxRAMGB, minSSDGB, minCPUGen *int
	if a.MinRAMGB > 0 {
		v := a.MinRAMGB
		minRAMGB = &v
	}
	if a.MaxRAMGB > 0 {
		v := a.MaxRAMGB
		maxRAMGB = &v
	}
	if a.MinSSDGB > 0 {
		v := a.MinSSDGB
		minSSDGB = &v
	}
	if a.MinCPUGen > 0 {
		v := a.MinCPUGen
		minCPUGen = &v
	}
	attrs := append([]string{}, a.Attrs...)
	if strings.TrimSpace(a.Attributes) != "" {
		attrs = append(attrs, a.Attributes)
	}
	q := domain.WatchQuery{
		Keyword:           strings.TrimSpace(a.Keyword),
		CategoryIDs:       catIDs,
		BrandIDs:          brandIDs,
		ModelIDs:          modelIDs,
		PriceFrom:         priceFrom,
		PriceTo:           priceTo,
		CantonIDs:         cantonIDs,
		CityIDs:           cityIDs,
		AttrSpecs:         attrs,
		State:             strings.TrimSpace(a.State),
		ListingType:       strings.TrimSpace(a.ListingType),
		Fuel:              strings.TrimSpace(a.Fuel),
		Transmission:      strings.TrimSpace(a.Transmission),
		MinYear:           minYear,
		MaxYear:           maxYear,
		MinKM:             minKM,
		MaxKM:             maxKM,
		MinRAMGB:          minRAMGB,
		MaxRAMGB:          maxRAMGB,
		MinSSDGB:          minSSDGB,
		CPU:               strings.TrimSpace(a.CPU),
		MinCPUGen:         minCPUGen,
		RAMType:           strings.TrimSpace(a.RAMType),
		HasPrice:          a.HasPrice,
		StrictCity:        a.StrictCity,
		ExcludeNoise:      a.ExcludeNoise,
		ExcludeForeign:    a.ExcludeForeign,
		DedupeCrossSeller: a.DedupeCrossSeller,
		IncludeSold:       a.IncludeSold,
		MaxPages:          a.MaxPages,
	}
	if !q.HasAny() {
		return nil
	}
	return &q
}

func (a watchUpdateArgs) hasQueryUpdate() bool {
	return a.Keyword != nil ||
		a.CategoryID != nil ||
		a.CategoryIDs != nil ||
		a.BrandID != nil ||
		a.ModelID != nil ||
		a.PriceFrom != nil ||
		a.PriceTo != nil ||
		a.CantonID != nil ||
		a.CityID != nil ||
		a.Attributes != nil ||
		a.Attrs != nil ||
		a.State != nil ||
		a.ListingType != nil ||
		a.Fuel != nil ||
		a.Transmission != nil ||
		a.MinYear != nil ||
		a.MaxYear != nil ||
		a.MinKM != nil ||
		a.MaxKM != nil ||
		a.MinRAMGB != nil ||
		a.MaxRAMGB != nil ||
		a.MinSSDGB != nil ||
		a.CPU != nil ||
		a.MinCPUGen != nil ||
		a.RAMType != nil ||
		a.HasPrice != nil ||
		a.StrictCity != nil ||
		a.ExcludeNoise != nil ||
		a.ExcludeForeign != nil ||
		a.DedupeCrossSeller != nil ||
		a.IncludeSold != nil ||
		a.MaxPages != nil
}

func (a watchUpdateArgs) hasAnyUpdate() bool {
	return a.Search != nil ||
		a.hasQueryUpdate() ||
		a.MinDiscount != nil ||
		a.Webhooks != nil ||
		a.WebhookFormat != nil
}

func setOptionalPosInt(dst **int, src *int) {
	if src == nil {
		return
	}
	if *src > 0 {
		v := *src
		*dst = &v
	} else {
		*dst = nil
	}
}

func setOptionalSingleIDSlice(dst *[]int, src *int) {
	if src == nil {
		return
	}
	if *src > 0 {
		*dst = []int{*src}
	} else {
		*dst = nil
	}
}

func (a watchUpdateArgs) applyToQuery(q *domain.WatchQuery) {
	if a.Keyword != nil {
		q.Keyword = strings.TrimSpace(*a.Keyword)
	}
	if a.CategoryIDs != nil {
		catIDs := append([]int(nil), a.CategoryIDs...)
		if a.CategoryID != nil && *a.CategoryID > 0 {
			found := false
			for _, id := range catIDs {
				if id == *a.CategoryID {
					found = true
					break
				}
			}
			if !found {
				catIDs = append(catIDs, *a.CategoryID)
			}
		}
		q.CategoryIDs = catIDs
	} else if a.CategoryID != nil {
		setOptionalSingleIDSlice(&q.CategoryIDs, a.CategoryID)
	}
	setOptionalSingleIDSlice(&q.BrandIDs, a.BrandID)
	setOptionalSingleIDSlice(&q.ModelIDs, a.ModelID)
	setOptionalSingleIDSlice(&q.CantonIDs, a.CantonID)
	setOptionalSingleIDSlice(&q.CityIDs, a.CityID)

	setOptionalPosInt(&q.PriceFrom, a.PriceFrom)
	setOptionalPosInt(&q.PriceTo, a.PriceTo)
	setOptionalPosInt(&q.MinYear, a.MinYear)
	setOptionalPosInt(&q.MaxYear, a.MaxYear)
	setOptionalPosInt(&q.MinKM, a.MinKM)
	setOptionalPosInt(&q.MaxKM, a.MaxKM)
	setOptionalPosInt(&q.MinRAMGB, a.MinRAMGB)
	setOptionalPosInt(&q.MaxRAMGB, a.MaxRAMGB)
	setOptionalPosInt(&q.MinSSDGB, a.MinSSDGB)
	setOptionalPosInt(&q.MinCPUGen, a.MinCPUGen)

	if a.Attrs != nil {
		attrs := append([]string(nil), a.Attrs...)
		if a.Attributes != nil && strings.TrimSpace(*a.Attributes) != "" {
			attrs = append(attrs, strings.TrimSpace(*a.Attributes))
		}
		q.AttrSpecs = attrs
	} else if a.Attributes != nil {
		if s := strings.TrimSpace(*a.Attributes); s != "" {
			q.AttrSpecs = []string{s}
		} else {
			q.AttrSpecs = nil
		}
	}

	if a.State != nil {
		q.State = strings.TrimSpace(*a.State)
	}
	if a.ListingType != nil {
		q.ListingType = strings.TrimSpace(*a.ListingType)
	}
	if a.Fuel != nil {
		q.Fuel = strings.TrimSpace(*a.Fuel)
	}
	if a.Transmission != nil {
		q.Transmission = strings.TrimSpace(*a.Transmission)
	}
	if a.CPU != nil {
		q.CPU = strings.TrimSpace(*a.CPU)
	}
	if a.RAMType != nil {
		q.RAMType = strings.TrimSpace(*a.RAMType)
	}
	if a.HasPrice != nil {
		q.HasPrice = *a.HasPrice
	}
	if a.StrictCity != nil {
		q.StrictCity = *a.StrictCity
	}
	if a.ExcludeNoise != nil {
		q.ExcludeNoise = *a.ExcludeNoise
	}
	if a.ExcludeForeign != nil {
		q.ExcludeForeign = *a.ExcludeForeign
	}
	if a.DedupeCrossSeller != nil {
		q.DedupeCrossSeller = *a.DedupeCrossSeller
	}
	if a.IncludeSold != nil {
		q.IncludeSold = *a.IncludeSold
	}
	if a.MaxPages != nil {
		q.MaxPages = *a.MaxPages
	}
}

var watchAlertHTTPClient = service.NewSafeWebhookHTTPClient()

func dispatchConfiguredWatchWebhooks(ctx context.Context, store *service.WatchStore, watchName string, events []domain.WatchEvent) {
	if store == nil || len(events) == 0 {
		return
	}
	entry, err := store.Get(watchName)
	if err != nil || len(entry.Webhooks) == 0 {
		return
	}
	validURLs, err := service.ValidateWebhookURLs(entry.Webhooks)
	if err != nil || len(validURLs) == 0 {
		return
	}
	_ = service.DispatchWatchAlerts(ctx, watchName, events, service.AlertSinkConfig{
		Webhooks:      validURLs,
		WebhookFormat: entry.WebhookFormat,
		HTTPClient:    watchAlertHTTPClient,
	})
}

func watchOwnerForContext(ctx context.Context, extra *mcpsdk.RequestExtra) string {
	uid := ""
	if ti := tokenInfoFromExtra(ctx, extra); ti != nil && strings.TrimSpace(ti.UserID) != "" {
		uid = strings.TrimSpace(ti.UserID)
	}
	if uid == "" {
		if reqAuth, ok := port.RequestAuthFromContext(ctx); ok && reqAuth.Strict {
			uid = strings.TrimSpace(reqAuth.UserID)
		}
	}
	if uid == "" {
		return ownerUserID
	}
	return uid
}

func watchStoreForContext(ctx context.Context, extra *mcpsdk.RequestExtra) (*service.WatchStore, error) {
	uid := watchOwnerForContext(ctx, extra)
	if uid != ownerUserID {
		path, err := userWatchPath(uid)
		if err != nil {
			return nil, err
		}
		return service.NewWatchStore(path), nil
	}
	return service.DefaultWatchStore()
}

func watchStoreForRequest(ctx context.Context, req *mcpsdk.CallToolRequest) (*service.WatchStore, error) {
	var extra *mcpsdk.RequestExtra
	if req != nil {
		extra = req.Extra
	}
	return watchStoreForContext(ctx, extra)
}

func watchHistoryStoreForRequest(ctx context.Context, req *mcpsdk.CallToolRequest) (*service.WatchHistoryStore, error) {
	store, err := watchStoreForRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	return store.HistoryStore(), nil
}

func registerWatchTools(server *mcpsdk.Server, gateway port.PikGateway, subs *watchSubscriptionHub) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "watch_list",
		Title:       "List saved watches",
		Description: "List saved PIK search watches with listing counts, last run timestamps, deal thresholds, and unseen event counts. Pass name to also inspect unseen matches/price drops.",
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           "List saved watches",
			ReadOnlyHint:    true,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in watchListArgs) (*mcpsdk.CallToolResult, watchListOutput, error) {
		store, err := watchStoreForRequest(ctx, req)
		if err != nil {
			return nil, watchListOutput{}, formatToolError(err)
		}
		if name := strings.TrimSpace(in.Name); name != "" {
			entry, err := store.Get(name)
			if err != nil {
				return nil, watchListOutput{}, formatToolError(err)
			}
			return nil, watchListOutput{
				SchemaVersion: domain.SchemaVersion,
				Watches:       []domain.WatchInfo{entry.ToInfo()},
				UnseenEvents:  entry.UnseenEvents,
			}, nil
		}
		list, err := store.List()
		if err != nil {
			return nil, watchListOutput{}, formatToolError(err)
		}
		return nil, watchListOutput{
			SchemaVersion: domain.SchemaVersion,
			Watches:       list,
		}, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "watch_add",
		Title:       "Save a search watch",
		Description: "Save a named PIK search watch to track new listings, price changes, and removed ads over time. Accepts structured filters (keyword, category_id, price_to, fuel, etc.) or CLI-style search flags, plus optional min_discount (%) and HTTPS webhooks for alerts.",
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           "Save a search watch",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  false,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in watchAddArgs) (*mcpsdk.CallToolResult, domain.WatchInfo, error) {
		store, err := watchStoreForRequest(ctx, req)
		if err != nil {
			return nil, domain.WatchInfo{}, formatToolError(err)
		}
		var webhooks []string
		if len(in.Webhooks) > 0 {
			webhooks, err = service.ValidateWebhookURLs(in.Webhooks)
			if err != nil {
				return nil, domain.WatchInfo{}, formatToolError(err)
			}
		}
		webhookFormat, err := service.ValidateWebhookFormat(in.WebhookFormat)
		if err != nil {
			return nil, domain.WatchInfo{}, formatToolError(err)
		}
		q := in.toWatchQuery()
		searchStr := strings.TrimSpace(in.Search)
		if searchStr != "" && q == nil {
			parsed, err := service.ParseWatchSearchString(ctx, gateway, searchStr)
			if err != nil {
				return nil, domain.WatchInfo{}, formatToolError(fmt.Errorf("invalid search: %w", err))
			}
			if in.MaxPages > 0 {
				parsed.MaxPages = in.MaxPages
			}
			q = &parsed
		}
		entry, err := store.Add(service.WatchAddOptions{
			Name:          in.Name,
			Search:        searchStr,
			Query:         q,
			MinDiscount:   in.MinDiscount,
			Webhooks:      webhooks,
			WebhookFormat: webhookFormat,
			Force:         in.Force,
		})
		if err != nil {
			return nil, domain.WatchInfo{}, formatToolError(err)
		}
		return nil, entry.ToInfo(), nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "watch_update",
		Title:       "Update a saved watch",
		Description: "Update an existing saved watch's filters, max_pages, min_discount, or HTTPS webhook alerts in place while preserving its seen listing snapshots, unseen events, and price history.",
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           "Update a saved watch",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in watchUpdateArgs) (*mcpsdk.CallToolResult, domain.WatchInfo, error) {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return nil, domain.WatchInfo{}, fmt.Errorf("name is required")
		}
		if !in.hasAnyUpdate() {
			return nil, domain.WatchInfo{}, fmt.Errorf("at least one field to update is required")
		}
		store, err := watchStoreForRequest(ctx, req)
		if err != nil {
			return nil, domain.WatchInfo{}, formatToolError(err)
		}
		existing, err := store.Get(name)
		if err != nil {
			return nil, domain.WatchInfo{}, formatToolError(err)
		}

		opts := service.WatchUpdateOptions{
			Name:        name,
			MinDiscount: in.MinDiscount,
		}
		if in.Webhooks != nil {
			validated, err := service.ValidateWebhookURLs(in.Webhooks)
			if err != nil {
				return nil, domain.WatchInfo{}, formatToolError(err)
			}
			opts.Webhooks = &validated
		}
		if in.WebhookFormat != nil {
			nf, err := service.ValidateWebhookFormat(*in.WebhookFormat)
			if err != nil {
				return nil, domain.WatchInfo{}, formatToolError(err)
			}
			opts.WebhookFormat = &nf
		}

		if in.Search != nil {
			searchStr := strings.TrimSpace(*in.Search)
			if searchStr == "" {
				return nil, domain.WatchInfo{}, fmt.Errorf("search cannot be empty")
			}
			parsed, err := service.ParseWatchSearchString(ctx, gateway, searchStr)
			if err != nil {
				return nil, domain.WatchInfo{}, formatToolError(fmt.Errorf("invalid search: %w", err))
			}
			if in.hasQueryUpdate() {
				in.applyToQuery(&parsed)
				display := parsed.DisplayString()
				opts.Search = &display
			} else {
				opts.Search = &searchStr
			}
			opts.Query = &parsed
		} else if in.hasQueryUpdate() {
			var q domain.WatchQuery
			if existing.Query != nil {
				q = *existing.Query
			} else if strings.TrimSpace(existing.Search) != "" {
				parsed, err := service.ParseWatchSearchString(ctx, gateway, existing.Search)
				if err != nil {
					return nil, domain.WatchInfo{}, formatToolError(fmt.Errorf("cannot parse existing watch search: %w", err))
				}
				q = parsed
			}
			in.applyToQuery(&q)
			opts.Query = &q
		}

		updated, err := store.Update(opts)
		if err != nil {
			return nil, domain.WatchInfo{}, formatToolError(err)
		}
		return nil, updated.ToInfo(), nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "watch_run",
		Title:       "Run saved watch(es)",
		Description: "Run one saved watch by name or all saved watches (all=true) against PIK, diff against the previous snapshot, optionally flag deals beating the market median by min_discount %, and persist the updated state.",
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           "Run saved watch(es)",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  false,
			OpenWorldHint:   boolPtr(true),
		},
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in watchRunArgs) (*mcpsdk.CallToolResult, any, error) {
		name := strings.TrimSpace(in.Name)
		if !in.All && name == "" {
			return nil, nil, fmt.Errorf("name is required (or pass all=true to run all saved watches)")
		}
		if in.All && name != "" {
			return nil, nil, fmt.Errorf("cannot specify both name and all=true")
		}
		store, err := watchStoreForRequest(ctx, req)
		if err != nil {
			return nil, nil, formatToolError(err)
		}
		pr := newProgressReporter(req)
		opts := service.WatchRunOptions{
			MinDiscount: in.MinDiscount,
		}
		var extra *mcpsdk.RequestExtra
		if req != nil {
			extra = req.Extra
		}
		owner := watchOwnerForContext(ctx, extra)
		if in.All {
			if pr.Enabled() {
				opts.OnProgress = func(done, total int, watchName string) {
					pr.Report(ctx, float64(done), float64(total), fmt.Sprintf("evaluated watch %d/%d: %s", done, total, watchName))
				}
			}
			res, err := service.RunAllWatches(ctx, gateway, store, opts)
			if err != nil {
				return nil, nil, formatToolError(err)
			}
			for _, w := range res.Watches {
				if len(w.Events) > 0 {
					dispatchConfiguredWatchWebhooks(ctx, store, w.Watch, w.Events)
				}
			}
			if subs != nil {
				updated := make([]string, 0, len(res.Watches))
				for _, w := range res.Watches {
					if w.NewCount > 0 || w.PriceChanged > 0 {
						updated = append(updated, w.Watch)
					}
				}
				if len(updated) > 0 {
					subs.NotifyWatchUpdated(ctx, owner, updated...)
				}
			}
			return nil, res, nil
		}
		res, err := service.RunWatch(ctx, gateway, store, name, opts)
		if err != nil {
			return nil, nil, formatToolError(err)
		}
		if len(res.Events) > 0 {
			dispatchConfiguredWatchWebhooks(ctx, store, res.Watch, res.Events)
		}
		if subs != nil && (res.NewCount > 0 || res.PriceChanged > 0) {
			subs.NotifyWatchUpdated(ctx, owner, res.Watch)
		}
		return nil, res, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "watch_remove",
		Title:       "Remove a saved watch",
		Description: "Permanently remove a saved watch and its snapshot history by name.",
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           "Remove a saved watch",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in watchRemoveArgs) (*mcpsdk.CallToolResult, watchRemoveOutput, error) {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return nil, watchRemoveOutput{}, fmt.Errorf("name is required")
		}
		store, err := watchStoreForRequest(ctx, req)
		if err != nil {
			return nil, watchRemoveOutput{}, formatToolError(err)
		}
		if err := store.Remove(name); err != nil {
			return nil, watchRemoveOutput{}, formatToolError(err)
		}
		return nil, watchRemoveOutput{
			SchemaVersion: domain.SchemaVersion,
			Removed:       name,
		}, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "watch_history",
		Title:       "Query watch price history",
		Description: "Inspect locally recorded price history from past watch runs. Pass listing_id for a single listing's price trajectory (first_seen, price_changed, removed, reappeared) or watch for a saved watch's market median/min/max trend and sparkline. Optional since duration (e.g. '30d', '7d').",
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           "Query watch price history",
			ReadOnlyHint:    true,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in watchHistoryArgs) (*mcpsdk.CallToolResult, any, error) {
		watchName := strings.TrimSpace(in.Watch)
		if watchName == "" && in.ListingID <= 0 {
			return nil, nil, fmt.Errorf("either watch or listing_id is required")
		}
		if watchName != "" && in.ListingID > 0 {
			return nil, nil, fmt.Errorf("specify either watch or listing_id, not both")
		}

		var since *time.Time
		if s := strings.TrimSpace(in.Since); s != "" {
			dur, err := domain.ParseAgeDuration(s)
			if err != nil || dur <= 0 {
				return nil, nil, fmt.Errorf("invalid since duration %q (expected e.g. '7d', '30d', '24h')", in.Since)
			}
			t := time.Now().UTC().Add(-dur)
			since = &t
		}

		histStore, err := watchHistoryStoreForRequest(ctx, req)
		if err != nil {
			return nil, nil, formatToolError(err)
		}

		if in.ListingID > 0 {
			res, err := histStore.QueryListing(in.ListingID, since)
			if err != nil {
				return nil, nil, formatToolError(err)
			}
			return nil, res, nil
		}
		res, err := histStore.QueryMarket(watchName, since)
		if err != nil {
			return nil, nil, formatToolError(err)
		}
		return nil, res, nil
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "watch_prune",
		Title:       "Prune watch price history",
		Description: "Compact locally recorded watch price history logs (listings.jsonl and markets.jsonl) by removing entries older than older_than (default '180d', e.g. '90d', '720h'). Set dry_run=true to preview counts without modifying disk.",
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           "Prune watch price history",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in watchPruneArgs) (*mcpsdk.CallToolResult, domain.WatchHistoryPruneResult, error) {
		olderStr := strings.TrimSpace(in.OlderThan)
		if olderStr == "" {
			olderStr = "180d"
		}
		dur, err := domain.ParseAgeDuration(olderStr)
		if err != nil || dur <= 0 {
			return nil, domain.WatchHistoryPruneResult{}, fmt.Errorf("invalid older_than duration %q (expected e.g. '90d', '180d', '720h')", in.OlderThan)
		}
		histStore, err := watchHistoryStoreForRequest(ctx, req)
		if err != nil {
			return nil, domain.WatchHistoryPruneResult{}, formatToolError(err)
		}
		var res domain.WatchHistoryPruneResult
		if in.DryRun {
			res, err = histStore.PruneDryRun(dur, time.Now().UTC())
		} else {
			res, err = histStore.Prune(dur, time.Now().UTC())
		}
		if err != nil {
			return nil, domain.WatchHistoryPruneResult{}, formatToolError(err)
		}
		return nil, res, nil
	})
}
