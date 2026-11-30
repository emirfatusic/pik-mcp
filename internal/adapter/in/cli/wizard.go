package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

func (c *ListingsCreateCmd) runInteractive(ctx context.Context, gateway port.PikGateway, wg port.PikWriteGateway, out io.Writer) error {
	if !isTermFn() {
		return errors.New("pik listings create --interactive requires an interactive terminal (TTY)")
	}

	in, err := c.ListingWriteFlags.buildInput(ctx, gateway)
	if err != nil {
		return err
	}

	reader := bufio.NewReader(authStdin)
	promptLine := func(label string) (string, error) {
		fmt.Fprint(authStderr, label)
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return "", io.EOF
		}
		return strings.TrimSpace(line), nil
	}

	fmt.Fprintln(authStderr, "PIK Interactive Listing Wizard (creates DRAFT first)")

	// 1. Title.
	for strings.TrimSpace(in.Title) == "" {
		v, err := promptLine("Title: ")
		if err != nil {
			return fmt.Errorf("reading title: %w", err)
		}
		if v == "" {
			fmt.Fprintln(authStderr, "  Title is required.")
			continue
		}
		in.Title = v
	}

	// 2. Category selection via SuggestCategories / FindCategories.
	var catDetail *domain.CategoryDetail
	if in.CategoryID == nil || *in.CategoryID <= 0 {
		catID, detail, err := wizardPickCategory(ctx, gateway, in.Title, promptLine)
		if err != nil {
			return err
		}
		in.CategoryID = &catID
		catDetail = detail
	} else if dg, ok := gateway.(port.PikDiscoveryGateway); ok {
		if d, err := dg.Category(ctx, *in.CategoryID); err == nil {
			catDetail = &d
		}
	}

	catID := *in.CategoryID
	rules := resolveWizardCategoryRules(catDetail)
	fmt.Fprintf(authStderr, "Category #%d (%s) — price:%v brand_required:%v model_required:%v condition:%v\n",
		catID, rules.Name, rules.ShowPrice, rules.BrandRequired, rules.ModelRequired, rules.ShowCondition)

	// 3. Brand and model according to category rules + Brands meta.
	if in.BrandID == nil && (rules.ShowBrand || rules.BrandRequired) {
		brands, meta, bErr := gateway.Brands(ctx, catID)
		if meta.ModelRequired {
			rules.ModelRequired = true
		}
		if meta.HasModels {
			rules.HasModels = true
		}
		if bErr == nil && len(brands) > 0 {
			brandRequired := rules.BrandRequired || meta.BrandRequired
			brandID, brandName, err := wizardPickBrand(brands, brandRequired, promptLine)
			if err != nil {
				return err
			}
			if brandID > 0 {
				in.BrandID = &brandID
				fmt.Fprintf(authStderr, "  Selected brand: %s (#%d)\n", brandName, brandID)
			}
		} else if rules.BrandRequired || meta.BrandRequired {
			for in.BrandID == nil {
				raw, err := promptLine("Brand ID (required): ")
				if err != nil {
					return err
				}
				if id, convErr := strconv.Atoi(raw); convErr == nil && id > 0 {
					in.BrandID = &id
				} else {
					fmt.Fprintln(authStderr, "  Enter a positive numeric brand ID.")
				}
			}
		}
	}

	if err := wizardPickModelStep(ctx, gateway, catID, &in, rules, promptLine); err != nil {
		return err
	}

	// 4. Listing type & condition.
	if strings.TrimSpace(in.ListingType) == "" {
		for {
			raw, err := promptLine("Listing type [sell/buy/rent] (default: sell): ")
			if err != nil {
				return err
			}
			if raw == "" {
				in.ListingType = domain.ListingTypeSell
				break
			}
			switch strings.ToLower(raw) {
			case domain.ListingTypeSell, domain.ListingTypeBuy, domain.ListingTypeRent:
				in.ListingType = strings.ToLower(raw)
			default:
				fmt.Fprintln(authStderr, "  Expected: sell, buy, or rent.")
				continue
			}
			break
		}
	}

	if strings.TrimSpace(in.State) == "" && rules.ShowCondition {
		for {
			raw, err := promptLine("Condition [new/used] (default: used): ")
			if err != nil {
				return err
			}
			if raw == "" {
				in.State = domain.StateUsed
				break
			}
			switch strings.ToLower(raw) {
			case domain.StateNew, domain.StateUsed:
				in.State = strings.ToLower(raw)
			default:
				fmt.Fprintln(authStderr, "  Expected: new or used.")
				continue
			}
			break
		}
	}

	// 5. Price (honoring show_price).
	if rules.ShowPrice && in.Price == nil && in.PriceByAgreement == nil {
		for {
			raw, err := promptLine("Price in KM (or 'agreement' for Po dogovoru, Enter to skip): ")
			if err != nil {
				return err
			}
			if raw == "" {
				break
			}
			lower := strings.ToLower(raw)
			if lower == "agreement" || lower == "dogovor" || lower == "po dogovoru" {
				t := true
				f := false
				in.PriceByAgreement = &t
				in.ShowPrice = &f
				break
			}
			p, convErr := strconv.ParseFloat(strings.ReplaceAll(raw, ",", "."), 64)
			if convErr != nil || p < 0 {
				fmt.Fprintln(authStderr, "  Enter a non-negative number or 'agreement'.")
				continue
			}
			t := true
			in.Price = &p
			in.ShowPrice = &t
			break
		}
	} else if !rules.ShowPrice && in.ShowPrice == nil {
		f := false
		in.ShowPrice = &f
	}

	// 6. Descriptions & City.
	if strings.TrimSpace(in.ShortDescription) == "" {
		raw, err := promptLine("Short description (optional, Enter to skip): ")
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if raw != "" {
			in.ShortDescription = raw
		}
	}
	if strings.TrimSpace(in.Description) == "" {
		raw, err := promptLine("Description (optional, Enter to skip): ")
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if raw != "" {
			in.Description = raw
		}
	}
	if in.CityID == nil {
		cityID, cityName, err := wizardPickCity(ctx, gateway, promptLine)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if cityID > 0 {
			in.CityID = &cityID
			fmt.Fprintf(authStderr, "  Selected city: %s (#%d)\n", cityName, cityID)
		}
	}

	// 7. Category attributes (required first, then optional).
	attrs, err := gateway.CategoryAttributes(ctx, catID)
	if err == nil && len(attrs) > 0 {
		set := domain.AttributeSetFor(catID, attrs)
		existingIDs := map[int]bool{}
		for _, a := range in.Attributes {
			existingIDs[a.ID] = true
		}
		var optional []domain.AttributeDescriptor
		for _, d := range set.Descriptors {
			if existingIDs[d.ID] {
				continue
			}
			if !d.Required {
				optional = append(optional, d)
				continue
			}
			val, err := wizardPromptAttribute(set, d, true, promptLine)
			if err != nil {
				return err
			}
			if val != nil {
				in.Attributes = append(in.Attributes, *val)
				existingIDs[d.ID] = true
			}
		}

		if len(optional) > 0 {
			ans, err := promptLine(fmt.Sprintf("Fill optional attributes (%d available)? [y/N]: ", len(optional)))
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			if strings.EqualFold(ans, "y") || strings.EqualFold(ans, "yes") {
				for _, d := range optional {
					fmt.Fprintf(authStderr, "  %s (%s)\n", d.Code, d.Name)
				}
				for {
					spec, err := promptLine("Enter attribute CODE:VALUE (or Enter when done): ")
					if err != nil && !errors.Is(err, io.EOF) {
						return err
					}
					if spec == "" || strings.EqualFold(spec, "done") {
						break
					}
					resolved, rErr := domain.ResolveWriteAttributes(set, []string{spec})
					if rErr != nil {
						fmt.Fprintf(authStderr, "  Invalid attribute: %v\n", rErr)
						continue
					}
					in.Attributes = append(in.Attributes, resolved...)
				}
			}
		}
	}

	// 8. Preview & create DRAFT.
	printWizardPreview(authStderr, in)
	confirmDraft, err := promptLine("Create listing as DRAFT? [Y/n]: ")
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if strings.EqualFold(confirmDraft, "n") || strings.EqualFold(confirmDraft, "no") {
		return errors.New("cancelled by user")
	}

	res, err := wg.CreateListing(ctx, in)
	if err != nil {
		return err
	}

	var uploaded *domain.ImageUploadResult
	var published *domain.ListingMutationResult
	if res.ID > 0 {
		fmt.Fprintf(authStderr, "Created DRAFT listing #%d (%s)\n", res.ID, res.URL)
		imgRaw, err := promptLine("Attach images (comma-separated file paths or URLs, Enter to skip): ")
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if imgRaw != "" {
			var sources []string
			for _, part := range strings.Split(imgRaw, ",") {
				if p := strings.TrimSpace(part); p != "" {
					sources = append(sources, p)
				}
			}
			if len(sources) > 0 {
				upRes, upErr := wg.UploadListingImages(ctx, res.ID, sources)
				if upErr != nil {
					fmt.Fprintf(authStderr, "Warning: image upload failed: %v\n", upErr)
				} else {
					uploaded = &upRes
					fmt.Fprintf(authStderr, "Uploaded %d image(s) to draft #%d\n", upRes.Uploaded, res.ID)
				}
			}
		}

		pubAns, err := promptLine(fmt.Sprintf("Publish draft #%d now? [y/N]: ", res.ID))
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if strings.EqualFold(pubAns, "y") || strings.EqualFold(pubAns, "yes") {
			pubRes, pubErr := wg.PublishListing(ctx, res.ID)
			if pubErr != nil {
				return fmt.Errorf("draft #%d created, but publish failed: %w", res.ID, pubErr)
			}
			published = &pubRes
			res = pubRes
		}
	}

	if c.JSON {
		return writeJSONDoc(out, map[string]any{
			"listing":   res,
			"images":    uploaded,
			"published": published != nil,
		}, true)
	}
	verb := "created (DRAFT)"
	if published != nil {
		verb = "created and published"
	}
	return printMutationResult(out, verb, res, false)
}

