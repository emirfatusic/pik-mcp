package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

const (
	maxBatchListings     = 10
	batchWorkerLimit     = 4
	batchPerItemTimeout  = 10 * time.Second
)

type listingsBatchArgs struct {
	IDsOrURLs     []string `json:"ids_or_urls,omitempty" jsonschema:"1 to 10 listing IDs or full PIK URLs (e.g. ['79571154', 'https://olx.ba/artikal/laptop-lenovo-79571154'])"`
	IDs           []string `json:"ids,omitempty" jsonschema:"alias for ids_or_urls"`
	Compact       *bool    `json:"compact,omitempty" jsonschema:"omit images, seller medals, and null/empty fields (default true)"`
	Full          bool     `json:"full,omitempty" jsonschema:"return full uncompacted DetailDoc objects"`
	IncludeImages bool     `json:"include_images,omitempty" jsonschema:"include image URL arrays in compact mode (default false to save context)"`
	Fields        []string `json:"fields,omitempty" jsonschema:"optional list of fields to project per listing, e.g. ['id','title','price','description','attributes']"`
	Fresh         *bool    `json:"fresh,omitempty" jsonschema:"bypass local HTTP cache and fetch live details from PIK (default true)"`
}

// BatchListingError describes one failed item in get_listings_batch so partial
// failures never abort the rest of the batch.
type BatchListingError struct {
	Input   string `json:"input"`
	ID      int    `json:"id,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ListingsBatchDocument is the structured response of get_listings_batch.
type ListingsBatchDocument struct {
	SchemaVersion int                 `json:"schema_version"`
	FetchedAt     string              `json:"fetched_at"`
	Results       []any               `json:"results"`
	Errors        []BatchListingError `json:"errors,omitempty"`
	Warnings      []string            `json:"warnings,omitempty"`
}

func classifyBatchError(input string, id int, err error) BatchListingError {
	if errors.Is(err, port.ErrNotFound) {
		return BatchListingError{
			Input:   input,
			ID:      id,
			Code:    "LISTING_NOT_FOUND",
			Message: fmt.Sprintf("Listing #%d was not found or has been removed.", id),
		}
	}
	if errors.Is(err, port.ErrBlocked) {
		return BatchListingError{
			Input:   input,
			ID:      id,
			Code:    "LISTING_NOT_FOUND",
			Message: fmt.Sprintf("Listing #%d is unavailable or requires authentication.", id),
		}
	}
	if errors.Is(err, port.ErrRateLimited) {
		return BatchListingError{
			Input:   input,
			ID:      id,
			Code:    "RATE_LIMITED",
			Message: "PIK API temporarily rate-limited requests. Retry shortly or reduce batch size.",
		}
	}
	var netErr net.Error
	if errors.Is(err, port.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return BatchListingError{
			Input:   input,
			ID:      id,
			Code:    "TIMEOUT",
			Message: fmt.Sprintf("Timed out fetching listing #%d.", id),
		}
	}
	return BatchListingError{
		Input:   input,
		ID:      id,
		Code:    "FETCH_ERROR",
		Message: err.Error(),
	}
}

func runMCPGetListingsBatch(ctx context.Context, gateway port.PikGateway, in listingsBatchArgs) (ListingsBatchDocument, error) {
	inputs := in.IDsOrURLs
	if len(inputs) == 0 && len(in.IDs) > 0 {
		inputs = in.IDs
	}
	if len(inputs) == 0 {
		return ListingsBatchDocument{}, fmt.Errorf("[INVALID_ID_OR_URL] ids_or_urls must contain between 1 and %d listing IDs or URLs", maxBatchListings)
	}
	if len(inputs) > maxBatchListings {
		return ListingsBatchDocument{}, fmt.Errorf("[INVALID_ID_OR_URL] ids_or_urls accepts at most %d items per call (got %d)", maxBatchListings, len(inputs))
	}

	fresh := true
	if in.Fresh != nil {
		fresh = *in.Fresh
	}
	liveCtx, tracker := port.WithFetchTracker(ctx)
	if fresh {
		liveCtx = port.WithNoCache(liveCtx)
	}

	compact := isCompact(in.Compact, in.Full)
	full := !compact
	fields, fieldWarnings := domain.ResolveFields(in.Fields, domain.FieldKindDetail)

	type slot struct {
		result any
		err    *BatchListingError
	}
	slots := make([]slot, len(inputs))

	sem := make(chan struct{}, batchWorkerLimit)
	var wg sync.WaitGroup

	for i, raw := range inputs {
		id, parseErr := domain.ParseListingID(raw)
		if parseErr != nil {
			slots[i].err = &BatchListingError{
				Input:   raw,
				Code:    "INVALID_ID_OR_URL",
				Message: fmt.Sprintf("Could not extract a numeric PIK listing ID from %q. Expected a numeric ID or PIK artikal URL.", raw),
			}
			continue
		}

		wg.Add(1)
		go func(idx int, rawInput string, listingID int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-liveCtx.Done():
				be := classifyBatchError(rawInput, listingID, liveCtx.Err())
				slots[idx].err = &be
				return
			}

			itemCtx, cancel := context.WithTimeout(liveCtx, batchPerItemTimeout)
			defer cancel()

			d, err := gateway.Listing(itemCtx, listingID)
			if err != nil {
				be := classifyBatchError(rawInput, listingID, err)
				slots[idx].err = &be
				return
			}
			service.NormalizeListingAttributeTypes(ctx, gateway, &d)
			doc := domain.NewDetailDoc(d)
			fetchedAt := time.Now().UTC()
			fromCache := false
			if rec, ok := tracker.LatestForSubstring(fmt.Sprintf("/listings/%d", listingID)); ok && !rec.FetchedAt.IsZero() {
				fetchedAt = rec.FetchedAt
				fromCache = rec.FromCache
			}
			doc.StampFetch(fetchedAt, fromCache)

			shaped, shapeErr := domain.CompactDetailDocWithImages(doc, fields, full, in.IncludeImages || full)
			if shapeErr != nil {
				slots[idx].err = &BatchListingError{
					Input:   rawInput,
					ID:      listingID,
					Code:    "SHAPE_ERROR",
					Message: shapeErr.Error(),
				}
				return
			}
			slots[idx].result = shaped
		}(i, raw, id)
	}
	wg.Wait()

	out := ListingsBatchDocument{
		SchemaVersion: domain.SchemaVersion,
		FetchedAt:     time.Now().UTC().Format(time.RFC3339),
		Results:       make([]any, 0, len(slots)),
		Warnings:      fieldWarnings,
	}
	for _, s := range slots {
		if s.err != nil {
			out.Errors = append(out.Errors, *s.err)
		} else if s.result != nil {
			out.Results = append(out.Results, s.result)
		}
	}
	return out, nil
}

func registerBatchTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:  "get_listings_batch",
		Title: "Get multiple listing details in parallel",
		Description: "Fetch full live details for up to 10 PIK listings in parallel in a single call. " +
			"Accepts numeric IDs or full PIK artikal URLs (including slugged URLs). " +
			"Use this instead of calling get_listing repeatedly when inspecting multiple shortlisted candidates. " +
			"Partial failures (removed/not-found listings or invalid URLs) are reported in errors[] without failing the batch.",
		Annotations: readOnlyAnnotations("Get multiple listing details in parallel"),
		Meta:        uiToolMeta(searchGalleryUIURI),
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in listingsBatchArgs) (*mcpsdk.CallToolResult, ListingsBatchDocument, error) {
		doc, err := runMCPGetListingsBatch(ctx, gateway, in)
		if err != nil {
			return nil, ListingsBatchDocument{}, formatToolError(err)
		}
		return nil, doc, nil
	})
}

// resolveLocationName resolves a human-readable city or canton name (e.g.
// "Tuzla", "Sarajevo", "Banja Luka", "Kanton Sarajevo") into a PIK city_id
// or canton_id. Exact normalized matches win over prefix/substring matches.
func resolveLocationName(ctx context.Context, gateway port.PikGateway, raw string) (cityID int, cantonID int, resolved string, err error) {
	want := domain.NormaliseText(raw)
	if want == "" {
		return 0, 0, "", nil
	}
	countries, byID, loadErr := service.LoadCityHierarchy(ctx, gateway)
	if loadErr != nil && len(countries) == 0 && len(byID) == 0 {
		return 0, 0, "", fmt.Errorf("loading locations to resolve %q: %w", raw, loadErr)
	}

	// 1. Exact city name match.
	for _, info := range byID {
		if domain.NormaliseText(info.City.Name) == want {
			return info.City.ID, 0, info.City.Name, nil
		}
	}
	// 2. Exact canton name match.
	for _, co := range countries {
		for _, ca := range co.Cantons {
			if domain.NormaliseText(ca.Name) == want {
				return 0, ca.ID, ca.Name, nil
			}
		}
	}
	// 3. Prefix/contains match on city name (shortest name wins for determinism,
	// e.g. "Sarajevo" -> "Sarajevo" or "Banja Luka").
	var bestCity *domain.City
	for _, info := range byID {
		n := domain.NormaliseText(info.City.Name)
		if strings.HasPrefix(n, want) || strings.Contains(n, want) {
			c := info.City
			if bestCity == nil || len(c.Name) < len(bestCity.Name) || (len(c.Name) == len(bestCity.Name) && c.ID < bestCity.ID) {
				bestCity = &c
			}
		}
	}
	if bestCity != nil {
		return bestCity.ID, 0, bestCity.Name, nil
	}
	// 4. Prefix/contains match on canton name.
	var bestCanton *domain.Canton
	for _, co := range countries {
		for _, ca := range co.Cantons {
			n := domain.NormaliseText(ca.Name)
			if strings.HasPrefix(n, want) || strings.Contains(n, want) {
				c := ca
				if bestCanton == nil || len(c.Name) < len(bestCanton.Name) || (len(c.Name) == len(bestCanton.Name) && c.ID < bestCanton.ID) {
					bestCanton = &c
				}
			}
		}
	}
	if bestCanton != nil {
		return 0, bestCanton.ID, bestCanton.Name, nil
	}
	return 0, 0, "", fmt.Errorf("[UNKNOWN_LOCATION] location %q was not recognized; try a city or canton name (e.g. 'Tuzla', 'Sarajevo', 'Banja Luka') or use list_locations / list_cities", raw)
}

// resolveCategoryName resolves a human-readable category name (e.g. "Laptopi",
// "Automobili", "Stanovi") into a PIK category_id. Exact normalized matches
// win over prefix/contains matches; shortest name breaks ties deterministically.
func resolveCategoryName(ctx context.Context, gateway port.PikGateway, raw string) (int, string, error) {
	want := domain.NormaliseText(raw)
	if want == "" {
		return 0, "", nil
	}
	type candidate struct {
		id   int
		name string
	}
	pickBest := func(list []candidate) (int, string, bool) {
		var exact *candidate
		for i := range list {
			c := list[i]
			if domain.NormaliseText(c.name) == want {
				if exact == nil || c.id < exact.id {
					exact = &c
				}
			}
		}
		if exact != nil {
			return exact.id, exact.name, true
		}
		var best *candidate
		for i := range list {
			c := list[i]
			n := domain.NormaliseText(c.name)
			if strings.HasPrefix(n, want) || strings.Contains(n, want) {
				if best == nil || len(c.name) < len(best.name) || (len(c.name) == len(best.name) && c.id < best.id) {
					best = &c
				}
			}
		}
		if best != nil {
			return best.id, best.name, true
		}
		return 0, "", false
	}

	if dg, ok := gateway.(port.PikDiscoveryGateway); ok {
		if matches, err := dg.FindCategories(ctx, strings.TrimSpace(raw)); err == nil && len(matches) > 0 {
			cands := make([]candidate, 0, len(matches))
			for _, m := range matches {
				if m.ID > 0 {
					cands = append(cands, candidate{id: m.ID, name: m.Name})
				}
			}
			if id, name, ok := pickBest(cands); ok {
				return id, name, nil
			}
		}
	}

	cats, err := gateway.Categories(ctx)
	if err != nil {
		return 0, "", fmt.Errorf("loading categories to resolve %q: %w", raw, err)
	}
	var all []candidate
	var walk func(list []domain.Category)
	walk = func(list []domain.Category) {
		for _, c := range list {
			if c.ID > 0 {
				all = append(all, candidate{id: c.ID, name: c.Name})
			}
			if len(c.SubCategories) > 0 {
				walk(c.SubCategories)
			}
		}
	}
	walk(cats)
	if id, name, ok := pickBest(all); ok {
		return id, name, nil
	}
	return 0, "", fmt.Errorf("[UNKNOWN_CATEGORY] category %q was not recognized; try find_category, suggest_category, or list_categories", raw)
}
