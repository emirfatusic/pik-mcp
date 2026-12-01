package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// ListingsCmd groups authenticated seller write operations on listings.
// Note: `pik listing <id>` remains an alias for `pik show <id>`.
type ListingsCmd struct {
	Create       ListingsCreateCmd       `cmd:"" help:"Create a new listing in DRAFT status (pass --interactive for category-guided wizard)."`
	Clone        ListingsCloneCmd        `cmd:"" help:"Duplicate an existing listing into a new draft (optionally overriding fields, copying images, or publishing)."`
	Relist       ListingsRelistCmd       `cmd:"" help:"Relist an expired, finished, inactive, or hidden listing in one step."`
	Update       ListingsUpdateCmd       `cmd:"" help:"Update a listing (Note: first PUT on a DRAFT listing automatically publishes it to active)."`
	Publish      ListingsPublishCmd      `cmd:"" help:"Publish a DRAFT listing to active."`
	Delete       ListingsDeleteCmd       `cmd:"" help:"Permanently delete a listing (irreversible; requires --yes or TTY confirmation)."`
	Finish       ListingsFinishCmd       `cmd:"" help:"Mark a listing as sold/finished."`
	Hide         ListingsHideCmd         `cmd:"" help:"Temporarily hide an active listing."`
	Unhide       ListingsUnhideCmd       `cmd:"" help:"Restore a hidden listing."`
	Refresh      ListingsRefreshCmd      `cmd:"" help:"Bump a listing (uses free refresh quota first, then paid)."`
	AutoRefresh  ListingsAutoRefreshCmd  `cmd:"" name:"auto-refresh" help:"Quota-aware auto-refresh scheduler (strictly within free refresh quota)."`
	Image        ListingsImageCmd        `cmd:"" help:"Upload, delete, or set main cover image on a listing."`
	Discount     ListingsDiscountCmd     `cmd:"" help:"Set or finish a listing discount."`
	Sponsor      ListingsSponsorCmd      `cmd:"" help:"Check sponsorship price or sponsor a listing (spends real PIK credits)."`
	Sync         ListingsSyncCmd         `cmd:"" help:"Synchronize a CSV/JSON/JSONL catalog sheet against your listings by SKU."`
	Stats        ListingsStatsCmd        `cmd:"" help:"Show per-listing engagement analytics (views, platforms, sources, keywords)."`
	PriceSuggest ListingsPriceSuggestCmd `cmd:"" name:"price-suggest" help:"Suggest competitive and fast-sale asking prices using live PIK market benchmarks."`
}

// ListingWriteFlags holds the shared fields for `listings create` and `listings update`.
type ListingWriteFlags struct {
	Title            string   `name:"title" help:"Listing title."`
	CategoryID       int      `name:"category-id" short:"c" help:"Category ID."`
	Description      string   `name:"description" help:"Full listing description."`
	ShortDescription string   `name:"short-description" help:"Short summary description."`
	BrandID          int      `name:"brand-id" help:"Brand ID."`
	ModelID          int      `name:"model-id" help:"Model ID."`
	Price            *float64 `name:"price" help:"Price in KM."`
	PriceByAgreement *bool    `name:"price-by-agreement" help:"Mark price as 'Po dogovoru'."`
	ShowPrice        *bool    `name:"show-price" help:"Show numeric price."`
	ListingType      string   `name:"listing-type" help:"Listing type: sell, buy, or rent."`
	State            string   `name:"state" help:"Condition state: new or used."`
	CityID           int      `name:"city-id" help:"City ID."`
	CantonID         int      `name:"canton-id" help:"Canton ID."`
	CountryID        int      `name:"country-id" help:"Country ID."`
	Address          string   `name:"address" help:"Street or neighborhood address."`
	Quantity         *int     `name:"quantity" help:"Available quantity."`
	SkuNumber        string   `name:"sku" help:"Seller SKU number."`
	Shipping         string   `name:"shipping" help:"Shipping text."`
	FreeDelivery     *bool    `name:"free-delivery" help:"Whether delivery is free."`
	Attr             []string `name:"attr" help:"Attribute filter CODE:VALUE (or ID:VALUE), repeatable."`
	InputJSON        string   `name:"input-json" help:"Path to JSON payload file ('-' reads stdin); CLI flags override fields."`
}