type wizardCategoryRules struct {
	Name          string
	ShowPrice     bool
	ShowBrand     bool
	BrandRequired bool
	ModelRequired bool
	HasModels     bool
	ShowCondition bool
}

func resolveWizardCategoryRules(d *domain.CategoryDetail) wizardCategoryRules {
	if d == nil {
		return wizardCategoryRules{
			ShowPrice:     true,
			ShowBrand:     true,
			ShowCondition: true,
		}
	}
	name := d.Name
	if name == "" {
		name = fmt.Sprintf("category %d", d.ID)
	}
	return wizardCategoryRules{
		Name:          name,
		ShowPrice:     d.ShowPrice,
		ShowBrand:     d.ShowBrand || d.BrandRequired,
		BrandRequired: d.BrandRequired,
		ModelRequired: d.ModelRequired,
		HasModels:     d.HasModels || d.ModelRequired,
		ShowCondition: d.ShowCondition,
	}
}

type wizardCatOption struct {
	ID    int
	Label string
}

func wizardPickCategory(
	ctx context.Context,
	gateway port.PikGateway,
	defaultKW string,
	promptLine func(string) (string, error),
) (int, *domain.CategoryDetail, error) {
	dg, hasDisc := gateway.(port.PikDiscoveryGateway)
	kw := defaultKW
	for {
		var options []wizardCatOption
		if kw != "" {
			if hasDisc {
				if suggs, err := dg.SuggestCategories(ctx, kw); err == nil {
					for _, s := range suggs {
						lbl := s.Name
						if len(s.ParentCategories) > 0 {
							lbl = strings.Join(append(append([]string{}, s.ParentCategories...), s.Name), " > ")
						}
						options = append(options, wizardCatOption{ID: s.ID, Label: lbl})
					}
				}
				if len(options) == 0 {
					if matches, err := dg.FindCategories(ctx, kw); err == nil {
						for _, m := range matches {
							lbl := m.Path
							if lbl == "" {
								lbl = m.Name
							}
							options = append(options, wizardCatOption{ID: m.ID, Label: lbl})
						}
					}
				}
			}
			if len(options) == 0 {
				if tree, err := gateway.Categories(ctx); err == nil {
					options = searchCategoryTree(tree, kw, 12)
				}
			}
		}

		if len(options) > 0 {
			fmt.Fprintln(authStderr, "Suggested categories:")
			limit := min(len(options), 10)
			for i := 0; i < limit; i++ {
				fmt.Fprintf(authStderr, "  [%d] %s (ID %d)\n", i+1, options[i].Label, options[i].ID)
			}
			raw, err := promptLine(fmt.Sprintf("Select [1-%d], enter category ID (id:N), or new search keyword: ", limit))
			if err != nil {
				return 0, nil, err
			}
			if raw == "" && limit == 1 {
				raw = "1"
			}
			if strings.HasPrefix(strings.ToLower(raw), "id:") {
				if id, convErr := strconv.Atoi(strings.TrimSpace(raw[3:])); convErr == nil && id > 0 {
					return loadPickedCategory(ctx, gateway, id)
				}
			}
			if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 {
				if n <= limit {
					return loadPickedCategory(ctx, gateway, options[n-1].ID)
				}
				return loadPickedCategory(ctx, gateway, n)
			}
			kw = raw
			continue
		}

		raw, err := promptLine(fmt.Sprintf("Category search keyword or ID (default %q): ", kw))
		if err != nil {
			return 0, nil, err
		}
		if raw == "" {
			raw = kw
		}
		if id, convErr := strconv.Atoi(raw); convErr == nil && id > 0 {
			return loadPickedCategory(ctx, gateway, id)
		}
		kw = raw
	}
}

