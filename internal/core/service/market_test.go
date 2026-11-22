package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type discoveryMock struct {
	allCitiesErr   error
	allCities      []domain.Country
	allCitiesCalls int
	locationsCalls int
	citiesCalls    int
	searchFn       func(context.Context, domain.SearchQuery) (domain.SearchResult, error)
}

func (m *discoveryMock) SearchAds(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	if m.searchFn != nil {
		return m.searchFn(ctx, q)
	}
	return domain.SearchResult{}, nil
}
func (m *discoveryMock) Listing(context.Context, int) (domain.ListingDetail, error) {
	return domain.ListingDetail{}, nil
}
func (m *discoveryMock) Categories(context.Context) ([]domain.Category, error) { return nil, nil }
func (m *discoveryMock) CategoryAttributes(context.Context, int) ([]domain.CategoryAttribute, error) {
	return nil, nil
}
func (m *discoveryMock) Locations(context.Context) ([]domain.Country, error) {
	m.locationsCalls++
	return []domain.Country{{ID: 1, Cantons: []domain.Canton{{ID: 3, Name: "Tuzla"}}}}, nil
}
func (m *discoveryMock) Cities(context.Context, int) ([]domain.City, error) {
	m.citiesCalls++
	return []domain.City{{ID: 120, Name: "Tuzla", CantonID: 3}}, nil
}
func (m *discoveryMock) Brands(context.Context, int) ([]domain.Brand, domain.BrandMeta, error) {
	return nil, domain.BrandMeta{}, nil
}
func (m *discoveryMock) Models(context.Context, int, int) ([]domain.Model, error) { return nil, nil }

func (m *discoveryMock) SuggestCategories(context.Context, string) ([]domain.CategorySuggestion, error) {
	return nil, nil
}
func (m *discoveryMock) FindCategories(context.Context, string) ([]domain.CategoryMatch, error) {
	return nil, nil
}
func (m *discoveryMock) CategoryChildren(context.Context, int) ([]domain.CategoryDetail, error) {
	return nil, nil
}
func (m *discoveryMock) Category(context.Context, int) (domain.CategoryDetail, error) {
	return domain.CategoryDetail{}, nil
}
func (m *discoveryMock) AllCities(context.Context) ([]domain.Country, error) {
	m.allCitiesCalls++
	return m.allCities, m.allCitiesErr
}
func (m *discoveryMock) City(context.Context, int) (domain.CityDetail, error) {
	return domain.CityDetail{}, nil
}
func (m *discoveryMock) Countries(context.Context) ([]domain.Country, error) { return nil, nil }
func (m *discoveryMock) UserListings(context.Context, string, int) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}

var _ port.OlxDiscoveryGateway = (*discoveryMock)(nil)

func TestLoadCityHierarchyPrefersAllCities(t *testing.T) {
	gw := &discoveryMock{
		allCities: []domain.Country{
			{
				ID: 1,
				Cantons: []domain.Canton{
					{ID: 3, Name: "Tuzlanski", Cities: []domain.City{{ID: 120, Name: "Tuzla"}}},
				},
			},
		},
	}

	_, byID, err := LoadCityHierarchy(context.Background(), gw)
	if err != nil {
		t.Fatalf("LoadCityHierarchy: %v", err)
	}
	if gw.allCitiesCalls != 1 || gw.locationsCalls != 0 || gw.citiesCalls != 0 {
		t.Fatalf("expected 1 AllCities call and 0 N+1 calls, got all=%d loc=%d cities=%d",
			gw.allCitiesCalls, gw.locationsCalls, gw.citiesCalls)
	}
	info, ok := byID[120]
	if !ok || info.City.Name != "Tuzla" || info.City.CantonID != 3 || info.CantonName != "Tuzlanski" {
		t.Fatalf("unexpected CityInfo: %+v", info)
	}
}

func TestLoadCityHierarchyFallsBackOnError(t *testing.T) {
	gw := &discoveryMock{allCitiesErr: errors.New("404")}
	_, byID, err := LoadCityHierarchy(context.Background(), gw)
	if err != nil {
		t.Fatalf("LoadCityHierarchy fallback: %v", err)
	}
	if gw.locationsCalls != 1 || gw.citiesCalls != 1 || byID[120].City.Name != "Tuzla" {
		t.Fatalf("expected fallback to Locations+Cities, got loc=%d cities=%d byID=%+v",
			gw.locationsCalls, gw.citiesCalls, byID)
	}
}

func TestFindDealsEmitsBenchmarkCompletionProgress(t *testing.T) {
	cat := 31
	gw := &discoveryMock{
		searchFn: func(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
			if q.Keyword != "" {
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 1, CategoryID: cat, Title: "Samsung Galaxy S24", Price: 500, State: "used", Available: true, Status: "active"},
						{ID: 2, CategoryID: cat, Title: "Samsung Galaxy S24", Price: 700, State: "used", Available: true, Status: "active"},
						{ID: 3, CategoryID: cat, Title: "Samsung Galaxy S24", Price: 720, State: "used", Available: true, Status: "active"},
						{ID: 4, CategoryID: cat, Title: "Samsung Galaxy S24", Price: 750, State: "used", Available: true, Status: "active"},
					},
					Meta: domain.SearchMeta{CurrentPage: 1, LastPage: 1, Total: 4, PerPage: 40},
				}, nil
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: 1, CategoryID: cat, Title: "Samsung Galaxy S24", Price: 500, State: "used", Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{CurrentPage: 1, LastPage: 1, Total: 1, PerPage: 40},
			}, nil
		},
	}

	var mu sync.Mutex
	var progress []string
	deals, err := FindDeals(context.Background(), gw, DealsRequest{
		CategoryIDs:   []int{cat},
		HasPrice:      true,
		ExcludeNoise:  true,
		VerifyDetails: false,
		MinDiscount:   15,
		MaxPages:      1,
		OnProgress: func(msg string) {
			mu.Lock()
			progress = append(progress, msg)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("FindDeals: %v", err)
	}
	if len(deals) != 1 || deals[0].ID != 1 {
		t.Fatalf("expected deal id 1, got %+v", deals)
	}
	sawCompletion := false
	for _, msg := range progress {
		if strings.Contains(msg, "benchmarking 1/1 candidates (1 deals)...") {
			sawCompletion = true
		}
	}
	if !sawCompletion {
		t.Fatalf("expected benchmark completion progress message, got %v", progress)
	}
}