func (f ListingWriteFlags) buildInput(ctx context.Context, gateway port.PikGateway) (domain.ListingWriteInput, error) {
	var in domain.ListingWriteInput
	if path := strings.TrimSpace(f.InputJSON); path != "" {
		var raw []byte
		var err error
		if path == "-" {
			raw, err = io.ReadAll(authStdin)
		} else {
			raw, err = os.ReadFile(path)
		}
		if err != nil {
			return domain.ListingWriteInput{}, fmt.Errorf("reading --input-json: %w", err)
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return domain.ListingWriteInput{}, fmt.Errorf("parsing --input-json: %w", err)
		}
	}

	if strings.TrimSpace(f.Title) != "" {
		in.Title = f.Title
	}
	if f.CategoryID > 0 {
		v := f.CategoryID
		in.CategoryID = &v
	}
	if strings.TrimSpace(f.Description) != "" {
		in.Description = f.Description
	}
	if strings.TrimSpace(f.ShortDescription) != "" {
		in.ShortDescription = f.ShortDescription
	}
	if f.BrandID > 0 {
		v := f.BrandID
		in.BrandID = &v
	}
	if f.ModelID > 0 {
		v := f.ModelID
		in.ModelID = &v
	}
	if f.Price != nil {
		in.Price = f.Price
	}
	if f.PriceByAgreement != nil {
		in.PriceByAgreement = f.PriceByAgreement
	}
	if f.ShowPrice != nil {
		in.ShowPrice = f.ShowPrice
	}
	if strings.TrimSpace(f.ListingType) != "" {
		in.ListingType = f.ListingType
	}
	if strings.TrimSpace(f.State) != "" {
		in.State = f.State
	}
	if f.CityID > 0 {
		v := f.CityID
		in.CityID = &v
	}
	if f.CantonID > 0 {
		v := f.CantonID
		in.CantonID = &v
	}
	if f.CountryID > 0 {
		v := f.CountryID
		in.CountryID = &v
	}
	if strings.TrimSpace(f.Address) != "" {
		in.Address = f.Address
	}
	if f.Quantity != nil {
		in.Quantity = f.Quantity
	}
	if strings.TrimSpace(f.SkuNumber) != "" {
		in.SkuNumber = f.SkuNumber
	}
	if strings.TrimSpace(f.Shipping) != "" {
		in.Shipping = f.Shipping
	}
	if f.FreeDelivery != nil {
		in.FreeDelivery = f.FreeDelivery
	}

	if len(domain.SplitAttributeSpecs(f.Attr)) > 0 {
		catID := 0
		if in.CategoryID != nil {
			catID = *in.CategoryID
		}
		var resolved []domain.ListingAttributeInput
		var err error
		if catID > 0 {
			attrs, loadErr := gateway.CategoryAttributes(ctx, catID)
			if loadErr != nil {
				return domain.ListingWriteInput{}, fmt.Errorf("loading attributes of category %d: %w", catID, loadErr)
			}
			resolved, err = domain.ResolveWriteAttributes(domain.AttributeSetFor(catID, attrs), f.Attr)
		} else {
			resolved, err = domain.ParseNumericWriteAttributes(f.Attr)
		}
		if err != nil {
			return domain.ListingWriteInput{}, err
		}
		in.Attributes = append(in.Attributes, resolved...)
	}
	return in, nil
}

// ListingsCreateCmd creates a new listing in DRAFT status.
type ListingsCreateCmd struct {
	HTTPFlags         `embed:""`
	ListingWriteFlags `embed:""`
	Interactive       bool `name:"interactive" short:"i" help:"Run category-guided interactive listing wizard."`
	JSON              bool `name:"json" help:"Emit JSON output."`
}

func (c *ListingsCreateCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing creation")
	}
	if c.Interactive {
		return c.runInteractive(ctx, gateway, wg, out)
	}
	in, err := c.ListingWriteFlags.buildInput(ctx, gateway)
	if err != nil {
		return err
	}
	res, err := wg.CreateListing(ctx, in)
	if err != nil {
		return err
	}
	return printMutationResult(out, "created", res, c.JSON)
}

// ListingsUpdateCmd updates an existing listing or a batch of listings from CSV/JSONL.
type ListingsUpdateCmd struct {
	HTTPFlags         `embed:""`
	ListingWriteFlags `embed:""`
	BulkFlags         `embed:""`
	ID                string `arg:"" optional:"" help:"Listing ID or PIK article URL."`
	Batch             string `name:"batch" help:"Path to CSV, JSON, or JSONL batch update file."`
	AllowPublish      bool   `name:"allow-publish" help:"Allow updating DRAFT/inactive listings in --batch (PUT auto-publishes them on PIK)."`
	JSON              bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsUpdateCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	if strings.TrimSpace(c.Batch) != "" {
		if strings.TrimSpace(c.ID) != "" {
			return fmt.Errorf("pass either a listing ID or --batch, not both")
		}
		return c.runBatch(ctx, gateway, out)
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("listing ID or --batch file is required")
	}
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing updates")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	in, err := c.ListingWriteFlags.buildInput(ctx, gateway)
	if err != nil {
		return err
	}
	res, err := wg.UpdateListing(ctx, id, in)
	if err != nil {
		return err
	}
	return printMutationResult(out, "updated", res, c.JSON)
}

// ListingsPublishCmd publishes a DRAFT listing.
type ListingsPublishCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or PIK article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsPublishCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "published", c.JSON, func(wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.PublishListing(ctx, id)
	})
}

