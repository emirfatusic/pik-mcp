package service

import (
	"context"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// maxHasModelsProbes bounds how many brands DeriveHasModels asks for models.
const maxHasModelsProbes = 3

// ModelLister is the slice of the gateway DeriveHasModels needs.
type ModelLister interface {
	Models(ctx context.Context, categoryID, brandID int) ([]domain.Model, error)
}

// DeriveHasModels works out whether a category's brands have models by asking
// list_models for the first few brands. PIK reports has_models=false for
// categories (such as Automobili) whose brands do have models, so its flag
// cannot be trusted on its own.
func DeriveHasModels(ctx context.Context, gw ModelLister, categoryID int, brands []domain.Brand) bool {
	for i, b := range brands {
		if i >= maxHasModelsProbes {
			break
		}
		models, err := gw.Models(ctx, categoryID, b.ID)
		if err == nil && len(models) > 0 {
			return true
		}
	}
	return false
}
