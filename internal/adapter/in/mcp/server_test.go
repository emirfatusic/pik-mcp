package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/adapter/out/olx"
	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func TestSearchArgsToQuery(t *testing.T) {
	q := searchArgs{}.toQuery()
	if q.CategoryID != nil || q.PriceFrom != nil || q.CityID != nil {
		t.Errorf("zero args must map to nil filters: %+v", q)
	}

	q = searchArgs{
		Keyword:     "audi a4",
		CategoryID:  18,
		BrandID:     7,
		PriceTo:     15000,
		CantonID:    9,
		State:       "used",
		ListingType: "sell",
		SortBy:      "renewed_at",
		SortOrder:   "desc",
		PerPage:     30,
		Page:        3,
	}.toQuery()

	if q.Keyword != "audi a4" || q.Page != 3 {
		t.Errorf("keyword/page not mapped: %+v", q)
	}
	if q.CategoryID == nil || *q.CategoryID != 18 {
		t.Errorf("category = %v", q.CategoryID)
	}
	if q.BrandID == nil || *q.BrandID != 7 {
		t.Errorf("brand = %v", q.BrandID)
	}
	if q.PriceTo == nil || *q.PriceTo != 15000 {
		t.Errorf("price to = %v", q.PriceTo)
	}
	if q.CantonID == nil || *q.CantonID != 9 {
		t.Errorf("canton = %v", q.CantonID)
	}
	if q.State != "used" || q.ListingType != "sell" {
		t.Errorf("state/listing type = %q/%q", q.State, q.ListingType)
	}
	if q.SortBy != "renewed_at" || q.SortOrder != "desc" {
		t.Errorf("sort = %q/%q", q.SortBy, q.SortOrder)
	}
	if q.PerPage != 30 {
		t.Errorf("per page = %d", q.PerPage)
	}
	// Unset fields stay nil.
	if q.ModelID != nil || q.PriceFrom != nil || q.CityID != nil {
		t.Errorf("unset fields must stay nil: %+v", q)
	}
}

type stubGateway struct {
	result domain.SearchResult
	attrs  []domain.CategoryAttribute
	detail domain.ListingDetail
}

