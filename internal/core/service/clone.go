package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// CloneListingOptions configures listing duplication and optional overrides.
type CloneListingOptions struct {
	Title            string
	Description      string
	ShortDescription string
	CategoryID       int
	BrandID          int
	ModelID          int
	Price            *float64
	PriceByAgreement *bool
	ShowPrice        *bool
	ListingType      string
	State            string
	CityID           int
	CantonID         int
	CountryID        int
	Address          string
	Quantity         *int
	SkuNumber        string
	Shipping         string
	FreeDelivery     *bool
	Attributes       []domain.ListingAttributeInput
	AttrSpecs        []string
	CopyImages       bool
	Publish          bool
	DryRun           bool
}

// CloneListingResult reports the dry-run preview or executed result of cloning a listing.
type CloneListingResult struct {
	SchemaVersion  int                           `json:"schema_version"`
	DryRun         bool                          `json:"dry_run"`
	SourceID       int                           `json:"source_id"`
	SourceTitle    string                        `json:"source_title,omitempty"`
	SourceStatus   string                        `json:"source_status,omitempty"`
	CategoryID     int                           `json:"category_id,omitempty"`
	CategoryName   string                        `json:"category_name,omitempty"`
	Fee            domain.DraftFeeInfo           `json:"fee"`
	MappedInput    domain.ListingWriteInput      `json:"mapped_input"`
	SourceImages   []string                      `json:"source_images,omitempty"`
	CopyImages     bool                          `json:"copy_images"`
	Publish        bool                          `json:"publish"`
	Created        *domain.ListingMutationResult `json:"created,omitempty"`
	ImagesUploaded *domain.ImageUploadResult     `json:"images_uploaded,omitempty"`
	Published      *domain.ListingMutationResult `json:"published,omitempty"`
	NewID          int                           `json:"new_id,omitempty"`
	NewStatus      string                        `json:"new_status,omitempty"`
	NewURL         string                        `json:"new_url,omitempty"`
	Warnings       []string                      `json:"warnings,omitempty"`
}

// RelistStrategy identifies how RelistListing brings a listing back to active status.
type RelistStrategy string

const (
	RelistStrategyUnhide          RelistStrategy = "unhide"
	RelistStrategyPublish         RelistStrategy = "publish"
	RelistStrategyCloneAndPublish RelistStrategy = "clone_and_publish"
)

// RelistListingOptions configures one-step relisting of an expired, finished,
// inactive, or hidden listing.
type RelistListingOptions struct {
	Title      string
	Price      *float64
	Attributes []domain.ListingAttributeInput
	AttrSpecs  []string
	CopyImages *bool // nil defaults to true
	DryRun     bool
}

// RelistListingResult reports the dry-run preview or executed result of relisting.
type RelistListingResult struct {
	SchemaVersion int                           `json:"schema_version"`
	DryRun        bool                          `json:"dry_run"`
	SourceID      int                           `json:"source_id"`
	SourceTitle   string                        `json:"source_title,omitempty"`
	SourceStatus  string                        `json:"source_status,omitempty"`
	Strategy      RelistStrategy                `json:"strategy"`
	WillPublish   bool                          `json:"will_publish"`
	CategoryID    int                           `json:"category_id,omitempty"`
	CategoryName  string                        `json:"category_name,omitempty"`
	Fee           domain.DraftFeeInfo           `json:"fee"`
	MappedInput   *domain.ListingWriteInput     `json:"mapped_input,omitempty"`
	SourceImages  []string                      `json:"source_images,omitempty"`
	CopyImages    bool                          `json:"copy_images"`
	Clone         *CloneListingResult           `json:"clone,omitempty"`
	Mutation      *domain.ListingMutationResult `json:"mutation,omitempty"`
	ListingID     int                           `json:"listing_id,omitempty"`
	Status        string                        `json:"status,omitempty"`
	URL           string                        `json:"url,omitempty"`
	Warnings      []string                      `json:"warnings,omitempty"`
}