// ListingsDeleteCmd permanently deletes a listing (or explicit IDs from --ids-file with --yes).
type ListingsDeleteCmd struct {
	HTTPFlags `embed:""`
	BulkFlags `embed:""`
	ID        string `arg:"" optional:"" help:"Listing ID or PIK article URL."`
	IDsFile   string `name:"ids-file" help:"File with one listing ID or URL per line ('-' reads stdin); always requires --yes or TTY confirmation."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsDeleteCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	if strings.TrimSpace(c.IDsFile) != "" {
		if strings.TrimSpace(c.ID) != "" {
			return fmt.Errorf("pass either a listing ID or --ids-file, not both")
		}
		return runBulkLifecycleCommand(ctx, gateway, out, c.HTTPFlags, c.BulkFlags, c.IDsFile, "delete", true, c.JSON)
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("listing ID or --ids-file is required")
	}
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing deletion")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	if err := confirmAction(c.Yes, fmt.Sprintf("Permanently delete listing %d? This cannot be undone.", id)); err != nil {
		return err
	}
	res, err := wg.DeleteListing(ctx, id)
	if err != nil {
		return err
	}
	return printMutationResult(out, "deleted", res, c.JSON)
}

// ListingsFinishCmd marks one or more listings as sold/finished.
type ListingsFinishCmd struct {
	HTTPFlags `embed:""`
	BulkFlags `embed:""`
	ID        string `arg:"" optional:"" help:"Listing ID or PIK article URL."`
	IDsFile   string `name:"ids-file" help:"File with one listing ID or URL per line ('-' reads stdin)."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsFinishCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	if strings.TrimSpace(c.IDsFile) != "" {
		if strings.TrimSpace(c.ID) != "" {
			return fmt.Errorf("pass either a listing ID or --ids-file, not both")
		}
		return runBulkLifecycleCommand(ctx, gateway, out, c.HTTPFlags, c.BulkFlags, c.IDsFile, "finish", false, c.JSON)
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("listing ID or --ids-file is required")
	}
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "finished", c.JSON, func(wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.FinishListing(ctx, id)
	})
}

// ListingsHideCmd hides one or more active listings.
type ListingsHideCmd struct {
	HTTPFlags `embed:""`
	BulkFlags `embed:""`
	ID        string `arg:"" optional:"" help:"Listing ID or PIK article URL."`
	IDsFile   string `name:"ids-file" help:"File with one listing ID or URL per line ('-' reads stdin)."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsHideCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	if strings.TrimSpace(c.IDsFile) != "" {
		if strings.TrimSpace(c.ID) != "" {
			return fmt.Errorf("pass either a listing ID or --ids-file, not both")
		}
		return runBulkLifecycleCommand(ctx, gateway, out, c.HTTPFlags, c.BulkFlags, c.IDsFile, "hide", false, c.JSON)
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("listing ID or --ids-file is required")
	}
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "hidden", c.JSON, func(wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.HideListing(ctx, id)
	})
}

// ListingsUnhideCmd restores one or more hidden listings.
type ListingsUnhideCmd struct {
	HTTPFlags `embed:""`
	BulkFlags `embed:""`
	ID        string `arg:"" optional:"" help:"Listing ID or PIK article URL."`
	IDsFile   string `name:"ids-file" help:"File with one listing ID or URL per line ('-' reads stdin)."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsUnhideCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	if strings.TrimSpace(c.IDsFile) != "" {
		if strings.TrimSpace(c.ID) != "" {
			return fmt.Errorf("pass either a listing ID or --ids-file, not both")
		}
		return runBulkLifecycleCommand(ctx, gateway, out, c.HTTPFlags, c.BulkFlags, c.IDsFile, "unhide", false, c.JSON)
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("listing ID or --ids-file is required")
	}
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "unhidden", c.JSON, func(wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.UnhideListing(ctx, id)
	})
}

// ListingsRefreshCmd bumps one listing or all eligible active listings (--all).
type ListingsRefreshCmd struct {
	HTTPFlags     `embed:""`
	BulkFlags     `embed:""`
	ID            string `arg:"" optional:"" help:"Listing ID or PIK article URL."`
	All           bool   `name:"all" help:"Refresh all eligible active listings oldest-bumped first."`
	FreeOnly      bool   `name:"free-only" default:"true" negatable:"" help:"With --all, strictly cap refreshes at remaining free quota (use --no-free-only to allow paid)."`
	Category      int    `name:"category" help:"With --all, restrict to listings in this category ID."`
	TitleContains string `name:"title-contains" help:"With --all, restrict to listings whose title contains this text."`
	MinAge        string `name:"min-age" help:"With --all, skip listings bumped more recently than this duration (e.g. 24h, 7d)."`
	JSON          bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsRefreshCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	if c.All {
		if strings.TrimSpace(c.ID) != "" {
			return fmt.Errorf("pass either a listing ID or --all, not both")
		}
		return c.runBulk(ctx, gateway, out)
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("listing ID or --all is required")
	}
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "refreshed", c.JSON, func(wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.RefreshListing(ctx, id)
	})
}

