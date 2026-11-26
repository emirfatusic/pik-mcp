package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type discoveryFakeGateway struct {
	fakeGateway
	allCitiesCalls int
	locationsCalls int
}

func (g *discoveryFakeGateway) Locations(ctx context.Context) ([]domain.Country, error) {
	g.locationsCalls++
	return nil, nil
}

func (g *discoveryFakeGateway) SuggestCategories(_ context.Context, keyword string) ([]domain.CategorySuggestion, error) {
	return []domain.CategorySuggestion{
		{ID: 18, Name: "Automobili", Count: 100, ParentCategories: []string{"Vozila"}},
	}, nil
}

func (g *discoveryFakeGateway) FindCategories(_ context.Context, name string) ([]domain.CategoryMatch, error) {
	return []domain.CategoryMatch{
		{ID: 18, Name: "Automobili", Path: "Vozila > Automobili"},
	}, nil
}

func (g *discoveryFakeGateway) CategoryChildren(_ context.Context, parentID int) ([]domain.CategoryDetail, error) {
	return []domain.CategoryDetail{{ID: 18, Name: "Automobili"}}, nil
}

func (g *discoveryFakeGateway) Category(_ context.Context, id int) (domain.CategoryDetail, error) {
	return domain.CategoryDetail{
		ID: id, Name: "Automobili", ShowPrice: true, ShowBrand: true, ListingFee: 70, BaseListingPrice: 18,
	}, nil
}

func (g *discoveryFakeGateway) AllCities(_ context.Context) ([]domain.Country, error) {
	g.allCitiesCalls++
	return []domain.Country{
		{
			ID: 1, Name: "BiH",
			Cantons: []domain.Canton{
				{ID: 3, Name: "Tuzlanski kanton", Cities: []domain.City{{ID: 120, Name: "Tuzla", CantonID: 3}}},
			},
		},
	}, nil
}

func (g *discoveryFakeGateway) City(_ context.Context, id int) (domain.CityDetail, error) {
	zip := 75000
	return domain.CityDetail{ID: id, Name: "Tuzla", ZipCode: &zip, CantonID: 3}, nil
}

func (g *discoveryFakeGateway) Countries(_ context.Context) ([]domain.Country, error) {
	return []domain.Country{{ID: 49, Name: "Bosna i Hercegovina", Code: "BA"}}, nil
}

func (g *discoveryFakeGateway) UserListings(_ context.Context, username string, page int) (domain.SearchResult, error) {
	return domain.SearchResult{
		Ads: []domain.Ad{
			{ID: 901, Title: "Seller Car", Price: 12000, CityID: 120, Available: true, Status: "active", SellerUsername: username},
		},
		Meta: domain.SearchMeta{Total: 1, LastPage: 1, CurrentPage: page, PerPage: 20},
	}, nil
}

var _ port.PikDiscoveryGateway = (*discoveryFakeGateway)(nil)

func TestCategoriesCmdDiscoveryFlags(t *testing.T) {
	gw := &discoveryFakeGateway{}
	ctx := context.Background()

	var buf bytes.Buffer
	if err := (&CategoriesCmd{Suggest: "audi"}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("CategoriesCmd --suggest: %v", err)
	}
	if !strings.Contains(buf.String(), "[18] Automobili (100 ads)") {
		t.Fatalf("unexpected --suggest output: %q", buf.String())
	}

	buf.Reset()
	if err := (&CategoriesCmd{Find: "automobili"}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("CategoriesCmd --find: %v", err)
	}
	if !strings.Contains(buf.String(), "[18] Vozila > Automobili") {
		t.Fatalf("unexpected --find output: %q", buf.String())
	}

	buf.Reset()
	if err := (&CategoriesCmd{Info: 18}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("CategoriesCmd --info: %v", err)
	}
	if !strings.Contains(buf.String(), "fee: 70") {
		t.Fatalf("unexpected --info output: %q", buf.String())
	}

	buf.Reset()
	if err := (&CategoriesCmd{Parent: 1}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("CategoriesCmd --parent: %v", err)
	}
	if !strings.Contains(buf.String(), "[18] Automobili") {
		t.Fatalf("unexpected --parent output: %q", buf.String())
	}

	buf.Reset()
	depth0 := 0
	if err := (&CategoriesCmd{MaxDepth: &depth0}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("CategoriesCmd --max-depth 0: %v", err)
	}
	if strings.Contains(buf.String(), "Automobili") || !strings.Contains(buf.String(), "[1] Vozila") {
		t.Fatalf("unexpected --max-depth 0 output: %q", buf.String())
	}
}

func TestLocationsCitiesAndSellerCmds(t *testing.T) {
	gw := &discoveryFakeGateway{}
	ctx := context.Background()

	var buf bytes.Buffer
	if err := (&LocationsCmd{Countries: true}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("LocationsCmd --countries: %v", err)
	}
	if !strings.Contains(buf.String(), "[49] Bosna i Hercegovina (BA)") {
		t.Fatalf("unexpected --countries output: %q", buf.String())
	}

	buf.Reset()
	if err := (&CitiesCmd{}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("CitiesCmd all: %v", err)
	}
	if !strings.Contains(buf.String(), "[120] Tuzla") || gw.allCitiesCalls != 1 || gw.locationsCalls != 0 {
		t.Fatalf("unexpected CitiesCmd all output: %q (all=%d loc=%d)", buf.String(), gw.allCitiesCalls, gw.locationsCalls)
	}

	buf.Reset()
	if err := (&CitiesCmd{ID: 120}).Run(ctx, gw, &buf); err != nil {
		t.Fatalf("CitiesCmd --id: %v", err)
	}
	if !strings.Contains(buf.String(), "(75000)") {
		t.Fatalf("unexpected CitiesCmd --id output: %q", buf.String())
	}

	buf.Reset()
	if code := Run(ctx, []string{"pik", "seller", "testshop", "--json", "--fields", "id,title,city"}, gw, &buf); code != 0 {
		t.Fatalf("pik seller failed with code %d", code)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("decode seller json: %v\n%s", err, buf.String())
	}
	items := doc["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "Seller Car" {
		t.Fatalf("unexpected seller items: %v", items)
	}
}
