package service

import (
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// octavia81049682 mirrors the bug report's G2 listing (live data 2026-11-30).
func octavia81049682() domain.ListingDetail {
	return domain.ListingDetail{
		ID: 81049682, Title: "Škoda Octavia 2.0 TDI DSG Style", CategoryID: 18,
		Brand: domain.Ref{ID: 77, Name: "Škoda"}, ModelID: 1450, Model: domain.Ref{ID: 1450, Name: "Octavia"},
		Price: 25500, State: "used", Status: "active", Available: true,
		Attributes: []domain.Attribute{
			{Code: "godiste", Type: "number", Value: float64(2017)},
			{Code: "gorivo", Type: "enum", Value: "Dizel"},
			{Code: "kilometra-a", Type: "number", Value: float64(177500)},
			{Code: "kilovata-kw", Type: "number", Value: float64(110)},
			{Code: "kubikaza", Type: "number", Value: float64(2)},
			{Code: "transmisija", Type: "enum", Value: "Automatik"},
			{Code: "tip", Type: "enum", Value: "Limuzina"},
			{Code: "pogon", Type: "enum", Value: "Prednji"},
		},
	}
}

func TestAdFromDetailReadsMileageAndSpecs(t *testing.T) {
	ad := adFromDetail(octavia81049682())
	if ad.KM == nil || *ad.KM != 177500 {
		t.Fatalf("km = %v (kilometra-a not read)", ad.KM)
	}
	if ad.PowerKW == nil || *ad.PowerKW != 110 {
		t.Fatalf("kW = %v", ad.PowerKW)
	}
	if ad.Transmission != "Automatik" || ad.Body != "Limuzina" {
		t.Fatalf("transmission=%q body=%q", ad.Transmission, ad.Body)
	}
	if ad.EngineCC == nil || *ad.EngineCC != 2000 {
		t.Fatalf("engine cc = %v", ad.EngineCC)
	}
}
