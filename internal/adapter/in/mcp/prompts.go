package mcp

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var validAuditStates = map[string]bool{
	"active":   true,
	"finished": true,
	"inactive": true,
	"expired":  true,
	"hidden":   true,
}

func registerPrompts(server *mcpsdk.Server) {
	server.AddPrompt(&mcpsdk.Prompt{
		Name:  "hunt_deals",
		Title: "Hunt PIK deals",
		Description: "Guided deal-hunting workflow: resolve category and location IDs, run find_deals, " +
			"verify top candidates with get_listings_batch, and compare finalists with compare_listings.",
		Arguments: []*mcpsdk.PromptArgument{
			{
				Name:        "category",
				Title:       "Category",
				Description: "Category name or search subject (e.g. 'Automobili', 'Laptopi', 'Stanovi').",
				Required:    true,
			},
			{
				Name:        "location",
				Title:       "Location",
				Description: "Optional city or canton name (e.g. 'Sarajevo', 'Tuzla', 'Banja Luka').",
				Required:    false,
			},
			{
				Name:        "budget_km",
				Title:       "Budget (KM)",
				Description: "Optional maximum budget in KM (positive integer, e.g. '15000').",
				Required:    false,
			},
			{
				Name:        "notes",
				Title:       "Extra requirements",
				Description: "Optional extra constraints (fuel, year, specs, seller type, exclusions, etc.).",
				Required:    false,
			},
		},
	}, handleHuntDealsPrompt)

	server.AddPrompt(&mcpsdk.Prompt{
		Name:  "audit_my_listings",
		Title: "Audit my PIK listings",
		Description: "Audit your authenticated PIK seller account using get_account_overview, list_my_listings, " +
			"and suggest_listing_price to flag stale or overpriced ads.",
		Arguments: []*mcpsdk.PromptArgument{
			{
				Name:        "state",
				Title:       "Listing state",
				Description: "Listing state to audit: 'active' (default), 'finished', 'inactive', 'expired', or 'hidden'.",
				Required:    false,
			},
		},
	}, handleAuditMyListingsPrompt)

	server.AddPrompt(&mcpsdk.Prompt{
		Name:  "draft_new_listing",
		Title: "Draft and validate a new PIK listing",
		Description: "Prepare a new PIK listing safely: suggest the category, inspect required attributes, " +
			"benchmark asking price, and validate the draft with validate_listing_draft before any write.",
		Arguments: []*mcpsdk.PromptArgument{
			{
				Name:        "item_description",
				Title:       "Item description",
				Description: "Description of the item to sell (title, brand/model, condition, key specs).",
				Required:    true,
			},
			{
				Name:        "location",
				Title:       "Location",
				Description: "Optional city or canton where the item is located (e.g. 'Sarajevo').",
				Required:    false,
			},
		},
	}, handleDraftNewListingPrompt)

	server.AddPrompt(&mcpsdk.Prompt{
		Name:  "setup_price_watch",
		Title: "Set up a PIK price watch",
		Description: "Create a saved PIK price watch: resolve taxonomy and location IDs, validate filters, " +
			"save the watch via watch_add, and run an initial baseline pass with watch_run.",
		Arguments: []*mcpsdk.PromptArgument{
			{
				Name:        "query_description",
				Title:       "Search criteria",
				Description: "Natural-language description of what to monitor (item, category, location, budget, specs).",
				Required:    true,
			},
			{
				Name:        "min_discount",
				Title:       "Minimum discount (%)",
				Description: "Optional minimum discount percentage below market median (e.g. '15').",
				Required:    false,
			},
		},
	}, handleSetupPriceWatchPrompt)
}

func promptArg(req *mcpsdk.GetPromptRequest, key string) string {
	if req == nil || req.Params == nil || req.Params.Arguments == nil {
		return ""
	}
	return strings.TrimSpace(req.Params.Arguments[key])
}