// ListingsImageCmd groups image upload, delete, and cover promotion commands.
type ListingsImageCmd struct {
	Upload ListingsImageUploadCmd `cmd:"" help:"Upload local files or http(s) URLs to a listing (max 15 MB per image)."`
	Delete ListingsImageDeleteCmd `cmd:"" help:"Delete an image from a listing (requires --yes or TTY confirmation)."`
	Main   ListingsImageMainCmd   `cmd:"" help:"Set an image as the listing's cover photo."`
}

type ListingsImageUploadCmd struct {
	HTTPFlags `embed:""`
	ID        string   `arg:"" help:"Listing ID or PIK article URL."`
	Sources   []string `arg:"" help:"Local image paths or http(s):// image URLs."`
	JSON      bool     `name:"json" help:"Emit JSON output."`
}

func (c *ListingsImageUploadCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support image uploads")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	res, err := wg.UploadListingImages(ctx, id, c.Sources)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, res)
	}
	fmt.Fprintf(out, "Uploaded %d image(s) to listing %d\n", res.Uploaded, res.ListingID)
	for _, img := range res.Images {
		fmt.Fprintf(out, "  %s\n", img)
	}
	return nil
}

type ListingsImageDeleteCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or PIK article URL."`
	ImageID   string `arg:"" help:"Image ID to delete."`
	Yes       bool   `name:"yes" short:"y" help:"Confirm image deletion without interactive prompt."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsImageDeleteCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support image deletion")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	if err := confirmAction(c.Yes, fmt.Sprintf("Delete image %q from listing %d?", c.ImageID, id)); err != nil {
		return err
	}
	res, err := wg.DeleteListingImage(ctx, id, c.ImageID)
	if err != nil {
		return err
	}
	return printMutationResult(out, "image deleted", res, c.JSON)
}

type ListingsImageMainCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or PIK article URL."`
	ImageID   string `arg:"" help:"Image ID to promote to main cover photo."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsImageMainCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support setting main image")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	res, err := wg.SetMainListingImage(ctx, id, c.ImageID)
	if err != nil {
		return err
	}
	return printMutationResult(out, "main image updated", res, c.JSON)
}

// ListingsDiscountCmd groups discount commands.
type ListingsDiscountCmd struct {
	Set    ListingsDiscountSetCmd    `cmd:"" help:"Set a discounted final price in KM for 3, 7, or 30 days."`
	Finish ListingsDiscountFinishCmd `cmd:"" help:"End an active discount early and restore original price."`
}

type ListingsDiscountSetCmd struct {
	HTTPFlags `embed:""`
	BulkFlags `embed:""`
	ID        string   `arg:"" optional:"" help:"Listing ID or PIK article URL."`
	IDsFile   string   `name:"ids-file" help:"File with one listing ID or URL per line ('-' reads stdin)."`
	Price     *float64 `name:"price" help:"New final discounted price in KM (not the discount delta)."`
	Percent   *float64 `name:"percent" help:"Discount percentage off current price (0-100, e.g. 10 for 10% off)."`
	Days      int      `name:"days" required:"" help:"Discount duration in days: 3, 7, or 30."`
	JSON      bool     `name:"json" help:"Emit JSON output."`
}

func (c *ListingsDiscountSetCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	if strings.TrimSpace(c.IDsFile) != "" {
		if strings.TrimSpace(c.ID) != "" {
			return fmt.Errorf("pass either a listing ID or --ids-file, not both")
		}
		return c.runBulk(ctx, gateway, out)
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("listing ID or --ids-file is required")
	}
	if c.Price == nil && c.Percent == nil {
		return fmt.Errorf("either --price or --percent is required")
	}
	if c.Price != nil && c.Percent != nil {
		return fmt.Errorf("pass either --price or --percent, not both")
	}
	port.Configure(gateway, c.HTTPFlags.options())
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	if c.Percent != nil {
		summary, err := service.BulkDiscount(ctx, gateway, service.BulkDiscountOptions{
			ListingIDs: []int{id},
			Percent:    c.Percent,
			Days:       c.Days,
			DryRun:     c.DryRun,
		})
		if err != nil {
			return err
		}
		return finalizeBulkOutput(out, summary, c.JSON, nil)
	}
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing discounts")
	}
	res, err := wg.SetDiscount(ctx, id, domain.DiscountRequest{Price: *c.Price, Days: c.Days})
	if err != nil {
		return err
	}
	return printMutationResult(out, fmt.Sprintf("discount set (%.2f KM for %d days)", *c.Price, c.Days), res, c.JSON)
}

type ListingsDiscountFinishCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or PIK article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsDiscountFinishCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "discount finished", c.JSON, func(wg port.PikWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.FinishDiscount(ctx, id)
	})
}

// ListingsSponsorCmd groups dry-run price calculation and paid sponsorship purchase.
type ListingsSponsorCmd struct {
	Price ListingsSponsorPriceCmd `cmd:"" help:"Calculate sponsorship cost breakdown in KM without spending credits."`
	Buy   ListingsSponsorBuyCmd   `cmd:"" help:"Sponsor a listing (spends real PIK credits; checks price first and requires --yes or TTY confirmation)."`
}

type SponsorFlags struct {
	Type         int      `name:"type" default:"0" help:"Sponsorship type: 0, 1, or 2."`
	Days         int      `name:"days" required:"" help:"Duration in days: 1, 2, 3, 5, 7, 14, 21, or 30."`
	RefreshEvery int      `name:"refresh-every" default:"0" help:"Auto-refresh interval in hours: 0, 3, 6, 8, or 24."`
	Location     []string `name:"location" help:"Extra placement locations (repeatable, e.g. --location homepage)."`
}

func (f SponsorFlags) toDomain() domain.SponsorPriceRequest {
	return domain.SponsorPriceRequest{
		Type:         f.Type,
		Days:         f.Days,
		RefreshEvery: f.RefreshEvery,
		Locations:    f.Location,
	}
}

type ListingsSponsorPriceCmd struct {
	HTTPFlags    `embed:""`
	SponsorFlags `embed:""`
	ID           string `arg:"" help:"Listing ID or PIK article URL."`
	JSON         bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsSponsorPriceCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAccountGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support sponsorship pricing")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	price, err := ag.SponsorPrice(ctx, id, c.SponsorFlags.toDomain())
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONLine(out, price)
	}
	printSponsorPrice(out, id, price)
	return nil
}

type ListingsSponsorBuyCmd struct {
	HTTPFlags    `embed:""`
	SponsorFlags `embed:""`
	ID           string `arg:"" help:"Listing ID or PIK article URL."`
	Yes          bool   `name:"yes" short:"y" help:"Confirm spending PIK credits without interactive prompt."`
	JSON         bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsSponsorBuyCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, hasAcct := port.AsAccountGateway(gateway)
	wg, hasWrite := port.AsWriteGateway(gateway)
	if !hasAcct || !hasWrite {
		return fmt.Errorf("gateway does not support sponsorship purchase")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	req := c.SponsorFlags.toDomain()
	price, err := ag.SponsorPrice(ctx, id, req)
	if err != nil {
		return err
	}
	if !c.Yes {
		printSponsorPrice(authStderr, id, price)
	}
	if err := confirmAction(c.Yes, fmt.Sprintf("Sponsor listing %d for %.2f KM of real PIK credits?", id, price.Total)); err != nil {
		return err
	}
	res, err := wg.SponsorListing(ctx, id, req)
	if err != nil {
		return err
	}
	return printMutationResult(out, fmt.Sprintf("sponsored (%.2f KM)", price.Total), res, c.JSON)
}

func runListingIDAction(
	ctx context.Context,
	gateway port.PikGateway,
	out io.Writer,
	httpFlags HTTPFlags,
	rawID, verb string,
	asJSON bool,
	fn func(port.PikWriteGateway, int) (domain.ListingMutationResult, error),
) error {
	port.Configure(gateway, httpFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing mutations")
	}
	id, err := domain.ParseListingID(rawID)
	if err != nil {
		return err
	}
	res, err := fn(wg, id)
	if err != nil {
		return err
	}
	return printMutationResult(out, verb, res, asJSON)
}

func printMutationResult(out io.Writer, verb string, res domain.ListingMutationResult, asJSON bool) error {
	if asJSON {
		return writeJSONLine(out, res)
	}
	if res.ID > 0 {
		fmt.Fprintf(out, "Listing %d: %s", res.ID, verb)
	} else {
		fmt.Fprintf(out, "Listing %s", verb)
	}
	if res.Status != "" {
		fmt.Fprintf(out, " (status: %s)", res.Status)
	}
	fmt.Fprintln(out)
	if res.URL != "" {
		fmt.Fprintf(out, "URL: %s\n", res.URL)
	}
	if res.Message != "" {
		fmt.Fprintf(out, "Message: %s\n", res.Message)
	}
	if res.Warning != "" {
		fmt.Fprintf(authStderr, "WARNING: %s\n", res.Warning)
	}
	return nil
}

func printSponsorPrice(out io.Writer, id int, p domain.SponsorPriceBreakdown) {
	fmt.Fprintf(out, "Sponsorship price breakdown for listing %d:\n", id)
	fmt.Fprintf(out, "  Search:    %.2f KM\n", p.Search)
	fmt.Fprintf(out, "  Refresh:   %.2f KM\n", p.Refresh)
	fmt.Fprintf(out, "  Locations: %.2f KM\n", p.Locations)
	fmt.Fprintf(out, "  Extras:    %.2f KM\n", p.Extras)
	fmt.Fprintf(out, "  Total:     %.2f KM\n", p.Total)
}

func confirmAction(yes bool, prompt string) error {
	if yes {
		return nil
	}
	if !isTermFn() {
		return fmt.Errorf("%s Re-run with --yes to confirm in non-interactive mode", prompt)
	}
	fmt.Fprintf(authStderr, "%s [y/N]: ", prompt)
	reader := bufio.NewReader(authStdin)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("reading confirmation: %w", err)
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans != "y" && ans != "yes" {
		return errors.New("cancelled by user")
	}
	return nil
}

// ListingsPriceSuggestCmd benchmarks a listing or synthetic spec against live market ads.
type ListingsPriceSuggestCmd struct {
	HTTPFlags     `embed:""`
	ID            string   `arg:"" optional:"" help:"Draft or active listing ID or PIK URL."`
	Title         string   `name:"title" help:"Listing title (for pre-creation estimates or override)."`
	CategoryID    int      `name:"category-id" short:"c" help:"Category ID."`
	BrandID       int      `name:"brand-id" help:"Brand ID."`
	ModelID       int      `name:"model-id" help:"Model ID."`
	State         string   `name:"state" help:"Condition state: new or used."`
	CantonID      []int    `name:"canton-id" help:"Restrict comparable search to canton IDs."`
	CityID        []int    `name:"city-id" help:"Restrict comparable search to city IDs."`
	Attr          []string `name:"attr" help:"Attribute spec CODE:VALUE (e.g. godiste:2018, stanje:Novogradnja), repeatable."`
	AreaM2        *float64 `name:"area-m2" help:"Real estate area in m2 (scales KM/m2 into KM)."`
	Price         *float64 `name:"price" help:"Target asking price in KM to compare against market."`
	MaxCandidates int      `name:"max-candidates" default:"25" help:"Maximum comparable listings to inspect."`
	MaxPages      int      `name:"max-pages" default:"2" help:"Maximum search pages per benchmark query."`
	JSON          bool     `name:"json" help:"Emit JSON output."`
}

func (c *ListingsPriceSuggestCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	res, err := service.SuggestListingPrice(ctx, gateway, service.PriceSuggestRequest{
		IDOrURL:       c.ID,
		Title:         c.Title,
		CategoryID:    c.CategoryID,
		BrandID:       c.BrandID,
		ModelID:       c.ModelID,
		State:         c.State,
		CantonIDs:     c.CantonID,
		CityIDs:       c.CityID,
		AttrSpecs:     c.Attr,
		AreaM2:        c.AreaM2,
		AskingPrice:   c.Price,
		MaxCandidates: c.MaxCandidates,
		MaxPages:      c.MaxPages,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSONDoc(out, res, true)
	}
	printPriceSuggestion(out, res)
	return nil
}

func printPriceSuggestion(out io.Writer, s domain.PriceSuggestion) {
	heading := s.Title
	if heading == "" && s.ListingID > 0 {
		heading = fmt.Sprintf("Listing #%d", s.ListingID)
	} else if heading == "" {
		heading = fmt.Sprintf("Category #%d", s.CategoryID)
	}
	if s.ListingID > 0 && s.Title != "" {
		fmt.Fprintf(out, "Price suggestion for #%d: %s\n", s.ListingID, s.Title)
	} else {
		fmt.Fprintf(out, "Price suggestion for %s\n", heading)
	}
	if s.BenchmarkQuery != "" {
		fmt.Fprintf(out, "  Benchmark:   %s (%d samples, confidence: %s)\n", s.BenchmarkQuery, s.SampleSize, s.Confidence)
	} else {
		fmt.Fprintf(out, "  Samples:     %d (confidence: %s)\n", s.SampleSize, s.Confidence)
	}
	if s.UnitStats != nil {
		fmt.Fprintf(out, "  KM/m2 range: p25 %.2f · median %.2f · p75 %.2f KM/m2\n", s.UnitStats.P25, s.UnitStats.Median, s.UnitStats.P75)
		if s.FastSalePerM2 != nil && s.CompetitivePerM2 != nil {
			fmt.Fprintf(out, "  Suggested/m2: fast-sale %.2f · competitive %.2f KM/m2\n", *s.FastSalePerM2, *s.CompetitivePerM2)
		}
	}
	if s.Stats != nil {
		fmt.Fprintf(out, "  Market KM:   min %.2f · p25 %.2f · median %.2f · p75 %.2f · max %.2f KM\n",
			s.Stats.Min, s.Stats.P25, s.Stats.Median, s.Stats.P75, s.Stats.Max)
	}
	if s.FastSalePriceKM != nil && s.CompetitivePriceKM != nil {
		fmt.Fprintf(out, "  Fast-sale:   %.2f KM\n", *s.FastSalePriceKM)
		fmt.Fprintf(out, "  Competitive: %.2f KM\n", *s.CompetitivePriceKM)
	}
	if s.Comparison != nil {
		fmt.Fprintf(out, "  Your price:  %.2f KM (%s)\n", s.Comparison.CurrentPriceKM, s.Comparison.Summary)
	} else if s.CurrentPriceKM != nil {
		fmt.Fprintf(out, "  Your price:  %.2f KM\n", *s.CurrentPriceKM)
	}
	for _, note := range s.Notes {
		fmt.Fprintf(out, "  Note:        %s\n", note)
	}
}

// ListingsCloneCmd duplicates an existing listing into a new draft.
type ListingsCloneCmd struct {
	HTTPFlags        `embed:""`
	ID               string   `arg:"" help:"Source listing ID or PIK article URL."`
	Title            string   `name:"title" help:"Override listing title."`
	Price            *float64 `name:"price" help:"Override listing price in KM."`
	Description      string   `name:"description" help:"Override full listing description."`
	ShortDescription string   `name:"short-description" help:"Override short summary description."`
	State            string   `name:"state" help:"Override condition state: new or used."`
	SkuNumber        string   `name:"sku" help:"Override seller SKU number."`
	Attr             []string `name:"attr" help:"Override or add attribute CODE:VALUE (or ID:VALUE), repeatable."`
	CopyImages       bool     `name:"copy-images" help:"Download and re-upload images from the source listing to the new draft."`
	Publish          bool     `name:"publish" help:"Publish the cloned draft immediately after creation (and image copy)."`
	DryRun           bool     `name:"dry-run" help:"Preview mapped ListingWriteInput and estimated category fee without mutating PIK."`
	Yes              bool     `name:"yes" short:"y" help:"Confirm paid-category fee without interactive prompt."`
	JSON             bool     `name:"json" help:"Emit JSON output."`
}

func (c *ListingsCloneCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	sourceID, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	plan, err := service.PlanCloneListing(ctx, gateway, sourceID, service.CloneListingOptions{
		Title:            c.Title,
		Price:            c.Price,
		Description:      c.Description,
		ShortDescription: c.ShortDescription,
		State:            c.State,
		SkuNumber:        c.SkuNumber,
		AttrSpecs:        c.Attr,
		CopyImages:       c.CopyImages,
		Publish:          c.Publish,
		DryRun:           true,
	})
	if err != nil {
		return err
	}
	if c.DryRun {
		return printCloneResult(out, plan, c.JSON)
	}
	if _, ok := port.AsWriteGateway(gateway); !ok {
		return fmt.Errorf("gateway does not support listing creation")
	}
	if plan.Fee.IsPaid {
		prompt := fmt.Sprintf("Clone listing %d into paid category %q (id=%d, estimated fee %.2f KM)?",
			sourceID, plan.CategoryName, plan.CategoryID, plan.Fee.EstimatedFee)
		if err := confirmAction(c.Yes, prompt); err != nil {
			return err
		}
	}
	res, err := service.ExecuteCloneListing(ctx, gateway, plan)
	if err != nil {
		return err
	}
	return printCloneResult(out, res, c.JSON)
}

// ListingsRelistCmd relists an expired, finished, inactive, or hidden listing in one step.
type ListingsRelistCmd struct {
	HTTPFlags  `embed:""`
	ID         string   `arg:"" help:"Expired, finished, inactive, or hidden listing ID or PIK article URL."`
	Title      string   `name:"title" help:"Override listing title when relisting via clone-and-publish."`
	Price      *float64 `name:"price" help:"Override listing price in KM when relisting via clone-and-publish."`
	Attr       []string `name:"attr" help:"Override or add attribute CODE:VALUE (or ID:VALUE), repeatable."`
	CopyImages bool     `name:"copy-images" default:"true" negatable:"" help:"Copy images from source listing when cloning (use --no-copy-images to skip)."`
	DryRun     bool     `name:"dry-run" help:"Preview relist strategy, mapped ListingWriteInput, and estimated category fee without mutating PIK."`
	Yes        bool     `name:"yes" short:"y" help:"Confirm paid-category fee without interactive prompt."`
	JSON       bool     `name:"json" help:"Emit JSON output."`
}

func (c *ListingsRelistCmd) Run(ctx context.Context, gateway port.PikGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	copyImages := c.CopyImages
	plan, err := service.PlanRelistListing(ctx, gateway, id, service.RelistListingOptions{
		Title:      c.Title,
		Price:      c.Price,
		AttrSpecs:  c.Attr,
		CopyImages: &copyImages,
		DryRun:     true,
	})
	if err != nil {
		return err
	}
	if c.DryRun {
		return printRelistResult(out, plan, c.JSON)
	}
	if _, ok := port.AsWriteGateway(gateway); !ok {
		return fmt.Errorf("gateway does not support listing mutations")
	}
	if plan.Fee.IsPaid && plan.Strategy != service.RelistStrategyUnhide {
		prompt := fmt.Sprintf("Relist listing %d (%s) in paid category %q (id=%d, estimated fee %.2f KM)?",
			id, plan.Strategy, plan.CategoryName, plan.CategoryID, plan.Fee.EstimatedFee)
		if err := confirmAction(c.Yes, prompt); err != nil {
			return err
		}
	}
	res, err := service.ExecuteRelistListing(ctx, gateway, plan)
	if err != nil {
		return err
	}
	return printRelistResult(out, res, c.JSON)
}

func printCloneResult(out io.Writer, res service.CloneListingResult, asJSON bool) error {
	if asJSON {
		return writeJSONDoc(out, res, true)
	}
	if res.DryRun {
		fmt.Fprintf(out, "Dry-run clone preview for source listing %d:\n", res.SourceID)
	} else {
		fmt.Fprintf(out, "Cloned listing %d -> %d (status: %s)\n", res.SourceID, res.NewID, res.NewStatus)
		if res.NewURL != "" {
			fmt.Fprintf(out, "  URL:        %s\n", res.NewURL)
		}
	}
	fmt.Fprintf(out, "  Title:      %s\n", res.MappedInput.Title)
	if res.CategoryID > 0 {
		if res.CategoryName != "" {
			fmt.Fprintf(out, "  Category:   %s (%d)\n", res.CategoryName, res.CategoryID)
		} else {
			fmt.Fprintf(out, "  Category:   %d\n", res.CategoryID)
		}
	}
	if res.MappedInput.Price != nil {
		fmt.Fprintf(out, "  Price:      %.2f KM\n", *res.MappedInput.Price)
	} else if res.MappedInput.PriceByAgreement != nil && *res.MappedInput.PriceByAgreement {
		fmt.Fprintf(out, "  Price:      Po dogovoru\n")
	}
	fmt.Fprintf(out, "  Attributes: %d mapped\n", len(res.MappedInput.Attributes))
	if res.Fee.IsPaid {
		fmt.Fprintf(out, "  Est. fee:   %.2f %s (paid category)\n", res.Fee.EstimatedFee, res.Fee.Currency)
	} else {
		fmt.Fprintf(out, "  Est. fee:   0.00 KM (free category)\n")
	}
	if res.DryRun {
		if res.CopyImages {
			fmt.Fprintf(out, "  Images:     %d image(s) will be copied\n", len(res.SourceImages))
		}
		if res.Publish {
			fmt.Fprintf(out, "  Publish:    yes (will publish after draft creation)\n")
		}
	} else if res.ImagesUploaded != nil {
		fmt.Fprintf(out, "  Images:     %d uploaded\n", res.ImagesUploaded.Uploaded)
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(out, "  Warning:    %s\n", w)
	}
	return nil
}

func printRelistResult(out io.Writer, res service.RelistListingResult, asJSON bool) error {
	if asJSON {
		return writeJSONDoc(out, res, true)
	}
	if res.DryRun {
		fmt.Fprintf(out, "Dry-run relist preview for listing %d (status: %s):\n", res.SourceID, res.SourceStatus)
	} else {
		fmt.Fprintf(out, "Relisted listing %d -> %d (strategy: %s, status: %s)\n", res.SourceID, res.ListingID, res.Strategy, res.Status)
		if res.URL != "" {
			fmt.Fprintf(out, "  URL:        %s\n", res.URL)
		}
	}
	fmt.Fprintf(out, "  Strategy:   %s\n", res.Strategy)
	if res.CategoryID > 0 {
		if res.CategoryName != "" {
			fmt.Fprintf(out, "  Category:   %s (%d)\n", res.CategoryName, res.CategoryID)
		} else {
			fmt.Fprintf(out, "  Category:   %d\n", res.CategoryID)
		}
	}
	if res.Fee.IsPaid {
		fmt.Fprintf(out, "  Est. fee:   %.2f %s (paid category)\n", res.Fee.EstimatedFee, res.Fee.Currency)
	} else {
		fmt.Fprintf(out, "  Est. fee:   0.00 KM (free category)\n")
	}
	if res.MappedInput != nil {
		fmt.Fprintf(out, "  Title:      %s\n", res.MappedInput.Title)
		if res.MappedInput.Price != nil {
			fmt.Fprintf(out, "  Price:      %.2f KM\n", *res.MappedInput.Price)
		}
		fmt.Fprintf(out, "  Attributes: %d mapped\n", len(res.MappedInput.Attributes))
		if res.DryRun && res.CopyImages {
			fmt.Fprintf(out, "  Images:     %d image(s) will be copied\n", len(res.SourceImages))
		}
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(out, "  Warning:    %s\n", w)
	}
	return nil
}