func loadPickedCategory(ctx context.Context, gateway port.PikGateway, catID int) (int, *domain.CategoryDetail, error) {
	if dg, ok := gateway.(port.PikDiscoveryGateway); ok {
		if d, err := dg.Category(ctx, catID); err == nil {
			return catID, &d, nil
		}
	}
	return catID, nil, nil
}

func searchCategoryTree(cats []domain.Category, query string, limit int) []wizardCatOption {
	want := domain.NormaliseText(query)
	var out []wizardCatOption
	var walk func([]domain.Category, []string)
	walk = func(list []domain.Category, path []string) {
		for _, c := range list {
			if len(out) >= limit {
				return
			}
			curPath := append(append([]string{}, path...), c.Name)
			if want == "" || strings.Contains(domain.NormaliseText(c.Name), want) {
				out = append(out, wizardCatOption{ID: c.ID, Label: strings.Join(curPath, " > ")})
			}
			if len(c.SubCategories) > 0 {
				walk(c.SubCategories, curPath)
			}
		}
	}
	walk(cats, nil)
	return out
}

func wizardPickBrand(brands []domain.Brand, required bool, promptLine func(string) (string, error)) (int, string, error) {
	filter := ""
	for {
		matches := filterBrands(brands, filter)
		limit := min(len(matches), 12)
		if limit > 0 {
			fmt.Fprintln(authStderr, "Brands:")
			for i := 0; i < limit; i++ {
				fmt.Fprintf(authStderr, "  [%d] %s (ID %d)\n", i+1, matches[i].Name, matches[i].ID)
			}
		} else {
			fmt.Fprintf(authStderr, "No brands matched %q.\n", filter)
		}
		msg := "Select brand [1-N], name filter, or Enter to skip: "
		if required {
			msg = "Select brand [1-N] or enter name/filter (required): "
		}
		raw, err := promptLine(msg)
		if err != nil {
			return 0, "", err
		}
		if raw == "" {
			if !required {
				return 0, "", nil
			}
			filter = ""
			continue
		}
		if idx, convErr := strconv.Atoi(raw); convErr == nil && idx > 0 {
			if idx <= limit {
				return matches[idx-1].ID, matches[idx-1].Name, nil
			}
			for _, b := range brands {
				if b.ID == idx {
					return b.ID, b.Name, nil
				}
			}
		}
		for _, b := range brands {
			if strings.EqualFold(strings.TrimSpace(b.Name), raw) {
				return b.ID, b.Name, nil
			}
		}
		filter = raw
	}
}

