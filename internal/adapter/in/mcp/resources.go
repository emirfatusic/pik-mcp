package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

const (
	jsonResourceMIMEType    = "application/json"
	categoriesResourceURI   = "pik://categories"
	locationsResourceURI    = "pik://locations"
	watchesResourceURI      = "pik://watches"
	watchResourceTemplate   = "pik://watches/{name}"
	watchResourcePrefix     = "pik://watches/"
	meOverviewResourceURI   = "pik://me/overview"
	listingResourceTemplate = "pik://listing/{id}"
	listingResourcePrefix   = "pik://listing/"
)

type locationsResourceOutput struct {
	Countries []domain.Country `json:"countries"`
	Count     int              `json:"count"`
}

type watchesResourceOutput struct {
	SchemaVersion int                `json:"schema_version"`
	Watches       []domain.WatchInfo `json:"watches"`
	Count         int                `json:"count"`
	TotalUnseen   int                `json:"total_unseen"`
}

type watchDetailResourceOutput struct {
	SchemaVersion int                 `json:"schema_version"`
	Watch         domain.WatchInfo    `json:"watch"`
	UnseenEvents  []domain.WatchEvent `json:"unseen_events"`
}

func jsonResourceResult(uri string, payload any) (*mcpsdk.ReadResourceResult, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal resource %s: %w", uri, err)
	}
	return &mcpsdk.ReadResourceResult{
		Contents: []*mcpsdk.ResourceContents{
			{
				URI:      uri,
				MIMEType: jsonResourceMIMEType,
				Text:     string(b),
			},
		},
	}, nil
}

func parseListingResourceURI(uri string) (int, error) {
	if !strings.HasPrefix(uri, listingResourcePrefix) {
		return 0, fmt.Errorf("[INVALID_LISTING_URI] unsupported listing resource URI %q (expected %s)", uri, listingResourceTemplate)
	}
	rawID := strings.TrimPrefix(uri, listingResourcePrefix)
	if rawID == "" || strings.ContainsAny(rawID, "/?#") || strings.TrimSpace(rawID) != rawID {
		return 0, fmt.Errorf("[INVALID_LISTING_ID] invalid listing ID %q in resource URI %q (expected a positive integer)", rawID, uri)
	}
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("[INVALID_LISTING_ID] invalid listing ID %q in resource URI %q (expected a positive integer)", rawID, uri)
	}
	return id, nil
}

func watchResourceURI(name string) string {
	return watchResourcePrefix + url.PathEscape(strings.TrimSpace(name))
}

func parseWatchResourceURI(uri string) (string, error) {
	if !strings.HasPrefix(uri, watchResourcePrefix) {
		return "", fmt.Errorf("[INVALID_WATCH_URI] unsupported watch resource URI %q (expected %s)", uri, watchResourceTemplate)
	}
	rawName := strings.TrimPrefix(uri, watchResourcePrefix)
	if rawName == "" || strings.ContainsAny(rawName, "/?#") {
		return "", fmt.Errorf("[INVALID_WATCH_NAME] invalid watch name %q in resource URI %q", rawName, uri)
	}
	name, err := url.PathUnescape(rawName)
	if err != nil {
		return "", fmt.Errorf("[INVALID_WATCH_NAME] invalid watch name %q in resource URI %q: %w", rawName, uri, err)
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "/?#") {
		return "", fmt.Errorf("[INVALID_WATCH_NAME] invalid watch name %q in resource URI %q", rawName, uri)
	}
	return name, nil
}

