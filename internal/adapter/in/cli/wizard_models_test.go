package cli

import (
	"context"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type wizardModelsGateway struct {
	fakeGateway
	models []domain.Model
}

func (g *wizardModelsGateway) Models(context.Context, int, int) ([]domain.Model, error) {
	return g.models, nil
}

func TestWizardOffersModelsWhenFlagsFalse(t *testing.T) {
	gw := &wizardModelsGateway{models: []domain.Model{{ID: 1450, Name: "Octavia"}}}
	brand := 77
	in := domain.ListingWriteInput{BrandID: &brand}
	prompted := false
	prompt := func(string) (string, error) { prompted = true; return "1", nil }
	// PIK reports has_models=false and model_required=false for cars.
	if err := wizardPickModelStep(context.Background(), gw, 18, &in, wizardCategoryRules{}, prompt); err != nil {
		t.Fatal(err)
	}
	if !prompted || in.ModelID == nil || *in.ModelID != 1450 {
		t.Fatalf("model picker not offered: prompted=%v model=%v", prompted, in.ModelID)
	}
}