func wizardPickModel(models []domain.Model, required bool, promptLine func(string) (string, error)) (int, string, error) {
	filter := ""
	for {
		matches := filterModels(models, filter)
		limit := min(len(matches), 12)
		if limit > 0 {
			fmt.Fprintln(authStderr, "Models:")
			for i := 0; i < limit; i++ {
				fmt.Fprintf(authStderr, "  [%d] %s (ID %d)\n", i+1, matches[i].Name, matches[i].ID)
			}
		} else {
			fmt.Fprintf(authStderr, "No models matched %q.\n", filter)
		}
		msg := "Select model [1-N], name filter, or Enter to skip: "
		if required {
			msg = "Select model [1-N] or enter name/filter (required): "
		}
		raw, err := promptLine(msg)
		if err != nil {
			return 0, "", err
		}
		if raw == "" {
			if !required {
				return 0, "", nil
			}
			filter = ""
			continue
		}
		if idx, convErr := strconv.Atoi(raw); convErr == nil && idx > 0 {
			if idx <= limit {
				return matches[idx-1].ID, matches[idx-1].Name, nil
			}
			for _, m := range models {
				if m.ID == idx {
					return m.ID, m.Name, nil
				}
			}
		}
		for _, m := range models {
			if strings.EqualFold(strings.TrimSpace(m.Name), raw) {
				return m.ID, m.Name, nil
			}
		}
		filter = raw
	}
}