// InspectCategoryFee queries GET /category/:id (when the gateway supports
// PikDiscoveryGateway) and returns the category name and fee breakdown.
func InspectCategoryFee(ctx context.Context, gateway port.PikGateway, categoryID int) (string, domain.DraftFeeInfo) {
	if categoryID <= 0 {
		return "", domain.DraftFeeInfo{}
	}
	dg, ok := gateway.(port.PikDiscoveryGateway)
	if !ok {
		return "", domain.DraftFeeInfo{}
	}
	cat, err := dg.Category(ctx, categoryID)
	if err != nil {
		return "", domain.DraftFeeInfo{}
	}
	fee := domain.DraftFeeInfo{}
	if cat.ListingFee > 0 || cat.BaseListingPrice > 0 {
		est := cat.ListingFee
		if cat.BaseListingPrice > est {
			est = cat.BaseListingPrice
		}
		fee = domain.DraftFeeInfo{
			IsPaid:           true,
			ListingFee:       cat.ListingFee,
			BaseListingPrice: cat.BaseListingPrice,
			EstimatedFee:     est,
			Currency:         "KM",
		}
	}
	return cat.Name, fee
}

// MapListingDetailToWriteInput converts a fetched ListingDetail into a
// ListingWriteInput suitable for POST /listings, preserving scalar fields,
// location, pricing, and declared attributes.
func MapListingDetailToWriteInput(detail domain.ListingDetail) domain.ListingWriteInput {
	in := domain.ListingWriteInput{
		Title:            strings.TrimSpace(detail.Title),
		Description:      detail.Additional.Description,
		ShortDescription: strings.TrimSpace(detail.ShortDescription),
		SkuNumber:        strings.TrimSpace(detail.SkuNumber),
		Shipping:         strings.TrimSpace(detail.Shipping),
	}

	catID := detail.CategoryID
	if catID <= 0 {
		catID = detail.Category.ID
	}
	if catID > 0 {
		v := catID
		in.CategoryID = &v
	}

	if detail.Brand.ID > 0 {
		v := detail.Brand.ID
		in.BrandID = &v
	}

	modelID := detail.ModelID
	if modelID <= 0 {
		modelID = detail.Model.ID
	}
	if modelID > 0 {
		v := modelID
		in.ModelID = &v
	}

	// If the listing currently has an active discount, prefer regular_price
	// so cloning doesn't bake a temporary promotional price into the base price.
	basePrice := detail.Price
	if detail.HasDiscount && detail.RegularPrice != nil && *detail.RegularPrice > 0 {
		basePrice = *detail.RegularPrice
	}
	if detail.PriceByAgreement {
		v := true
		in.PriceByAgreement = &v
	} else if basePrice > 0 {
		v := basePrice
		in.Price = &v
	}
	if detail.ShowPrice || basePrice > 0 {
		v := detail.ShowPrice
		in.ShowPrice = &v
	}

	if lt := strings.ToLower(strings.TrimSpace(detail.ListingType)); lt == domain.ListingTypeSell || lt == domain.ListingTypeBuy || lt == domain.ListingTypeRent {
		in.ListingType = lt
	}
	if st := strings.ToLower(strings.TrimSpace(detail.State)); st == domain.StateNew || st == domain.StateUsed {
		in.State = st
	}

	if city := detail.MainCity(); city != nil {
		if city.ID > 0 {
			v := city.ID
			in.CityID = &v
		}
		if city.CantonID > 0 {
			v := city.CantonID
			in.CantonID = &v
		}
	} else if detail.User.Location != nil {
		if detail.User.Location.ID > 0 {
			v := detail.User.Location.ID
			in.CityID = &v
		}
		if detail.User.Location.CantonID > 0 {
			v := detail.User.Location.CantonID
			in.CantonID = &v
		}
	}

	if detail.Quantity > 0 {
		v := detail.Quantity
		in.Quantity = &v
	}
	if detail.FreeDelivery {
		v := true
		in.FreeDelivery = &v
	}

	in.Attributes = mapDetailAttributes(detail.Attributes)
	return in
}

func mapDetailAttributes(attrs []domain.Attribute) []domain.ListingAttributeInput {
	if len(attrs) == 0 {
		return nil
	}
	out := make([]domain.ListingAttributeInput, 0, len(attrs))
	seen := make(map[int]int, len(attrs))
	for _, a := range attrs {
		if a.ID <= 0 || a.Value == nil {
			continue
		}
		val, keep := normalizeClonedAttributeValue(a)
		if !keep {
			continue
		}
		if idx, exists := seen[a.ID]; exists {
			out[idx].Value = val
		} else {
			seen[a.ID] = len(out)
			out = append(out, domain.ListingAttributeInput{ID: a.ID, Value: val})
		}
	}
	return out
}

