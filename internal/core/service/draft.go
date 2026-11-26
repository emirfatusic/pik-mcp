package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// ValidateListingDraft performs pre-flight validation of a listing draft against
// PIK title length limits, category rules (brand/model/fee), and required
// category attributes without creating or mutating anything on PIK.
func ValidateListingDraft(ctx context.Context, gateway port.PikGateway, in domain.ListingWriteInput, attrSpecs []string) (domain.DraftValidationResult, error) {
	title := strings.TrimSpace(in.Title)
	titleLen := utf8.RuneCountInString(title)

	res := domain.DraftValidationResult{
		SchemaVersion:  domain.SchemaVersion,
		TitleLength:    titleLen,
		TitleMaxLength: domain.ListingTitleMaxLength,
	}

	addErr := func(field, code, msg string, hints ...string) {
		res.Errors = append(res.Errors, domain.DraftValidationIssue{
			Field:    field,
			Code:     code,
			Severity: "error",
			Message:  msg,
			Hints:    hints,
		})
	}
	addWarn := func(field, code, msg string, hints ...string) {
		res.Warnings = append(res.Warnings, domain.DraftValidationIssue{
			Field:    field,
			Code:     code,
			Severity: "warning",
			Message:  msg,
			Hints:    hints,
		})
	}

	if title == "" {
		addErr("title", "required", "title is required when creating a listing")
	} else if titleLen > domain.ListingTitleMaxLength {
		addErr("title", "max_length", fmt.Sprintf("title is %d characters; PIK rejects titles longer than %d characters (HTTP 422)", titleLen, domain.ListingTitleMaxLength))
	}

	catID := 0
	if in.CategoryID != nil {
		catID = *in.CategoryID
	}
	res.CategoryID = catID
	if catID <= 0 {
		addErr("category_id", "required", "category_id must be a positive category ID")
	}

	if in.ListingType != "" {
		switch strings.ToLower(strings.TrimSpace(in.ListingType)) {
		case domain.ListingTypeSell, domain.ListingTypeBuy, domain.ListingTypeRent:
		default:
			addErr("listing_type", "invalid_enum", fmt.Sprintf("invalid listing_type %q (expected sell, buy, or rent)", in.ListingType))
		}
	}
	if in.State != "" {
		switch strings.ToLower(strings.TrimSpace(in.State)) {
		case domain.StateNew, domain.StateUsed:
		default:
			addErr("state", "invalid_enum", fmt.Sprintf("invalid state %q (expected new or used)", in.State))
		}
	}
	if in.Price != nil && *in.Price < 0 {
		addErr("price", "negative", "price cannot be negative")
	}
	if in.Quantity != nil && *in.Quantity < 0 {
		addErr("quantity", "negative", "quantity cannot be negative")
	}
	for _, attr := range in.Attributes {
		if attr.ID <= 0 {
			addErr("attributes", "invalid_id", fmt.Sprintf("attribute id must be positive, got %d", attr.ID))
		}
	}

	resolved := append([]domain.ListingAttributeInput{}, in.Attributes...)

	// Inspect category metadata (brand/model rules, fees) when available.
	if catID > 0 {
		if dg, ok := gateway.(port.PikDiscoveryGateway); ok {
			cat, err := dg.Category(ctx, catID)
			if err != nil {
				if errors.Is(err, port.ErrNotFound) {
					addErr("category_id", "not_found", fmt.Sprintf("category %d was not found on PIK", catID))
				} else {
					addWarn("category_id", "lookup_failed", fmt.Sprintf("could not load category %d metadata: %v", catID, err))
				}
			} else {
				res.CategoryName = cat.Name
				if cat.BrandRequired && (in.BrandID == nil || *in.BrandID <= 0) {
					addErr("brand_id", "required", fmt.Sprintf("category %q (%d) requires brand_id (call list_brands)", cat.Name, cat.ID))
				}
				if cat.ModelRequired && (in.ModelID == nil || *in.ModelID <= 0) {
					addErr("model_id", "required", fmt.Sprintf("category %q (%d) requires model_id (call list_models)", cat.Name, cat.ID))
				}
				if cat.ShowCondition && strings.TrimSpace(in.State) == "" {
					addWarn("state", "recommended", fmt.Sprintf("category %q (%d) displays item condition; consider setting state='new' or 'used'", cat.Name, cat.ID))
				}
				if cat.ShowPrice && in.Price == nil && (in.PriceByAgreement == nil || !*in.PriceByAgreement) {
					addWarn("price", "recommended", "price is not set (listing will show as 'Po dogovoru' / price on request)")
				}
				if cat.ListingFee > 0 || cat.BaseListingPrice > 0 {
					est := cat.ListingFee
					if cat.BaseListingPrice > est {
						est = cat.BaseListingPrice
					}
					res.Fee = domain.DraftFeeInfo{
						IsPaid:           true,
						ListingFee:       cat.ListingFee,
						BaseListingPrice: cat.BaseListingPrice,
						EstimatedFee:     est,
						Currency:         "KM",
					}
					res.RequiresConfirm = true
					addWarn("category_id", "paid_category", fmt.Sprintf(
						"category %q (%d) is a paid category (listing_fee=%.2f, base_listing_price=%.2f KM); create_listing/publish_listing will require confirm=true",
						cat.Name, cat.ID, cat.ListingFee, cat.BaseListingPrice,
					))
				}
			}
		}

		// Inspect category attributes and resolve CODE:VALUE specs.
		attrs, err := gateway.CategoryAttributes(ctx, catID)
		if err != nil {
			addWarn("attributes", "lookup_failed", fmt.Sprintf("could not load attributes for category %d: %v", catID, err))
		} else {
			attrSet := domain.AttributeSetFor(catID, attrs)
			for _, spec := range domain.SplitAttributeSpecs(attrSpecs) {
				one, specErr := domain.ResolveWriteAttributes(attrSet, []string{spec})
				if specErr != nil {
					var se *domain.SpecError
					if errors.As(specErr, &se) {
						addErr("attrs", "invalid_attribute", se.Error(), se.Hints...)
					} else {
						addErr("attrs", "invalid_attribute", specErr.Error())
					}
					continue
				}
				resolved = append(resolved, one...)
			}

			providedIDs := make(map[int]bool, len(resolved))
			for _, a := range resolved {
				if a.ID > 0 {
					providedIDs[a.ID] = true
				}
			}
			for _, a := range attrs {
				if !a.Required {
					continue
				}
				if !providedIDs[a.ID] {
					d := a.Descriptor()
					hint := domain.RequiredAttributeHint{
						ID:        d.ID,
						Code:      d.Code,
						Name:      d.Name,
						Type:      d.Type,
						InputType: d.InputType,
						Values:    d.Values,
					}
					res.MissingRequiredAttributes = append(res.MissingRequiredAttributes, hint)
					addErr("attributes", "missing_required_attribute", fmt.Sprintf("missing required attribute %q (id=%d, name=%q)", d.Code, d.ID, d.Name))
				}
			}
		}
	} else if len(domain.SplitAttributeSpecs(attrSpecs)) > 0 {
		parsed, err := domain.ParseNumericWriteAttributes(attrSpecs)
		if err != nil {
			addErr("attrs", "invalid_attribute", err.Error())
		} else {
			resolved = append(resolved, parsed...)
		}
	}

	if strings.TrimSpace(in.Description) == "" && strings.TrimSpace(in.ShortDescription) == "" {
		addWarn("description", "empty", "description is empty; adding details improves search visibility and buyer trust")
	}
	if in.CityID == nil || *in.CityID <= 0 {
		addWarn("city_id", "missing", "city_id is not set; PIK listings usually require or benefit from a city_id")
	}

	res.ResolvedAttributes = resolved
	res.Valid = len(res.Errors) == 0
	return res, nil
}