func filterBrands(brands []domain.Brand, filter string) []domain.Brand {
	want := domain.NormaliseText(filter)
	if want == "" {
		return brands
	}
	var out []domain.Brand
	for _, b := range brands {
		if strings.Contains(domain.NormaliseText(b.Name), want) {
			out = append(out, b)
		}
	}
	return out
}

func filterModels(models []domain.Model, filter string) []domain.Model {
	want := domain.NormaliseText(filter)
	if want == "" {
		return models
	}
	var out []domain.Model
	for _, m := range models {
		if strings.Contains(domain.NormaliseText(m.Name), want) {
			out = append(out, m)
		}
	}
	return out
}

func wizardPickCity(ctx context.Context, gateway port.PikGateway, promptLine func(string) (string, error)) (int, string, error) {
	raw, err := promptLine("City name or ID (optional, Enter to skip): ")
	if err != nil || raw == "" {
		return 0, "", err
	}
	if id, convErr := strconv.Atoi(raw); convErr == nil && id > 0 {
		return id, fmt.Sprintf("city:%d", id), nil
	}
	_, byID, err := service.LoadCityHierarchy(ctx, gateway)
	if err != nil || len(byID) == 0 {
		return 0, "", nil
	}
	want := domain.NormaliseText(raw)
	var matches []service.CityInfo
	for _, info := range byID {
		if strings.Contains(domain.NormaliseText(info.City.Name), want) {
			matches = append(matches, info)
			if len(matches) >= 8 {
				break
			}
		}
	}
	if len(matches) == 0 {
		fmt.Fprintf(authStderr, "  No city matched %q; skipping.\n", raw)
		return 0, "", nil
	}
	if len(matches) == 1 {
		return matches[0].City.ID, matches[0].City.Name, nil
	}
	for i, c := range matches {
		fmt.Fprintf(authStderr, "  [%d] %s (%s, ID %d)\n", i+1, c.City.Name, c.CantonName, c.City.ID)
	}
	pick, err := promptLine("Select city [1-N] (Enter to skip): ")
	if err != nil || pick == "" {
		return 0, "", err
	}
	if idx, convErr := strconv.Atoi(pick); convErr == nil && idx > 0 && idx <= len(matches) {
		return matches[idx-1].City.ID, matches[idx-1].City.Name, nil
	}
	return 0, "", nil
}