func normalizeClonedAttributeValue(a domain.Attribute) (any, bool) {
	isBool := a.Type == "bool" || a.Type == "checkbox"
	switch v := a.Value.(type) {
	case bool:
		if v {
			return true, true
		}
		// PIK emits false for undeclared equipment checkboxes.
		return nil, false
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil, false
		}
		ls := strings.ToLower(s)
		if isBool {
			switch ls {
			case "true", "1", "da", "yes":
				return true, true
			case "false", "0", "ne", "no":
				return nil, false
			}
		} else if ls == "false" {
			return nil, false
		}
		if a.Type == "number" {
			if f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64); err == nil {
				if f == float64(int64(f)) {
					return int64(f), true
				}
				return f, true
			}
		}
		return s, true
	case float64:
		if isBool {
			if v == 1 {
				return true, true
			}
			return nil, false
		}
		if v == float64(int64(v)) {
			return int64(v), true
		}
		return v, true
	case int:
		if isBool {
			if v == 1 {
				return true, true
			}
			return nil, false
		}
		return v, true
	case int64:
		if isBool {
			if v == 1 {
				return true, true
			}
			return nil, false
		}
		return v, true
	default:
		return v, true
	}
}

func mergeWriteAttributes(base, overrides []domain.ListingAttributeInput) []domain.ListingAttributeInput {
	if len(overrides) == 0 {
		return base
	}
	out := make([]domain.ListingAttributeInput, len(base))
	copy(out, base)
	byID := make(map[int]int, len(out))
	for i, a := range out {
		byID[a.ID] = i
	}
	for _, ov := range overrides {
		if idx, exists := byID[ov.ID]; exists {
			out[idx].Value = ov.Value
		} else {
			byID[ov.ID] = len(out)
			out = append(out, ov)
		}
	}
	return out
}

