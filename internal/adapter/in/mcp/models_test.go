package mcp

import (
	"context"
	"reflect"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// modelsGateway reports has_models=false like PIK does for cars, while the
// brand actually has models.
type modelsGateway struct {
	stubGateway
	brands []domain.Brand
	models map[int][]domain.Model
}

func (g *modelsGateway) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return g.brands, domain.BrandMeta{}, nil
}
func (g *modelsGateway) Models(_ context.Context, _ int, brandID int) ([]domain.Model, error) {
	return g.models[brandID], nil
}

func TestListBrandsDerivesHasModels(t *testing.T) {
	gw := &modelsGateway{
		brands: []domain.Brand{{ID: 77, Name: "Škoda"}},
		models: map[int][]domain.Model{77: {{ID: 1450, Name: "Octavia"}}},
	}
	out := callToolJSON(t, gw, "list_brands", map[string]any{"category_id": 18})
	meta, _ := out["meta"].(map[string]any)
	if meta["has_models"] != true {
		t.Fatalf("meta = %v", meta)
	}
}

type modelsDiscoveryGateway struct {
	modelsGateway
}

func (g *modelsDiscoveryGateway) SuggestCategories(context.Context, string) ([]domain.CategorySuggestion, error) {
	return nil, nil
}
func (g *modelsDiscoveryGateway) FindCategories(context.Context, string) ([]domain.CategoryMatch, error) {
	return nil, nil
}
func (g *modelsDiscoveryGateway) CategoryChildren(context.Context, int) ([]domain.CategoryDetail, error) {
	return nil, nil
}
func (g *modelsDiscoveryGateway) Category(_ context.Context, id int) (domain.CategoryDetail, error) {
	return domain.CategoryDetail{ID: id, Name: "Automobili"}, nil
}
func (g *modelsDiscoveryGateway) AllCities(context.Context) ([]domain.Country, error) {
	return nil, nil
}
func (g *modelsDiscoveryGateway) City(context.Context, int) (domain.CityDetail, error) {
	return domain.CityDetail{}, nil
}

func TestGetCategoryDerivesHasModels(t *testing.T) {
	gw := &modelsDiscoveryGateway{modelsGateway{
		brands: []domain.Brand{{ID: 77, Name: "Škoda"}},
		models: map[int][]domain.Model{77: {{ID: 1450, Name: "Octavia"}}},
	}}
	out := callToolJSON(t, gw, "get_category", map[string]any{"category_id": 18})
	if out["has_models"] != true {
		t.Fatalf("get_category = %v", out)
	}
}
func (g *modelsDiscoveryGateway) Countries(context.Context) ([]domain.Country, error) {
	return nil, nil
}
func (g *modelsDiscoveryGateway) UserListings(context.Context, string, int) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}

func TestModelToolDescriptionsDocumentGroups(t *testing.T) {
	f, _ := reflect.TypeOf(searchArgs{}).FieldByName("ModelID")
	if !strings.Contains(f.Tag.Get("jsonschema"), "group") {
		t.Fatalf("search_listings.model_id must document model groups: %q", f.Tag.Get("jsonschema"))
	}
	ctx := context.Background()
	srv := NewServerWithOptions(&stubGateway{}, ServerOptions{})
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "list_models" {
			if !strings.Contains(tool.Description, "group") || !strings.Contains(tool.Description, "includes") {
				t.Fatalf("list_models description must explain groups: %q", tool.Description)
			}
			return
		}
	}
	t.Fatal("list_models not registered")
}

func TestListBrandsNameFilter(t *testing.T) {
	gw := &modelsGateway{brands: []domain.Brand{{ID: 77, Name: "Škoda"}, {ID: 89, Name: "Volkswagen"}, {ID: 7, Name: "Audi"}}}
	out := callToolJSON(t, gw, "list_brands", map[string]any{"category_id": 18, "name": "skoda"})
	brands, _ := out["brands"].([]any)
	if len(brands) != 1 || brands[0].(map[string]any)["id"].(float64) != 77 {
		t.Fatalf("brands = %v", brands)
	}
}

// searchRecorder records the last search query.
type searchRecorder struct {
	modelsGateway
	got domain.SearchQuery
}

func (g *searchRecorder) SearchAds(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	g.got = q
	return domain.SearchResult{Meta: domain.SearchMeta{LastPage: 1, CurrentPage: 1}}, nil
}

func TestSearchResolvesBrandModelNames(t *testing.T) {
	gw := &searchRecorder{modelsGateway: modelsGateway{
		brands: []domain.Brand{{ID: 77, Name: "Škoda"}, {ID: 89, Name: "Volkswagen"}},
		models: map[int][]domain.Model{77: {
			{ID: 7895, Name: "Octavia (Svi)", Models: []domain.Model{{ID: 1450, Name: "Octavia"}, {ID: 7910, Name: "Octavia Scout"}}},
			{ID: 1454, Name: "Superb"},
		}},
	}}
	doc, err := runMCPSearch(context.Background(), gw, searchArgs{CategoryID: 18, Brand: "skoda", Model: "Octavia Scout"})
	if err != nil {
		t.Fatal(err)
	}
	if gw.got.BrandID == nil || *gw.got.BrandID != 77 || gw.got.ModelID == nil || *gw.got.ModelID != 7910 {
		t.Fatalf("query brand=%v model=%v", gw.got.BrandID, gw.got.ModelID)
	}
	var echoed bool
	for _, f := range doc.Filters {
		if f.Name == "model_name" && strings.Contains(f.Value, "7910") {
			echoed = true
		}
	}
	if !echoed {
		t.Fatalf("filters must echo the resolved model: %+v", doc.Filters)
	}
	_, err = runMCPSearch(context.Background(), gw, searchArgs{CategoryID: 18, Brand: "skoda", Model: "octa"})
	if err == nil || !strings.Contains(err.Error(), "Octavia Scout") {
		t.Fatalf("ambiguous model name must list candidates, err = %v", err)
	}
	_, err = runMCPSearch(context.Background(), gw, searchArgs{Brand: "skoda"})
	if err == nil {
		t.Fatal("brand name without a category must fail")
	}
}
