package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type batchStubGateway struct {
	stubGateway
	lastQuery domain.SearchQuery
	listings  map[int]domain.ListingDetail
	errs      map[int]error
	countries []domain.Country
	cities    map[int][]domain.City
	cats      []domain.Category
}

func (b *batchStubGateway) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	b.lastQuery = q
	return b.result, nil
}

func (b *batchStubGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	if err, ok := b.errs[id]; ok {
		return domain.ListingDetail{}, err
	}
	if d, ok := b.listings[id]; ok {
		return d, nil
	}
	return domain.ListingDetail{}, port.ErrNotFound
}

func (b *batchStubGateway) Locations(context.Context) ([]domain.Country, error) {
	return b.countries, nil
}

func (b *batchStubGateway) Cities(_ context.Context, cantonID int) ([]domain.City, error) {
	return b.cities[cantonID], nil
}

func (b *batchStubGateway) Categories(context.Context) ([]domain.Category, error) {
	return b.cats, nil
}

func connectTestServer(t *testing.T, gw port.PikGateway) (*mcpsdk.ClientSession, func()) {
	t.Helper()
	ctx := context.Background()
	server := NewServer(gw)
	t1, t2 := mcpsdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "batch-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		ss.Close()
		t.Fatalf("client connect: %v", err)
	}
	return cs, func() {
		cs.Close()
		ss.Close()
	}
}

func TestGetListingAcceptsSluggedURLAndIncludeImagesFlag(t *testing.T) {
	gw := &batchStubGateway{
		listings: map[int]domain.ListingDetail{
			79571154: {
				ID:     79571154,
				Title:  "Laptop Lenovo i5-1235U 12gen 14 256ssd",
				Price:  500,
				Status: "active",
				Available: true,
				Images: []string{"https://olx.ba/img/1.jpg", "https://olx.ba/img/2.jpg"},
				Additional: domain.Additional{
					Description: "<p>Lenovo ThinkPad L14 Gen 3</p><p>==================</p><p>8GB DDR4, 256GB SSD</p>",
				},
			},
		},
	}
	cs, cleanup := connectTestServer(t, gw)
	defer cleanup()

	ctx := context.Background()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "get_listing",
		Arguments: map[string]any{
			"id_or_url":      "https://olx.ba/artikal/laptop-lenovo-i5-1235u-12gen-14-256ssd-79571154",
			"include_images": false,
		},
	})
	if err != nil {
		t.Fatalf("CallTool get_listing: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected tool error: %s", assertToolText(t, res))
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if gotID, _ := doc["id"].(float64); int(gotID) != 79571154 {
		t.Fatalf("id = %v, want 79571154", doc["id"])
	}
	if _, hasImages := doc["images"]; hasImages {
		t.Fatalf("expected images omitted when include_images=false, got %v", doc["images"])
	}
	desc, _ := doc["description"].(string)
	if !strings.Contains(desc, "ThinkPad L14 Gen 3") || strings.Contains(desc, "====") {
		t.Fatalf("unexpected cleaned description: %q", desc)
	}

	// Invalid URL returns structured [INVALID_ID_OR_URL] error.
	errRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "get_listing",
		Arguments: map[string]any{"id_or_url": "https://example.com/nope"},
	})
	if err != nil {
		t.Fatalf("CallTool invalid url: %v", err)
	}
	if !errRes.IsError || !strings.Contains(assertToolText(t, errRes), "INVALID_ID_OR_URL") {
		t.Fatalf("expected INVALID_ID_OR_URL error, got isError=%v text=%s", errRes.IsError, assertToolText(t, errRes))
	}
}