func registerDataResources(server *mcpsdk.Server, gateway port.PikGateway) {
	server.AddResource(&mcpsdk.Resource{
		URI:         categoriesResourceURI,
		Name:        "categories",
		Title:       "PIK Categories",
		Description: "Cached PIK category tree JSON with category IDs and nested subcategories.",
		MIMEType:    jsonResourceMIMEType,
	}, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		cats, err := gateway.Categories(ctx)
		if err != nil {
			return nil, formatToolError(err)
		}
		if cats == nil {
			cats = []domain.Category{}
		}
		return jsonResourceResult(req.Params.URI, categoriesOutput{
			Categories: cats,
			Count:      len(cats),
		})
	})

	server.AddResource(&mcpsdk.Resource{
		URI:         locationsResourceURI,
		Name:        "locations",
		Title:       "PIK Locations",
		Description: "Cached PIK countries and cantons JSON with IDs.",
		MIMEType:    jsonResourceMIMEType,
	}, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		countries, err := gateway.Locations(ctx)
		if err != nil {
			return nil, formatToolError(err)
		}
		if countries == nil {
			countries = []domain.Country{}
		}
		return jsonResourceResult(req.Params.URI, locationsResourceOutput{
			Countries: countries,
			Count:     len(countries),
		})
	})

	server.AddResource(&mcpsdk.Resource{
		URI:         watchesResourceURI,
		Name:        "watches",
		Title:       "Saved PIK Watches",
		Description: "Current user's saved PIK search watches and unseen event counts.",
		MIMEType:    jsonResourceMIMEType,
	}, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		var extra *mcpsdk.RequestExtra
		if req != nil {
			extra = req.Extra
		}
		store, err := watchStoreForContext(ctx, extra)
		if err != nil {
			return nil, formatToolError(err)
		}
		list, err := store.List()
		if err != nil {
			return nil, formatToolError(err)
		}
		if list == nil {
			list = []domain.WatchInfo{}
		}
		totalUnseen := 0
		for _, w := range list {
			totalUnseen += w.UnseenCount
		}
		return jsonResourceResult(req.Params.URI, watchesResourceOutput{
			SchemaVersion: domain.SchemaVersion,
			Watches:       list,
			Count:         len(list),
			TotalUnseen:   totalUnseen,
		})
	})

	server.AddResource(&mcpsdk.Resource{
		URI:         meOverviewResourceURI,
		Name:        "me-overview",
		Title:       "Authenticated PIK Account Overview",
		Description: "Authenticated seller account overview combining profile, credits, inventory counts, quotas, and alerts.",
		MIMEType:    jsonResourceMIMEType,
	}, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		overview, err := service.BuildAccountOverview(ctx, gateway, nil)
		if err != nil {
			return nil, formatToolError(err)
		}
		return jsonResourceResult(req.Params.URI, overview)
	})

	server.AddResourceTemplate(&mcpsdk.ResourceTemplate{
		URITemplate: watchResourceTemplate,
		Name:        "watch-detail",
		Title:       "Saved PIK Watch Detail",
		Description: "Single saved PIK search watch summary and unseen events for the current user.",
		MIMEType:    jsonResourceMIMEType,
	}, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		name, err := parseWatchResourceURI(req.Params.URI)
		if err != nil {
			return nil, err
		}
		var extra *mcpsdk.RequestExtra
		if req != nil {
			extra = req.Extra
		}
		store, err := watchStoreForContext(ctx, extra)
		if err != nil {
			return nil, formatToolError(err)
		}
		entry, err := store.Get(name)
		if err != nil {
			return nil, formatToolError(err)
		}
		unseen := entry.UnseenEvents
		if unseen == nil {
			unseen = []domain.WatchEvent{}
		}
		return jsonResourceResult(req.Params.URI, watchDetailResourceOutput{
			SchemaVersion: domain.SchemaVersion,
			Watch:         entry.ToInfo(),
			UnseenEvents:  unseen,
		})
	})

	server.AddResourceTemplate(&mcpsdk.ResourceTemplate{
		URITemplate: listingResourceTemplate,
		Name:        "listing",
		Title:       "PIK Listing Detail",
		Description: "Hydrated detail JSON for a single PIK/OLX listing by numeric ID.",
		MIMEType:    jsonResourceMIMEType,
	}, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		id, err := parseListingResourceURI(req.Params.URI)
		if err != nil {
			return nil, err
		}
		doc, err := runMCPGetListing(ctx, gateway, listingArgs{ID: id})
		if err != nil {
			return nil, formatToolError(err)
		}
		return jsonResourceResult(req.Params.URI, doc)
	})
}
