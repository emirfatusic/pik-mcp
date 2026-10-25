package mcp

import (
	"context"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// enrichSearchResults fills the human-readable brand and city fields on MCP
// search cards. The CLI does the same before rendering, so both surfaces
// return the same schema with the same decision fields. Enrichment is best
// effort: a taxonomy failure must not turn a successful search into an error.
func enrichSearchResults(ctx context.Context, gateway port.OlxGateway, ads []domain.Ad, categoryID int) {
	enrichBrandNames(ctx, gateway, ads, categoryID)
	enrichCityNames(ctx, gateway, ads)
}

func enrichBrandNames(ctx context.Context, gateway port.OlxGateway, ads []domain.Ad, categoryID int) {
	if categoryID <= 0 {
		return
	}
	brands, _, err := gateway.Brands(ctx, categoryID)
	if err != nil {
		return
	}
	names := make(map[int]string, len(brands))
	for _, b := range brands {
		names[b.ID] = b.Name
	}
	for i := range ads {
		if name := names[ads[i].BrandID]; name != "" {
			ads[i].BrandName = name
		}
	}
}

func enrichCityNames(ctx context.Context, gateway port.OlxGateway, ads []domain.Ad) {
	wanted := map[int]bool{}
	for _, ad := range ads {
		if ad.CityID != 0 {
			wanted[ad.CityID] = true
		}
	}
	if len(wanted) == 0 {
		return
	}
	countries, err := gateway.Locations(ctx)
	if err != nil {
		return
	}
	cantonNames := map[int]string{}
	found := map[int]domain.City{}
	for _, country := range countries {
		for _, canton := range country.Cantons {
			cantonNames[canton.ID] = canton.Name
			cities, err := gateway.Cities(ctx, canton.ID)
			if err != nil {
				continue
			}
			for _, city := range cities {
				if city.CantonID == 0 {
					city.CantonID = canton.ID
				}
				if wanted[city.ID] {
					found[city.ID] = city
				}
			}
			if len(found) == len(wanted) {
				break
			}
		}
		if len(found) == len(wanted) {
			break
		}
	}
	for i := range ads {
		city, ok := found[ads[i].CityID]
		if !ok {
			continue
		}
		ads[i].CityName = city.Name
		ads[i].CantonID = city.CantonID
		ads[i].CantonName = cantonNames[city.CantonID]
		if lat, lon, ok := city.Location.Float(); ok {
			ads[i].CityLat, ads[i].CityLon = lat, lon
		}
	}
}