// PlanCloneListing fetches sourceID, resolves category metadata/fees, maps the
// listing into a ListingWriteInput with overrides applied, and validates it
// without mutating PIK.
func PlanCloneListing(ctx context.Context, gateway port.PikGateway, sourceID int, opts CloneListingOptions) (CloneListingResult, error) {
	if sourceID <= 0 {
		return CloneListingResult{}, fmt.Errorf("source listing id must be positive")
	}
	detail, err := gateway.Listing(ctx, sourceID)
	if err != nil {
		return CloneListingResult{}, fmt.Errorf("fetch source listing %d: %w", sourceID, err)
	}

	targetCatID := opts.CategoryID
	if targetCatID <= 0 {
		targetCatID = detail.CategoryID
		if targetCatID <= 0 {
			targetCatID = detail.Category.ID
		}
	}

	var attrSet domain.AttributeSet
	var hasAttrSet bool
	if targetCatID > 0 {
		if catAttrs, attrErr := gateway.CategoryAttributes(ctx, targetCatID); attrErr == nil && len(catAttrs) > 0 {
			attrSet = domain.AttributeSetFor(targetCatID, catAttrs)
			hasAttrSet = true
			detail.ApplyAttributeSet(attrSet)
		}
	}

	mapped := MapListingDetailToWriteInput(detail)

	// Apply explicit overrides.
	if strings.TrimSpace(opts.Title) != "" {
		mapped.Title = strings.TrimSpace(opts.Title)
	}
	if strings.TrimSpace(opts.Description) != "" {
		mapped.Description = opts.Description
	}
	if strings.TrimSpace(opts.ShortDescription) != "" {
		mapped.ShortDescription = strings.TrimSpace(opts.ShortDescription)
	}
	if opts.CategoryID > 0 {
		v := opts.CategoryID
		mapped.CategoryID = &v
	}
	if opts.BrandID > 0 {
		v := opts.BrandID
		mapped.BrandID = &v
	}
	if opts.ModelID > 0 {
		v := opts.ModelID
		mapped.ModelID = &v
	}
	if opts.Price != nil {
		v := *opts.Price
		mapped.Price = &v
		if opts.PriceByAgreement == nil {
			f := false
			mapped.PriceByAgreement = &f
		}
		if opts.ShowPrice == nil && v > 0 {
			t := true
			mapped.ShowPrice = &t
		}
	}
	if opts.PriceByAgreement != nil {
		v := *opts.PriceByAgreement
		mapped.PriceByAgreement = &v
	}
	if opts.ShowPrice != nil {
		v := *opts.ShowPrice
		mapped.ShowPrice = &v
	}
	if strings.TrimSpace(opts.ListingType) != "" {
		mapped.ListingType = strings.TrimSpace(opts.ListingType)
	}
	if strings.TrimSpace(opts.State) != "" {
		mapped.State = strings.TrimSpace(opts.State)
	}
	if opts.CityID > 0 {
		v := opts.CityID
		mapped.CityID = &v
	}
	if opts.CantonID > 0 {
		v := opts.CantonID
		mapped.CantonID = &v
	}
	if opts.CountryID > 0 {
		v := opts.CountryID
		mapped.CountryID = &v
	}
	if strings.TrimSpace(opts.Address) != "" {
		mapped.Address = strings.TrimSpace(opts.Address)
	}
	if opts.Quantity != nil {
		v := *opts.Quantity
		mapped.Quantity = &v
	}
	if strings.TrimSpace(opts.SkuNumber) != "" {
		mapped.SkuNumber = strings.TrimSpace(opts.SkuNumber)
	}
	if strings.TrimSpace(opts.Shipping) != "" {
		mapped.Shipping = strings.TrimSpace(opts.Shipping)
	}
	if opts.FreeDelivery != nil {
		v := *opts.FreeDelivery
		mapped.FreeDelivery = &v
	}

	// Merge raw attribute overrides, then CODE:VALUE spec overrides.
	if len(opts.Attributes) > 0 {
		mapped.Attributes = mergeWriteAttributes(mapped.Attributes, opts.Attributes)
	}
	if len(domain.SplitAttributeSpecs(opts.AttrSpecs)) > 0 {
		var resolved []domain.ListingAttributeInput
		var resolveErr error
		if hasAttrSet {
			resolved, resolveErr = domain.ResolveWriteAttributes(attrSet, opts.AttrSpecs)
		} else {
			resolved, resolveErr = domain.ParseNumericWriteAttributes(opts.AttrSpecs)
		}
		if resolveErr != nil {
			return CloneListingResult{}, resolveErr
		}
		mapped.Attributes = mergeWriteAttributes(mapped.Attributes, resolved)
	}

	if err := mapped.ValidateCreate(); err != nil {
		return CloneListingResult{}, err
	}

	catName, fee := InspectCategoryFee(ctx, gateway, targetCatID)
	if catName == "" {
		catName = detail.Category.Name
	}

	var warnings []string
	if titleLen := utf8.RuneCountInString(mapped.Title); titleLen > domain.ListingTitleMaxLength {
		warnings = append(warnings, fmt.Sprintf("title is %d characters; PIK rejects titles longer than %d characters", titleLen, domain.ListingTitleMaxLength))
	}
	if opts.CopyImages && len(detail.Images) == 0 {
		warnings = append(warnings, "source listing has no images to copy")
	}
	if fee.IsPaid {
		warnings = append(warnings, fmt.Sprintf("category %q (id=%d) is a paid category (estimated fee %.2f KM)", catName, targetCatID, fee.EstimatedFee))
	}

	return CloneListingResult{
		SchemaVersion: domain.SchemaVersion,
		DryRun:        true,
		SourceID:      sourceID,
		SourceTitle:   detail.Title,
		SourceStatus:  detail.Status,
		CategoryID:    targetCatID,
		CategoryName:  catName,
		Fee:           fee,
		MappedInput:   mapped,
		SourceImages:  append([]string(nil), detail.Images...),
		CopyImages:    opts.CopyImages,
		Publish:       opts.Publish,
		Warnings:      warnings,
	}, nil
}