func TestGetListingsBatchPartialSuccessAndOrder(t *testing.T) {
	gw := &batchStubGateway{
		listings: map[int]domain.ListingDetail{
			79571154: {
				ID:        79571154,
				Title:     "ThinkPad L14 Gen 3",
				Price:     500,
				Status:    "active",
				Available: true,
				Images:    []string{"https://olx.ba/img/a.jpg"},
			},
			71902835: {
				ID:        71902835,
				Title:     "Dell Latitude 5430",
				Price:     599,
				Status:    "active",
				Available: true,
				Images:    []string{"https://olx.ba/img/b.jpg"},
			},
		},
		errs: map[int]error{
			76263441: port.ErrNotFound,
		},
	}
	cs, cleanup := connectTestServer(t, gw)
	defer cleanup()

	ctx := context.Background()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "get_listings_batch",
		Arguments: map[string]any{
			"ids_or_urls": []string{
				"https://olx.ba/artikal/laptop-lenovo-i5-1235u-12gen-14-256ssd-79571154",
				"76263441",
				"bad-url",
				"71902835",
			},
		},
	})
	if err != nil {
		t.Fatalf("CallTool get_listings_batch: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected tool error: %s", assertToolText(t, res))
	}

	var doc ListingsBatchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &doc); err != nil {
		t.Fatalf("unmarshal batch doc: %v", err)
	}
	if len(doc.Results) != 2 {
		t.Fatalf("expected 2 results, got %d: %+v", len(doc.Results), doc.Results)
	}
	first := doc.Results[0].(map[string]any)
	second := doc.Results[1].(map[string]any)
	if int(first["id"].(float64)) != 79571154 || int(second["id"].(float64)) != 71902835 {
		t.Fatalf("expected order [79571154, 71902835], got [%v, %v]", first["id"], second["id"])
	}
	if _, hasImages := first["images"]; hasImages {
		t.Fatalf("expected images omitted by default in compact batch mode")
	}
	if len(doc.Errors) != 2 {
		t.Fatalf("expected 2 errors, got %+v", doc.Errors)
	}
	if doc.Errors[0].Code != "LISTING_NOT_FOUND" || doc.Errors[0].ID != 76263441 {
		t.Fatalf("unexpected first error: %+v", doc.Errors[0])
	}
	if doc.Errors[1].Code != "INVALID_ID_OR_URL" || doc.Errors[1].Input != "bad-url" {
		t.Fatalf("unexpected second error: %+v", doc.Errors[1])
	}

	// Reject > 10 items.
	tooMany := make([]string, 11)
	for i := range tooMany {
		tooMany[i] = "79571154"
	}
	overRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "get_listings_batch",
		Arguments: map[string]any{"ids_or_urls": tooMany},
	})
	if err != nil {
		t.Fatalf("CallTool >10: %v", err)
	}
	if !overRes.IsError {
		t.Fatalf("expected error when >10 items passed")
	}
}

func TestSearchListingsLocationSellerTypeSnippetsAndHasMore(t *testing.T) {
	gw := &batchStubGateway{
		stubGateway: stubGateway{
			result: domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 101, Title: "Laptop Lenovo i5-1235U", Price: 500, Status: "active", Available: true, UserType: "private", CityID: 10},
					{ID: 102, Title: "Dell Latitude 5430", Price: 599, Status: "active", Available: true, UserType: "shop", CityID: 10},
				},
				Meta: domain.SearchMeta{Total: 45, LastPage: 3, CurrentPage: 1, PerPage: 20},
			},
		},
		listings: map[int]domain.ListingDetail{
			101: {
				ID:        101,
				Title:     "Laptop Lenovo i5-1235U",
				Price:     500,
				Status:    "active",
				Available: true,
				User:      domain.User{Type: "private"},
				Additional: domain.Additional{
					Description: "<p>Lenovo ThinkPad L14 Gen 3, 2x DDR4 slota, 256GB NVMe SSD</p>",
				},
			},
		},
		countries: []domain.Country{
			{
				ID:   1,
				Name: "BiH",
				Cantons: []domain.Canton{
					{ID: 3, Name: "Tuzlanski kanton"},
				},
			},
		},
		cities: map[int][]domain.City{
			3: {{ID: 10, Name: "Tuzla", CantonID: 3}},
		},
	}

	cs, cleanup := connectTestServer(t, gw)
	defer cleanup()

	ctx := context.Background()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"category_id":      39,
			"price_to":         600,
			"location":         "Tuzla",
			"seller_type":      "private",
			"sort_by":          "price_asc",
			"include_snippets": true,
		},
	})
	if err != nil {
		t.Fatalf("CallTool search_listings: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected search_listings error: %s", assertToolText(t, res))
	}
	if gw.lastQuery.CityID == nil || *gw.lastQuery.CityID != 10 {
		t.Fatalf("expected location='Tuzla' to resolve to city_id=10, got %v", gw.lastQuery.CityID)
	}
	if gw.lastQuery.SortBy != domain.SortByPrice || gw.lastQuery.SortOrder != domain.SortOrderAsc {
		t.Fatalf("expected price_asc -> price asc, got %q %q", gw.lastQuery.SortBy, gw.lastQuery.SortOrder)
	}

	var doc domain.SearchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &doc); err != nil {
		t.Fatalf("unmarshal search doc: %v", err)
	}
	if !doc.Meta.HasMore {
		t.Fatalf("expected meta.has_more=true (page 1 of 3), got %+v", doc.Meta)
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 101 {
		t.Fatalf("expected only private seller item 101, got %+v", doc.Items)
	}
	if !strings.Contains(doc.Items[0].DescriptionSnippet, "ThinkPad L14 Gen 3") {
		t.Fatalf("expected description_snippet populated, got %q", doc.Items[0].DescriptionSnippet)
	}
	if doc.Items[0].Detail != nil {
		t.Fatalf("expected nested detail omitted when include_snippets=true without verify_details/full")
	}

	// Unknown location returns [UNKNOWN_LOCATION].
	badLoc, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "search_listings",
		Arguments: map[string]any{"category_id": 39, "location": "Atlantis"},
	})
	if err != nil {
		t.Fatalf("CallTool bad location: %v", err)
	}
	if !badLoc.IsError || !strings.Contains(assertToolText(t, badLoc), "UNKNOWN_LOCATION") {
		t.Fatalf("expected UNKNOWN_LOCATION error, got isError=%v text=%s", badLoc.IsError, assertToolText(t, badLoc))
	}
}