func wizardPromptAttribute(
	set domain.AttributeSet,
	d domain.AttributeDescriptor,
	required bool,
	promptLine func(string) (string, error),
) (*domain.ListingAttributeInput, error) {
	hint := ""
	if len(d.Values) > 0 {
		maxShow := min(len(d.Values), 8)
		hint = " [" + strings.Join(d.Values[:maxShow], ", ")
		if len(d.Values) > maxShow {
			hint += ", ..."
		}
		hint += "]"
	} else if d.Min != nil || d.Max != nil {
		hint = " ("
		if d.Min != nil {
			hint += fmt.Sprintf("min %g", *d.Min)
		}
		if d.Min != nil && d.Max != nil {
			hint += ", "
		}
		if d.Max != nil {
			hint += fmt.Sprintf("max %g", *d.Max)
		}
		hint += ")"
	} else if d.Type == "bool" || d.InputType == "checkbox" {
		hint = " [true/false]"
	}
	reqTag := ""
	if required {
		reqTag = " (required)"
	}
	for {
		raw, err := promptLine(fmt.Sprintf("Attribute %s (%s)%s%s: ", d.Name, d.Code, hint, reqTag))
		if err != nil {
			return nil, err
		}
		if raw == "" {
			if !required {
				return nil, nil
			}
			fmt.Fprintln(authStderr, "  This attribute is required.")
			continue
		}
		resolved, rErr := domain.ResolveWriteAttributes(set, []string{d.Code + ":" + raw})
		if rErr != nil {
			fmt.Fprintf(authStderr, "  %v\n", rErr)
			continue
		}
		return &resolved[0], nil
	}
}

func printWizardPreview(w io.Writer, in domain.ListingWriteInput) {
	fmt.Fprintln(w, "\n--- Listing Preview ---")
	fmt.Fprintf(w, "  Title:       %s\n", in.Title)
	if in.CategoryID != nil {
		fmt.Fprintf(w, "  Category ID: %d\n", *in.CategoryID)
	}
	if in.BrandID != nil {
		fmt.Fprintf(w, "  Brand ID:    %d\n", *in.BrandID)
	}
	if in.ModelID != nil {
		fmt.Fprintf(w, "  Model ID:    %d\n", *in.ModelID)
	}
	if in.ListingType != "" {
		fmt.Fprintf(w, "  Type:        %s\n", in.ListingType)
	}
	if in.State != "" {
		fmt.Fprintf(w, "  Condition:   %s\n", in.State)
	}
	if in.PriceByAgreement != nil && *in.PriceByAgreement {
		fmt.Fprintln(w, "  Price:       Po dogovoru")
	} else if in.Price != nil {
		fmt.Fprintf(w, "  Price:       %.2f KM\n", *in.Price)
	}
	if in.CityID != nil {
		fmt.Fprintf(w, "  City ID:     %d\n", *in.CityID)
	}
	if in.Description != "" {
		fmt.Fprintf(w, "  Description: %s\n", in.Description)
	}
	if len(in.Attributes) > 0 {
		fmt.Fprintf(w, "  Attributes:  %d set\n", len(in.Attributes))
	}
	fmt.Fprintln(w, "-----------------------")
}

// wizardPickModelStep offers the model picker whenever a brand is chosen and
// PIK lists models for it. PIK's has_models/model_required flags are false for
// cars even though every car brand has models, so the flags are not consulted
// before asking list_models.
func wizardPickModelStep(ctx context.Context, gateway port.PikGateway, catID int, in *domain.ListingWriteInput, rules wizardCategoryRules, promptLine func(string) (string, error)) error {
	if in.BrandID == nil || *in.BrandID <= 0 || in.ModelID != nil {
		return nil
	}
	models, mErr := gateway.Models(ctx, catID, *in.BrandID)
	if mErr == nil && len(models) > 0 {
		modelID, modelName, err := wizardPickModel(models, rules.ModelRequired, promptLine)
		if err != nil {
			return err
		}
		if modelID > 0 {
			in.ModelID = &modelID
			fmt.Fprintf(authStderr, "  Selected model: %s (#%d)\n", modelName, modelID)
		}
		return nil
	}
	if rules.ModelRequired {
		for in.ModelID == nil {
			raw, err := promptLine("Model ID (required): ")
			if err != nil {
				return err
			}
			if id, convErr := strconv.Atoi(raw); convErr == nil && id > 0 {
				in.ModelID = &id
			} else {
				fmt.Fprintln(authStderr, "  Enter a positive numeric model ID.")
			}
		}
	}
	return nil
}
