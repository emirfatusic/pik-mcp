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
)

// ListingsCmd groups authenticated seller write operations on listings.
// Note: `pik listing <id>` remains an alias for `pik show <id>`.
type ListingsCmd struct {
	Create   ListingsCreateCmd   `cmd:"" help:"Create a new listing in DRAFT status."`
	Update   ListingsUpdateCmd   `cmd:"" help:"Update a listing (Note: first PUT on a DRAFT listing automatically publishes it to active)."`
	Publish  ListingsPublishCmd  `cmd:"" help:"Publish a DRAFT listing to active."`
	Delete   ListingsDeleteCmd   `cmd:"" help:"Permanently delete a listing (irreversible; requires --yes or TTY confirmation)."`
	Finish   ListingsFinishCmd   `cmd:"" help:"Mark a listing as sold/finished."`
	Hide     ListingsHideCmd     `cmd:"" help:"Temporarily hide an active listing."`
	Unhide   ListingsUnhideCmd   `cmd:"" help:"Restore a hidden listing."`
	Refresh  ListingsRefreshCmd  `cmd:"" help:"Bump a listing (uses free refresh quota first, then paid)."`
	Image    ListingsImageCmd    `cmd:"" help:"Upload, delete, or set main cover image on a listing."`
	Discount ListingsDiscountCmd `cmd:"" help:"Set or finish a listing discount."`
	Sponsor  ListingsSponsorCmd  `cmd:"" help:"Check sponsorship price or sponsor a listing (spends real OLX credits)."`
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

func (f ListingWriteFlags) buildInput(ctx context.Context, gateway port.OlxGateway) (domain.ListingWriteInput, error) {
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
	JSON              bool `name:"json" help:"Emit JSON output."`
}

func (c *ListingsCreateCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing creation")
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

// ListingsUpdateCmd updates an existing listing.
type ListingsUpdateCmd struct {
	HTTPFlags         `embed:""`
	ListingWriteFlags `embed:""`
	ID                string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON              bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsUpdateCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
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
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsPublishCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "published", c.JSON, func(wg port.OlxWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.PublishListing(ctx, id)
	})
}

// ListingsDeleteCmd permanently deletes a listing.
type ListingsDeleteCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	Yes       bool   `name:"yes" short:"y" help:"Confirm irreversible deletion without interactive prompt."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsDeleteCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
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

// ListingsFinishCmd marks a listing as sold/finished.
type ListingsFinishCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsFinishCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "finished", c.JSON, func(wg port.OlxWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.FinishListing(ctx, id)
	})
}

// ListingsHideCmd hides an active listing.
type ListingsHideCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsHideCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "hidden", c.JSON, func(wg port.OlxWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.HideListing(ctx, id)
	})
}

// ListingsUnhideCmd restores a hidden listing.
type ListingsUnhideCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsUnhideCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "unhidden", c.JSON, func(wg port.OlxWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.UnhideListing(ctx, id)
	})
}

// ListingsRefreshCmd bumps a listing.
type ListingsRefreshCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsRefreshCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "refreshed", c.JSON, func(wg port.OlxWriteGateway, id int) (domain.ListingMutationResult, error) {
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
	ID        string   `arg:"" help:"Listing ID or OLX.ba article URL."`
	Sources   []string `arg:"" help:"Local image paths or http(s):// image URLs."`
	JSON      bool     `name:"json" help:"Emit JSON output."`
}

func (c *ListingsImageUploadCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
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
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	ImageID   string `arg:"" help:"Image ID to delete."`
	Yes       bool   `name:"yes" short:"y" help:"Confirm image deletion without interactive prompt."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsImageDeleteCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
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
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	ImageID   string `arg:"" help:"Image ID to promote to main cover photo."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsImageMainCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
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
	ID        string  `arg:"" help:"Listing ID or OLX.ba article URL."`
	Price     float64 `name:"price" required:"" help:"New final discounted price in KM (not the discount delta)."`
	Days      int     `name:"days" required:"" help:"Discount duration in days: 3, 7, or 30."`
	JSON      bool    `name:"json" help:"Emit JSON output."`
}

func (c *ListingsDiscountSetCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	wg, ok := port.AsWriteGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing discounts")
	}
	id, err := domain.ParseListingID(c.ID)
	if err != nil {
		return err
	}
	res, err := wg.SetDiscount(ctx, id, domain.DiscountRequest{Price: c.Price, Days: c.Days})
	if err != nil {
		return err
	}
	return printMutationResult(out, fmt.Sprintf("discount set (%.2f KM for %d days)", c.Price, c.Days), res, c.JSON)
}

type ListingsDiscountFinishCmd struct {
	HTTPFlags `embed:""`
	ID        string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON      bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsDiscountFinishCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	return runListingIDAction(ctx, gateway, out, c.HTTPFlags, c.ID, "discount finished", c.JSON, func(wg port.OlxWriteGateway, id int) (domain.ListingMutationResult, error) {
		return wg.FinishDiscount(ctx, id)
	})
}

// ListingsSponsorCmd groups dry-run price calculation and paid sponsorship purchase.
type ListingsSponsorCmd struct {
	Price ListingsSponsorPriceCmd `cmd:"" help:"Calculate sponsorship cost breakdown in KM without spending credits."`
	Buy   ListingsSponsorBuyCmd   `cmd:"" help:"Sponsor a listing (spends real OLX credits; checks price first and requires --yes or TTY confirmation)."`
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
	ID           string `arg:"" help:"Listing ID or OLX.ba article URL."`
	JSON         bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsSponsorPriceCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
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
	ID           string `arg:"" help:"Listing ID or OLX.ba article URL."`
	Yes          bool   `name:"yes" short:"y" help:"Confirm spending OLX credits without interactive prompt."`
	JSON         bool   `name:"json" help:"Emit JSON output."`
}

func (c *ListingsSponsorBuyCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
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
	if err := confirmAction(c.Yes, fmt.Sprintf("Sponsor listing %d for %.2f KM of real OLX credits?", id, price.Total)); err != nil {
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
	gateway port.OlxGateway,
	out io.Writer,
	httpFlags HTTPFlags,
	rawID, verb string,
	asJSON bool,
	fn func(port.OlxWriteGateway, int) (domain.ListingMutationResult, error),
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