func handleHuntDealsPrompt(_ context.Context, req *mcpsdk.GetPromptRequest) (*mcpsdk.GetPromptResult, error) {
	category := promptArg(req, "category")
	if category == "" {
		return nil, fmt.Errorf("hunt_deals: required argument %q is missing", "category")
	}
	location := promptArg(req, "location")
	budgetRaw := promptArg(req, "budget_km")
	notes := promptArg(req, "notes")

	var budgetKM int
	if budgetRaw != "" {
		v, err := strconv.Atoi(budgetRaw)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("hunt_deals: argument %q must be a positive integer in KM, got %q", "budget_km", budgetRaw)
		}
		budgetKM = v
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Find the best live deals on PIK.ba for category/topic: %q.\n", category)
	if location != "" {
		fmt.Fprintf(&b, "- Location: %s\n", location)
	}
	if budgetKM > 0 {
		fmt.Fprintf(&b, "- Maximum budget: %d KM\n", budgetKM)
	}
	if notes != "" {
		fmt.Fprintf(&b, "- Additional requirements: %s\n", notes)
	}

	b.WriteString("\nFollow this step-by-step workflow:\n")
	b.WriteString("1. **Resolve taxonomy & location IDs:** Use `find_category` or `suggest_category` (or `list_categories` if needed) to find the exact `category_id`. ")
	if location != "" {
		b.WriteString("Resolve the location to `city_id` or `canton_id` using `list_cities` / `list_locations`. ")
	} else {
		b.WriteString("If a location is mentioned later, resolve it via `list_cities` or `list_locations`. ")
	}
	b.WriteString("If the requirements mention specific specs, brands, or models, look up valid filter codes with `list_attributes`, `list_brands`, and `list_models`.\n")

	b.WriteString("2. **Run deal benchmarking:** Call `find_deals` with the resolved `category_id`")
	if location != "" {
		b.WriteString(", location ID")
	}
	if budgetKM > 0 {
		fmt.Fprintf(&b, ", `price_to: %d`", budgetKM)
	}
	b.WriteString(", and appropriate noise/price filters (`has_price: true`, `exclude_noise: true`). If `find_deals` returns too few matches, inspect broader live inventory with `search_listings`.\n")

	b.WriteString("3. **Verify shortlisted listings live:** Take the top candidate IDs (up to 10) and call `get_listings_batch` (or `get_listing` for individual deep checks) to confirm authoritative price, `verified_active` status, `created_at`, and description details for hidden caveats.\n")
	b.WriteString("4. **Compare finalists:** Call `compare_listings` on the verified finalists (2-10 ads) and present a concise ranked summary showing price vs. market median, key pros/cons, and direct OLX.ba links.")

	return &mcpsdk.GetPromptResult{
		Description: "Guided PIK deal-hunting workflow",
		Messages: []*mcpsdk.PromptMessage{
			{
				Role:    "user",
				Content: &mcpsdk.TextContent{Text: b.String()},
			},
		},
	}, nil
}