// ExecuteCloneListing executes a previously planned clone: creates the draft,
// optionally re-uploads source images, and optionally publishes the listing.
func ExecuteCloneListing(ctx context.Context, gateway port.PikGateway, plan CloneListingResult) (CloneListingResult, error) {
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return plan, fmt.Errorf("gateway does not support listing creation")
	}

	res := plan
	res.DryRun = false

	created, err := wg.CreateListing(ctx, plan.MappedInput)
	if err != nil {
		return res, err
	}
	res.Created = &created
	res.NewID = created.ID
	res.NewStatus = created.Status
	if res.NewStatus == "" {
		res.NewStatus = "draft"
	}
	res.NewURL = created.URL
	if res.NewURL == "" && res.NewID > 0 {
		res.NewURL = fmt.Sprintf("https://olx.ba/artikal/%d", res.NewID)
	}

	if plan.CopyImages && len(plan.SourceImages) > 0 && res.NewID > 0 {
		uploaded, upErr := wg.UploadListingImages(ctx, res.NewID, plan.SourceImages)
		if upErr != nil {
			return res, fmt.Errorf("created draft %d but copying %d image(s) failed: %w", res.NewID, len(plan.SourceImages), upErr)
		}
		res.ImagesUploaded = &uploaded
	}

	if plan.Publish && res.NewID > 0 {
		pub, pubErr := wg.PublishListing(ctx, res.NewID)
		if pubErr != nil {
			return res, fmt.Errorf("created draft %d but publish failed: %w", res.NewID, pubErr)
		}
		res.Published = &pub
		if pub.Status != "" {
			res.NewStatus = pub.Status
		} else {
			res.NewStatus = "active"
		}
		if pub.URL != "" {
			res.NewURL = pub.URL
		}
	}

	return res, nil
}

// CloneListing duplicates an existing listing into a new draft (with optional
// overrides, image copy, and immediate publish). When opts.DryRun is true, it
// returns the mapped ListingWriteInput and estimated category fee without
// mutating PIK.
func CloneListing(ctx context.Context, gateway port.PikGateway, sourceID int, opts CloneListingOptions) (CloneListingResult, error) {
	plan, err := PlanCloneListing(ctx, gateway, sourceID, opts)
	if err != nil {
		return CloneListingResult{}, err
	}
	if opts.DryRun {
		return plan, nil
	}
	return ExecuteCloneListing(ctx, gateway, plan)
}

// PlanRelistListing inspects an existing listing's status and category fee and
// determines the appropriate relist strategy (unhide, publish, or
// clone_and_publish) without mutating PIK.
func PlanRelistListing(ctx context.Context, gateway port.PikGateway, id int, opts RelistListingOptions) (RelistListingResult, error) {
	if id <= 0 {
		return RelistListingResult{}, fmt.Errorf("listing id must be positive")
	}
	detail, err := gateway.Listing(ctx, id)
	if err != nil {
		return RelistListingResult{}, fmt.Errorf("fetch listing %d: %w", id, err)
	}

	status := strings.ToLower(strings.TrimSpace(detail.Status))
	if status == "active" {
		return RelistListingResult{}, fmt.Errorf("listing %d is already active; use refresh to bump it or clone to duplicate it", id)
	}

	hasOverrides := strings.TrimSpace(opts.Title) != "" ||
		opts.Price != nil ||
		len(opts.Attributes) > 0 ||
		len(domain.SplitAttributeSpecs(opts.AttrSpecs)) > 0

	copyImages := true
	if opts.CopyImages != nil {
		copyImages = *opts.CopyImages
	}

	catID := detail.CategoryID
	if catID <= 0 {
		catID = detail.Category.ID
	}
	catName, fee := InspectCategoryFee(ctx, gateway, catID)
	if catName == "" {
		catName = detail.Category.Name
	}

	if !hasOverrides && status == "hidden" {
		return RelistListingResult{
			SchemaVersion: domain.SchemaVersion,
			DryRun:        true,
			SourceID:      id,
			SourceTitle:   detail.Title,
			SourceStatus:  detail.Status,
			Strategy:      RelistStrategyUnhide,
			WillPublish:   false,
			CategoryID:    catID,
			CategoryName:  catName,
			Fee:           fee,
			SourceImages:  append([]string(nil), detail.Images...),
			CopyImages:    false,
			ListingID:     id,
			URL:           detail.URL(),
		}, nil
	}

	if !hasOverrides && (status == "draft" || status == "inactive") {
		var warnings []string
		if fee.IsPaid {
			warnings = append(warnings, fmt.Sprintf("category %q (id=%d) is a paid category (estimated fee %.2f KM)", catName, catID, fee.EstimatedFee))
		}
		return RelistListingResult{
			SchemaVersion: domain.SchemaVersion,
			DryRun:        true,
			SourceID:      id,
			SourceTitle:   detail.Title,
			SourceStatus:  detail.Status,
			Strategy:      RelistStrategyPublish,
			WillPublish:   true,
			CategoryID:    catID,
			CategoryName:  catName,
			Fee:           fee,
			SourceImages:  append([]string(nil), detail.Images...),
			CopyImages:    false,
			ListingID:     id,
			URL:           detail.URL(),
			Warnings:      warnings,
		}, nil
	}

	// Expired, finished, sold, or relist with overrides -> clone-and-publish.
	clonePlan, err := PlanCloneListing(ctx, gateway, id, CloneListingOptions{
		Title:      opts.Title,
		Price:      opts.Price,
		Attributes: opts.Attributes,
		AttrSpecs:  opts.AttrSpecs,
		CopyImages: copyImages,
		Publish:    true,
		DryRun:     true,
	})
	if err != nil {
		return RelistListingResult{}, err
	}
	mapped := clonePlan.MappedInput
	return RelistListingResult{
		SchemaVersion: domain.SchemaVersion,
		DryRun:        true,
		SourceID:      id,
		SourceTitle:   clonePlan.SourceTitle,
		SourceStatus:  clonePlan.SourceStatus,
		Strategy:      RelistStrategyCloneAndPublish,
		WillPublish:   true,
		CategoryID:    clonePlan.CategoryID,
		CategoryName:  clonePlan.CategoryName,
		Fee:           clonePlan.Fee,
		MappedInput:   &mapped,
		SourceImages:  clonePlan.SourceImages,
		CopyImages:    clonePlan.CopyImages,
		Clone:         &clonePlan,
		Warnings:      clonePlan.Warnings,
	}, nil
}

