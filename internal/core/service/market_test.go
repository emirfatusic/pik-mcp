package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

func TestFindDealsWithMetaTimeBudgetPartialReturn(t *testing.T) {
	cat := 31
	var pageCalls atomic.Int32
	gw := &discoveryMock{
		searchFn: func(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
			if q.Keyword != "" {
				// Benchmark query: quick response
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
			n := pageCalls.Add(1)
			if n == 2 {
				// Simulate slow page 2 exceeding the internal time budget.
				select {
				case <-time.After(500 * time.Millisecond):
				case <-ctx.Done():
					return domain.SearchResult{}, ctx.Err()
				}
			}
			return domain.SearchResult{
				Ads: []domain.Ad{
					{ID: int(n), CategoryID: cat, Title: "Samsung Galaxy S24", Price: 500, State: "used", Available: true, Status: "active"},
				},
				Meta: domain.SearchMeta{CurrentPage: q.Page, LastPage: 5, Total: 5, PerPage: 40},
			}, nil
		},
	}

	outcome, err := FindDealsWithMeta(context.Background(), gw, DealsRequest{
		CategoryIDs:   []int{cat},
		HasPrice:      true,
		ExcludeNoise:  true,
		VerifyDetails: false,
		MinDiscount:   15,
		MaxPages:      5,
		TimeBudget:    80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("FindDealsWithMeta should return partial result instead of error, got: %v", err)
	}
	if !outcome.Partial || outcome.PartialReason != "time_budget_exceeded" {
		t.Fatalf("expected Partial=true reason=time_budget_exceeded, got %+v", outcome)
	}
	if outcome.PagesFetched != 1 {
		t.Fatalf("expected 1 page fetched before budget expired, got %d", outcome.PagesFetched)
	}
}

func TestFindDealsWithMetaBenchmarkQueryCap(t *testing.T) {
	cat := 31
	var benchCalls atomic.Int32
	gw := &discoveryMock{
		searchFn: func(_ context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
			if q.Keyword != "" {
				benchCalls.Add(1)
				return domain.SearchResult{
					Ads: []domain.Ad{
						{ID: 100, CategoryID: cat, Title: q.Keyword, Price: 700, State: "used", Available: true, Status: "active"},
						{ID: 101, CategoryID: cat, Title: q.Keyword, Price: 750, State: "used", Available: true, Status: "active"},
						{ID: 102, CategoryID: cat, Title: q.Keyword, Price: 800, State: "used", Available: true, Status: "active"},
					},
					Meta: domain.SearchMeta{CurrentPage: 1, LastPage: 1, Total: 3, PerPage: 40},
				}, nil
			}
			ads := make([]domain.Ad, 0, 5)
			for i := 1; i <= 5; i++ {
				ads = append(ads, domain.Ad{
					ID: i, CategoryID: cat, Title: fmt.Sprintf("ModelX%d Pro", i), Price: 500, State: "used", Available: true, Status: "active",
				})
			}
			return domain.SearchResult{
				Ads:  ads,
				Meta: domain.SearchMeta{CurrentPage: 1, LastPage: 1, Total: len(ads), PerPage: 40},
			}, nil
		},
	}

	outcome, err := FindDealsWithMeta(context.Background(), gw, DealsRequest{
		CategoryIDs:         []int{cat},
		HasPrice:            true,
		ExcludeNoise:        true,
		VerifyDetails:       false,
		MinDiscount:         15,
		MaxPages:            1,
		Concurrency:         1,
		MaxBenchmarkQueries: 2,
	})
	if err != nil {
		t.Fatalf("FindDealsWithMeta: %v", err)
	}
	if !outcome.Partial || outcome.PartialReason != "benchmark_query_cap_reached" {
		t.Fatalf("expected Partial=true reason=benchmark_query_cap_reached, got %+v", outcome)
	}
	if got := benchCalls.Load(); got != 2 {
		t.Fatalf("expected at most 2 benchmark queries, got %d", got)
	}
}