func handleAuditMyListingsPrompt(_ context.Context, req *mcpsdk.GetPromptRequest) (*mcpsdk.GetPromptResult, error) {
	state := strings.ToLower(promptArg(req, "state"))
	if state == "" {
		state = "active"
	}
	if !validAuditStates[state] {
		return nil, fmt.Errorf("audit_my_listings: invalid state %q (expected one of: active, finished, inactive, expired, hidden)", state)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Audit my PIK.ba seller account and %q listings to identify stale, overpriced, or underperforming ads.\n\n", state)
	b.WriteString("Follow this step-by-step workflow:\n")
	b.WriteString("1. **Inspect account & quotas:** Call `get_account_overview` (and `get_listing_limits` / `get_refresh_limits` if more quota detail is needed) to review account status, credit balance, and remaining listing/refresh quotas.\n")
	fmt.Fprintf(&b, "2. **Fetch my listings:** Call `list_my_listings` with `state: %q` to retrieve the listings in scope.\n", state)
	b.WriteString("3. **Benchmark asking prices:** For the retrieved listings (prioritizing older or higher-priced items if there are many), call `suggest_listing_price` with each listing's `id_or_url` (and optionally `find_similar` for closer peer checks) to compare current asking prices against live p25/median/p75 market peers.\n")
	b.WriteString("4. **Produce an actionable audit report:** Flag stale listings that should be refreshed, overpriced listings above market median/p75, and potentially underpriced listings. Summarize recommended price or lifecycle actions clearly and do not execute any write mutations unless I explicitly confirm.")

	return &mcpsdk.GetPromptResult{
		Description: "Guided PIK seller listing audit",
		Messages: []*mcpsdk.PromptMessage{
			{
				Role:    "user",
				Content: &mcpsdk.TextContent{Text: b.String()},
			},
		},
	}, nil
}

func handleDraftNewListingPrompt(_ context.Context, req *mcpsdk.GetPromptRequest) (*mcpsdk.GetPromptResult, error) {
	itemDescription := promptArg(req, "item_description")
	if itemDescription == "" {
		return nil, fmt.Errorf("draft_new_listing: required argument %q is missing", "item_description")
	}
	location := promptArg(req, "location")

	var b strings.Builder
	fmt.Fprintf(&b, "Help me prepare and validate a new PIK.ba listing draft for the following item:\n%s\n", itemDescription)
	if location != "" {
		fmt.Fprintf(&b, "- Location: %s\n", location)
	}

	b.WriteString("\nFollow this step-by-step workflow (read-only until I explicitly approve any write):\n")
	b.WriteString("1. **Choose category & inspect rules:** Call `suggest_category` (and `find_category` if needed) based on the item description, then call `get_category` on the best `category_id` to check posting rules, condition requirements, and whether the category is paid.\n")
	b.WriteString("2. **Discover attributes, brand/model & location:** Call `list_attributes` for the selected `category_id` to identify required and useful optional attributes. Look up `brand_id` / `model_id` via `list_brands` and `list_models` when applicable")
	if location != "" {
		b.WriteString(", and resolve the location via `list_cities` (or `list_locations`) to get `city_id`.\n")
	} else {
		b.WriteString(", and ask me for a city if needed before resolving `city_id` via `list_cities`.\n")
	}
	b.WriteString("3. **Benchmark asking price:** Call `suggest_listing_price` with the proposed title, `category_id`, condition (`state`), and key attributes (plus `city_id`/`canton_id` if resolved) to estimate competitive and fast-sale asking prices.\n")
	b.WriteString("4. **Validate the draft:** Build a complete draft payload (title, description, `category_id`, `price`, `state`, `city_id`, and attributes) and run `validate_listing_draft` to check for missing required fields or invalid attribute values.\n")
	b.WriteString("5. **Present for review:** Show the validated draft, suggested price range, and any warnings or missing details so I can review and explicitly approve before any write operation.")

	return &mcpsdk.GetPromptResult{
		Description: "Guided PIK listing drafting and pre-flight validation",
		Messages: []*mcpsdk.PromptMessage{
			{
				Role:    "user",
				Content: &mcpsdk.TextContent{Text: b.String()},
			},
		},
	}, nil
}

func handleSetupPriceWatchPrompt(_ context.Context, req *mcpsdk.GetPromptRequest) (*mcpsdk.GetPromptResult, error) {
	queryDescription := promptArg(req, "query_description")
	if queryDescription == "" {
		return nil, fmt.Errorf("setup_price_watch: required argument %q is missing", "query_description")
	}
	minDiscountRaw := strings.TrimSuffix(promptArg(req, "min_discount"), "%")
	minDiscountRaw = strings.TrimSpace(minDiscountRaw)

	var minDiscount float64
	if minDiscountRaw != "" {
		v, err := strconv.ParseFloat(minDiscountRaw, 64)
		if err != nil || v <= 0 || v > 100 {
			return nil, fmt.Errorf("setup_price_watch: argument %q must be a number between 0 and 100, got %q", "min_discount", promptArg(req, "min_discount"))
		}
		minDiscount = v
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Set up a saved PIK.ba price watch for the following criteria:\n%s\n", queryDescription)
	if minDiscount > 0 {
		fmt.Fprintf(&b, "- Minimum discount threshold: %g%% below market median\n", minDiscount)
	}

	b.WriteString("\nFollow this step-by-step workflow:\n")
	b.WriteString("1. **Resolve taxonomy & location IDs:** Use `find_category` or `suggest_category` to resolve `category_id`, `list_cities` / `list_locations` for `city_id` / `canton_id`, `list_brands` / `list_models` if brand/model is mentioned, and `list_attributes` for any structured `CODE:VALUE` filters.\n")
	b.WriteString("2. **Validate the filter set:** Run a test `search_listings` query with the resolved filters to confirm the results are relevant and neither empty nor overly noisy. Also check `watch_list` to pick a unique, descriptive watch slug name.\n")
	if minDiscount > 0 {
		fmt.Fprintf(&b, "3. **Create the watch:** Call `watch_add` with the validated filters and `min_discount: %g`.\n", minDiscount)
	} else {
		b.WriteString("3. **Create the watch:** Call `watch_add` with the validated filters.\n")
	}
	b.WriteString("4. **Run an initial baseline pass:** Call `watch_run` for the newly created watch to record the baseline snapshot and report current matches (and any immediate deals). Note that future price changes can be tracked with `watch_history`.")

	return &mcpsdk.GetPromptResult{
		Description: "Guided PIK price watch setup and baseline run",
		Messages: []*mcpsdk.PromptMessage{
			{
				Role:    "user",
				Content: &mcpsdk.TextContent{Text: b.String()},
			},
		},
	}, nil
}
