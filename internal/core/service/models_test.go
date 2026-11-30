package service

import (
	"context"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type modelsProbe struct {
	byBrand map[int][]domain.Model
	calls   int
}

func (m *modelsProbe) Models(_ context.Context, _ int, brandID int) ([]domain.Model, error) {
	m.calls++
	return m.byBrand[brandID], nil
}

func TestDeriveHasModelsProbesBrands(t *testing.T) {
	p := &modelsProbe{byBrand: map[int][]domain.Model{77: {{ID: 1450, Name: "Octavia"}}}}
	brands := []domain.Brand{{ID: 3}, {ID: 77}, {ID: 90}, {ID: 91}}
	if !DeriveHasModels(context.Background(), p, 18, brands) {
		t.Fatal("expected has_models=true when a probed brand has models")
	}
	if p.calls != 2 {
		t.Fatalf("must stop at first brand with models, calls=%d", p.calls)
	}
	p = &modelsProbe{}
	if DeriveHasModels(context.Background(), p, 18, brands) {
		t.Fatal("expected false when no probed brand has models")
	}
	if p.calls != 3 {
		t.Fatalf("must probe at most 3 brands, calls=%d", p.calls)
	}
}