func (s *stubGateway) SearchAds(context.Context, domain.SearchQuery) (domain.SearchResult, error) {
	return s.result, nil
}
func (s *stubGateway) Listing(context.Context, int) (domain.ListingDetail, error) {
	return s.detail, nil
}
func (s *stubGateway) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (s *stubGateway) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return s.attrs, nil
}
func (s *stubGateway) Locations(context.Context) ([]domain.Country, error) { return nil, nil }
func (s *stubGateway) Cities(context.Context, int) ([]domain.City, error)  { return nil, nil }
func (s *stubGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (s *stubGateway) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

func TestRunMCPSearchAvailabilityAndValidation(t *testing.T) {
	gw := &stubGateway{
		attrs: []domain.CategoryAttribute{
			{ID: 7, Type: "enum", Name: "gorivo", DisplayName: "Gorivo", Options: []string{"Dizel", "Benzin"}},
		},
		result: domain.SearchResult{
			Ads: []domain.Ad{
				{ID: 1, Title: "available", Price: 1000, Available: true, Status: "active"},
				{ID: 2, Title: "sold", Price: 900, Available: false, Status: "active"},
			},
			Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
		},
	}
	doc, err := runMCPSearch(context.Background(), gw, searchArgs{CategoryID: 18, Attributes: "gorivo:benzin"})
	if err != nil {
		t.Fatalf("runMCPSearch: %v", err)
	}
	if doc.SchemaVersion != domain.SchemaVersion {
		t.Errorf("schema = %d", doc.SchemaVersion)
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 1 {
		t.Errorf("available-only items = %+v", doc.Items)
	}
	if doc.Meta.Total != 2 {
		t.Errorf("meta = %+v", doc.Meta)
	}

	_, err = runMCPSearch(context.Background(), gw, searchArgs{CategoryID: 18, Attributes: "gorivo:nuklearno"})
	if err == nil || !strings.Contains(err.Error(), "Dizel") {
		t.Errorf("unknown value error = %v", err)
	}
	_, err = runMCPSearch(context.Background(), gw, searchArgs{Attributes: "gorivo:benzin"})
	if err == nil {
		t.Error("attributes without category must fail")
	}
}

func TestRunMCPSearchAllPagesDedupe(t *testing.T) {
	gw := &stubGateway{
		attrs: nil,
		result: domain.SearchResult{
			Ads:  []domain.Ad{{ID: 1, Title: "one", Price: 1000, Available: true, Status: "active"}},
			Meta: domain.SearchMeta{Total: 2, LastPage: 1, CurrentPage: 1, PerPage: 40},
		},
	}
	// all_pages must respect the API's last_page and not loop forever.
	doc, err := runMCPSearch(context.Background(), gw, searchArgs{AllPages: true, MaxPages: 5})
	if err != nil {
		t.Fatalf("runMCPSearch: %v", err)
	}
	if len(doc.Items) != 1 {
		t.Errorf("items = %+v", doc.Items)
	}
}

type realEstateStubGateway struct {
	stubGateway
	details map[int]domain.ListingDetail
}

func (g *realEstateStubGateway) Locations(context.Context) ([]domain.Country, error) {
	return []domain.Country{{ID: 1, Cantons: []domain.Canton{{ID: 3, Name: "Tuzla"}}}}, nil
}

func (g *realEstateStubGateway) Cities(context.Context, int) ([]domain.City, error) {
	return []domain.City{
		{ID: 120, Name: "Tuzla", CantonID: 3},
		{ID: 121, Name: "Lukavac", CantonID: 3},
	}, nil
}

func (g *realEstateStubGateway) Listing(_ context.Context, id int) (domain.ListingDetail, error) {
	if d, ok := g.details[id]; ok {
		return d, nil
	}
	return g.stubGateway.Listing(context.Background(), id)
}

func TestMCPRealEstateSearchDealsAndSimilar(t *testing.T) {
	gw := &realEstateStubGateway{
		stubGateway: stubGateway{
			result: domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 1, Title: "Stan Tuzla 80 m2", CategoryID: 23, CityID: 120, UserID: 10, Price: 160000, Available: false, Status: "active"},
					{ID: 2, Title: "Agencija Tuzla 80m2", CategoryID: 23, CityID: 120, UserID: 99, Price: 162000, Available: false, Status: "active"},
					{ID: 3, Title: "Stan Tuzla 60 m2", CategoryID: 23, CityID: 120, UserID: 11, Price: 180000, Available: false, Status: "active"},
					{ID: 4, Title: "Stan Tuzla 50 m2", CategoryID: 23, CityID: 120, UserID: 12, Price: 160000, Available: false, Status: "active"},
					{ID: 5, Title: "Stan Po dogovoru 50 m2", CategoryID: 23, CityID: 120, UserID: 13, Price: 0, Available: false, Status: "active"},
					{ID: 6, Title: "Stan Lukavac 70 m2", CategoryID: 23, CityID: 120, UserID: 14, Price: 110000, Available: false, Status: "active"},
					{ID: 7, Title: "Kupujem stan Tuzla 70 m2", CategoryID: 23, CityID: 120, UserID: 15, Price: 140000, Available: false, Status: "active"},
					{ID: 8, Title: "Prodat stan Tuzla 70 m2", CategoryID: 23, CityID: 120, UserID: 16, Price: 110000, Available: false, Status: "sold"},
				},
				Meta: domain.SearchMeta{Total: 8, LastPage: 1, CurrentPage: 1, PerPage: 40},
			},
		},
		details: map[int]domain.ListingDetail{
			1: {ID: 1, Title: "Stan Tuzla 80 m2", CategoryID: 23, Available: false, Status: "active", Price: 160000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(80)}}},
			3: {ID: 3, Title: "Stan Tuzla 60 m2", CategoryID: 23, Available: false, Status: "active", Price: 180000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(60)}}},
			4: {ID: 4, Title: "Stan Tuzla 50 m2", CategoryID: 23, Available: false, Status: "active", Price: 160000, Attributes: []domain.Attribute{{Code: "kvadrata", Type: "number", Value: float64(50)}}},
			8: {ID: 8, Title: "Prodat stan Tuzla 70 m2", CategoryID: 23, Available: false, Status: "sold", Price: 110000},
		},
	}

	// Ensure MCP server registers all tools cleanly without schema cycle panics.
	srv := NewServer(gw)
	if srv == nil {
		t.Fatal("NewServer returned nil")
	}

	doc, err := runMCPSearch(context.Background(), gw, searchArgs{
		CategoryID:        23,
		CityID:            120,
		HasPrice:          true,
		StrictCity:        true,
		ExcludeNoise:      true,
		DedupeCrossSeller: true,
		SortBy:            "price_per_m2",
	})
	if err != nil {
		t.Fatalf("runMCPSearch: %v", err)
	}
	if len(doc.Items) != 3 || doc.Items[0].ID != 1 {
		t.Fatalf("unexpected search items: %+v", doc.Items)
	}

	dealsDoc, err := runMCPDeals(context.Background(), gw, dealsArgs{
		CategoryID:        23,
		CityID:            120,
		StrictCity:        true,
		DedupeCrossSeller: true,
		MinDiscount:       20,
		MaxCandidates:     10,
	})
	if err != nil {
		t.Fatalf("runMCPDeals: %v", err)
	}
	if len(dealsDoc.Items) != 1 || dealsDoc.Items[0].ID != 1 || dealsDoc.Items[0].BenchmarkUnit != "KM/m2" {
		t.Fatalf("unexpected find_deals result: %+v", dealsDoc.Items)
	}

	simDoc, err := runMCPSimilar(context.Background(), gw, similarArgs{
		IDOrURL:      "1",
		ExcludeNoise: true,
	})
	if err != nil {
		t.Fatalf("runMCPSimilar: %v", err)
	}
	// Active real estate #2/#3/#4/#5 kept; sold #8 excluded; noise #7 excluded.
	for _, it := range simDoc.Items {
		if it.ID == 8 || it.ID == 7 {
			t.Fatalf("unexpected sold/noise item %d in find_similar results", it.ID)
		}
	}
	if len(simDoc.Items) == 0 {
		t.Fatal("expected active real estate comparable listings in find_similar")
	}
}

func fakeOLXServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":        555,
						"title":     "Golf 5 1.9 TDI",
						"price":     7500,
						"available": true,
						"status":    "active",
						"city_id":   120,
					},
				},
				"meta": map[string]any{
					"total":        1,
					"last_page":    1,
					"current_page": 1,
					"per_page":     40,
				},
			})
		case "/country-states":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":   1,
						"name": "BiH",
						"cantons": []map[string]any{
							{"id": 3, "name": "Tuzlanski kanton"},
						},
					},
				},
			})
		case "/cantons/3/cities":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 120, "name": "Tuzla", "canton_id": 3},
				},
			})
		case "/listings/404":
			w.WriteHeader(http.StatusNotFound)
		case "/listings/403":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func assertToolText(t *testing.T, res *mcpsdk.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("expected non-empty CallToolResult.Content")
	}
	tc, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("expected TextContent, got %T", res.Content[0])
	}
	return tc.Text
}

func TestMCPServerProtocolAndAnnotations(t *testing.T) {
	api := fakeOLXServer()
	defer api.Close()

	gw := olx.NewClientWithOptions(port.HTTPOptions{
		BaseURL:     api.URL,
		NoCache:     true,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  0,
	})
	srv := NewServer(gw)

	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	initRes := cs.InitializeResult()
	if initRes == nil || !strings.Contains(initRes.Instructions, "KM") {
		t.Fatalf("expected server instructions mentioning KM, got %+v", initRes)
	}

	toolsRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(toolsRes.Tools) != 10 {
		t.Fatalf("expected 10 tools, got %d", len(toolsRes.Tools))
	}
	for _, tool := range toolsRes.Tools {
		if len(tool.Description) <= 20 {
			t.Errorf("tool %s description too short: %q", tool.Name, tool.Description)
		}
		if tool.Title == "" {
			t.Errorf("tool %s missing Title", tool.Name)
		}
		if tool.Annotations == nil {
			t.Fatalf("tool %s missing Annotations", tool.Name)
		}
		if !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
			t.Errorf("tool %s expected read-only + idempotent annotations: %+v", tool.Name, tool.Annotations)
		}
		if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Errorf("tool %s expected DestructiveHint=false: %+v", tool.Name, tool.Annotations)
		}
		if tool.Annotations.OpenWorldHint == nil || !*tool.Annotations.OpenWorldHint {
			t.Errorf("tool %s expected OpenWorldHint=true: %+v", tool.Name, tool.Annotations)
		}
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Errorf("tool %s inputSchema must be object, got %#v", tool.Name, tool.InputSchema)
		}
	}

	searchRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "search_listings",
		Arguments: map[string]any{"keyword": "golf"},
	})
	if err != nil {
		t.Fatalf("CallTool search_listings: %v", err)
	}
	if searchRes.IsError {
		t.Fatalf("search_listings returned error: %s", assertToolText(t, searchRes))
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, searchRes)), &doc); err != nil {
		t.Fatalf("decode search_listings output: %v", err)
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 555 || doc.Items[0].City == nil || doc.Items[0].City.Name != "Tuzla" {
		t.Fatalf("unexpected search document: %+v", doc)
	}

	for _, id := range []int{403, 404} {
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "get_listing",
			Arguments: map[string]any{"id": id},
		})
		if err != nil {
			t.Fatalf("CallTool get_listing(%d): %v", id, err)
		}
		if !res.IsError {
			t.Fatalf("expected IsError for HTTP %d", id)
		}
		msg := assertToolText(t, res)
		if !strings.Contains(msg, "403/404") {
			t.Errorf("expected actionable 403/404 hint, got %q", msg)
		}
	}
}