func TestListCategoriesQueryFilter(t *testing.T) {
	gw := &batchStubGateway{
		cats: []domain.Category{
			{
				ID:   1,
				Name: "Kompjuteri",
				SubCategories: []domain.Category{
					{ID: 39, Name: "Laptopi"},
					{ID: 40, Name: "Desktop računari"},
				},
			},
		},
	}
	cs, cleanup := connectTestServer(t, gw)
	defer cleanup()

	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "list_categories",
		Arguments: map[string]any{"query": "laptop"},
	})
	if err != nil {
		t.Fatalf("CallTool list_categories: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error: %s", assertToolText(t, res))
	}
	var resp struct {
		Categories []domain.CategoryMatch `json:"categories"`
		Count      int                    `json:"count"`
	}
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &resp); err != nil {
		t.Fatalf("unmarshal matches: %v", err)
	}
	if resp.Count != 1 || len(resp.Categories) != 1 || resp.Categories[0].ID != 39 || resp.Categories[0].Path != "Kompjuteri > Laptopi" {
		t.Fatalf("unexpected category matches: %+v", resp)
	}
}

func TestSearchListingsCategoryExcludeKeywordsSponsoredAndBatchIDsAlias(t *testing.T) {
	gw := &batchStubGateway{
		stubGateway: stubGateway{
			result: domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 201, Title: "Pokvaren ThinkPad T480 ne pali", Price: 120, Status: "active", Available: true, Sponsored: 0},
					{ID: 202, Title: "MacBook Pro iCloud zakljucan", Price: 150, Status: "active", Available: true, Sponsored: 0},
					{ID: 203, Title: "HP ProBook 450 G6 za popravku", Price: 110, Status: "active", Available: true, Sponsored: 0},
					{ID: 204, Title: "Sponsored Dell Latitude", Price: 130, Status: "active", Available: true, Sponsored: 1},
				},
				Meta: domain.SearchMeta{Total: 4, LastPage: 1, CurrentPage: 1, PerPage: 20},
			},
		},
		cats: []domain.Category{
			{
				ID:   1,
				Name: "Kompjuteri",
				SubCategories: []domain.Category{
					{ID: 39, Name: "Laptopi"},
					{ID: 40, Name: "Desktop računari"},
				},
			},
		},
		listings: map[int]domain.ListingDetail{
			201: {
				ID:        201,
				Title:     "Pokvaren ThinkPad T480 ne pali",
				Price:     120,
				Status:    "active",
				Available: true,
				User:      domain.User{ID: 55, Username: "batan986", Type: "private", PhoneVerified: true},
				Additional: domain.Additional{
					Description: "<p>Ne pali, bez punjaca, ekran citav.</p>",
				},
			},
			203: {
				ID:        203,
				Title:     "HP ProBook 450 G6 za popravku",
				Price:     110,
				Status:    "active",
				Available: true,
				User:      domain.User{ID: 56, Username: "prodavac2", Type: "private", PhoneVerified: false},
				Additional: domain.Additional{
					Description: "<p>Laptop je zaliven kafom, ima korozija na ploci.</p>",
				},
			},
		},
	}
	cs, cleanup := connectTestServer(t, gw)
	defer cleanup()
	ctx := context.Background()

	// 1. Category name resolution + exclude_sponsored + exclude_keywords (filters title & description).
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"category":          "Laptopi",
			"exclude_sponsored": true,
			"exclude_keywords":  []string{"iCloud", "zaliven"},
		},
	})
	if err != nil {
		t.Fatalf("CallTool search_listings: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected tool error: %s", assertToolText(t, res))
	}
	if gw.lastQuery.CategoryID == nil || *gw.lastQuery.CategoryID != 39 {
		t.Fatalf("expected resolved CategoryID=39, got %v", gw.lastQuery.CategoryID)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &doc); err != nil {
		t.Fatalf("unmarshal search doc: %v", err)
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 201 {
		t.Fatalf("expected only item 201 after exclude_sponsored + exclude_keywords, got %+v", doc.Items)
	}
	if doc.Items[0].Seller.PhoneVerified == nil || !*doc.Items[0].Seller.PhoneVerified {
		t.Fatalf("expected seller.phone_verified=true on hydrated item 201, got %+v", doc.Items[0].Seller)
	}

	// 2. Without exclude_sponsored, sponsored item carries is_sponsored=true; exclude_title filters fast without detail hydration.
	res2, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "search_listings",
		Arguments: map[string]any{
			"category_id":   39,
			"exclude_title": []string{"iCloud"},
		},
	})
	if err != nil {
		t.Fatalf("CallTool search_listings exclude_title: %v", err)
	}
	var doc2 domain.SearchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, res2)), &doc2); err != nil {
		t.Fatalf("unmarshal doc2: %v", err)
	}
	if len(doc2.Items) != 3 {
		t.Fatalf("expected 3 items (excluding iCloud title), got %d", len(doc2.Items))
	}
	foundSponsored := false
	for _, it := range doc2.Items {
		if it.ID == 204 && it.IsSponsored {
			foundSponsored = true
		}
	}
	if !foundSponsored {
		t.Fatalf("expected item 204 to have is_sponsored=true")
	}

	// 3. Unknown category returns [UNKNOWN_CATEGORY].
	badCat, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "search_listings",
		Arguments: map[string]any{"category": "NepostojecaKategorijaXYZ"},
	})
	if err != nil {
		t.Fatalf("CallTool bad category: %v", err)
	}
	if !badCat.IsError || !strings.Contains(assertToolText(t, badCat), "UNKNOWN_CATEGORY") {
		t.Fatalf("expected UNKNOWN_CATEGORY error, got isError=%v text=%s", badCat.IsError, assertToolText(t, badCat))
	}

	// 4. get_listings_batch accepts `ids` alias and returns seller.phone_verified.
	batchRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "get_listings_batch",
		Arguments: map[string]any{"ids": []string{"201"}},
	})
	if err != nil {
		t.Fatalf("CallTool get_listings_batch ids alias: %v", err)
	}
	if batchRes.IsError {
		t.Fatalf("unexpected batch error: %s", assertToolText(t, batchRes))
	}
	var batchDoc ListingsBatchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, batchRes)), &batchDoc); err != nil {
		t.Fatalf("unmarshal batchDoc: %v", err)
	}
	if len(batchDoc.Results) != 1 {
		t.Fatalf("expected 1 batch result, got %d", len(batchDoc.Results))
	}
	first := batchDoc.Results[0].(map[string]any)
	seller, _ := first["seller"].(map[string]any)
	if pv, ok := seller["phone_verified"].(bool); !ok || !pv {
		t.Fatalf("expected seller.phone_verified=true in batch result, got %+v", seller)
	}
}
