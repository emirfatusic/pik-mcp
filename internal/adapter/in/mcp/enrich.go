package mcp

import (
	"context"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// enrichSearchResults fills the human-readable brand and city fields on MCP
// search cards. The CLI does the same before rendering, so both surfaces
// return the same schema with the same decision fields. Enrichment is best
// effort: a taxonomy failure must not turn a successful search into an error.
func enrichSearchResults(ctx context.Context, gateway port.PikGateway, ads []domain.Ad, categoryIDs ...int) []domain.Brand {
	brands := enrichBrandNames(ctx, gateway, ads, categoryIDs...)
	enrichCityNames(ctx, gateway, ads)
	return brands
}

func enrichBrandNames(ctx context.Context, gateway port.PikGateway, ads []domain.Ad, categoryIDs ...int) []domain.Brand {
	var allBrands []domain.Brand
	seenBrand := make(map[int]bool)
	names := make(map[int]string)
	for _, categoryID := range categoryIDs {
		if categoryID <= 0 {
			continue
		}
		brands, _, err := gateway.Brands(ctx, categoryID)
		if err != nil {
			continue
		}
		for _, b := range brands {
			if b.ID > 0 && b.Name != "" {
				names[b.ID] = b.Name
			}
			if !seenBrand[b.ID] {
				seenBrand[b.ID] = true
				allBrands = append(allBrands, b)
			}
		}
	}
	if len(names) == 0 {
		return allBrands
	}
	for i := range ads {
		if name := names[ads[i].BrandID]; name != "" {
			ads[i].BrandName = name
		}
	}
	return allBrands
}

func enrichCityNames(ctx context.Context, gateway port.PikGateway, ads []domain.Ad) {
	wanted := map[int]bool{}
	for _, ad := range ads {
		if ad.CityID != 0 {
			wanted[ad.CityID] = true
		}
	}
	if len(wanted) == 0 {
		return
	}
	_, byID, _ := service.LoadCityHierarchy(ctx, gateway)
	// Best-effort single-city fallback for IDs outside the BiH canton list.
	if dg, ok := gateway.(port.PikDiscoveryGateway); ok {
		for id := range wanted {
			if _, ok := byID[id]; ok {
				continue
			}
			if detail, err := dg.City(ctx, id); err == nil && detail.ID != 0 {
				byID[id] = service.CityInfo{City: detail.ToCity()}
			}
		}
	}
	for i := range ads {
		info, ok := byID[ads[i].CityID]
		if !ok {
			continue
		}
		ads[i].CityName = info.City.Name
		ads[i].CantonID = info.City.CantonID
		if info.CantonName != "" {
			ads[i].CantonName = info.CantonName
		}
		if lat, lon, ok := info.City.Location.Float(); ok {
			ads[i].CityLat, ads[i].CityLon = lat, lon
		}
	}
}