func TestMCPStdioSubprocess(t *testing.T) {
	api := fakeOLXServer()
	defer api.Close()

	binPath := filepath.Join(t.TempDir(), "pik")
	build := exec.Command("go", "build", "-o", binPath, "github.com/mustafaGlobal/pik-mcp/cmd/pik")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/pik failed: %v\n%s", err, out)
	}

	cmd := exec.Command(binPath, "mcp")
	cmd.Env = append(os.Environ(),
		"OLX_BASE_URL="+api.URL,
		"XDG_CACHE_HOME="+t.TempDir(),
	)

	ctx := context.Background()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "stdio-smoke", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, &mcpsdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect stdio subprocess: %v", err)
	}
	defer cs.Close()

	toolsRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("stdio ListTools: %v", err)
	}
	if len(toolsRes.Tools) != 10 {
		t.Fatalf("expected 10 tools over stdio, got %d", len(toolsRes.Tools))
	}

	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "search_listings",
		Arguments: map[string]any{"keyword": "golf"},
	})
	if err != nil {
		t.Fatalf("stdio search_listings: %v", err)
	}
	if res.IsError {
		t.Fatalf("stdio search_listings error: %s", assertToolText(t, res))
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal([]byte(assertToolText(t, res)), &doc); err != nil {
		t.Fatalf("decode stdio search_listings: %v", err)
	}
	if len(doc.Items) != 1 || doc.Items[0].ID != 555 {
		t.Fatalf("unexpected stdio search items: %+v", doc.Items)
	}
}