// ExecuteRelistListing executes a previously planned relist operation.
func ExecuteRelistListing(ctx context.Context, gateway port.PikGateway, plan RelistListingResult) (RelistListingResult, error) {
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return plan, fmt.Errorf("gateway does not support listing mutations")
	}

	res := plan
	res.DryRun = false

	switch plan.Strategy {
	case RelistStrategyUnhide:
		mut, err := wg.UnhideListing(ctx, plan.SourceID)
		if err != nil {
			return res, err
		}
		res.Mutation = &mut
		res.ListingID = mut.ID
		if res.ListingID <= 0 {
			res.ListingID = plan.SourceID
		}
		res.Status = mut.Status
		if res.Status == "" {
			res.Status = "active"
		}
		if mut.URL != "" {
			res.URL = mut.URL
		}
		return res, nil

	case RelistStrategyPublish:
		mut, err := wg.PublishListing(ctx, plan.SourceID)
		if err != nil {
			return res, err
		}
		res.Mutation = &mut
		res.ListingID = mut.ID
		if res.ListingID <= 0 {
			res.ListingID = plan.SourceID
		}
		res.Status = mut.Status
		if res.Status == "" {
			res.Status = "active"
		}
		if mut.URL != "" {
			res.URL = mut.URL
		}
		return res, nil

	case RelistStrategyCloneAndPublish:
		if plan.Clone == nil {
			return res, fmt.Errorf("internal error: missing clone plan for relist")
		}
		cloneRes, err := ExecuteCloneListing(ctx, gateway, *plan.Clone)
		res.Clone = &cloneRes
		res.ListingID = cloneRes.NewID
		res.Status = cloneRes.NewStatus
		res.URL = cloneRes.NewURL
		if err != nil {
			return res, err
		}
		return res, nil

	default:
		return res, fmt.Errorf("unsupported relist strategy %q", plan.Strategy)
	}
}

// RelistListing relists an expired, finished, inactive, or hidden listing in
// one step, using unhide/publish when possible or falling back to
// clone-and-publish with paid-category fee inspection.
func RelistListing(ctx context.Context, gateway port.PikGateway, id int, opts RelistListingOptions) (RelistListingResult, error) {
	plan, err := PlanRelistListing(ctx, gateway, id, opts)
	if err != nil {
		return RelistListingResult{}, err
	}
	if opts.DryRun {
		return plan, nil
	}
	return ExecuteRelistListing(ctx, gateway, plan)
}
