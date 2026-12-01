package mcp

import (
	"context"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type listFavoritesArgs struct {
	Page     int      `json:"page,omitempty" jsonschema:"result page, 1-based (default 1)"`
	AllPages bool     `json:"all_pages,omitempty" jsonschema:"fetch multiple pages (bounded by max_pages)"`
	MaxPages int      `json:"max_pages,omitempty" jsonschema:"page bound for all_pages (default 10, max 50)"`
	Fields   []string `json:"fields,omitempty" jsonschema:"optional list of fields to project per item"`
	Compact  *bool    `json:"compact,omitempty" jsonschema:"omit null/empty fields and image URL arrays (default true; set false or full=true for full schema)"`
	Full     bool     `json:"full,omitempty" jsonschema:"return full uncompacted items including null fields and image URLs"`
}

type listFollowedSellersArgs struct {
	Page int `json:"page,omitempty" jsonschema:"result page, 1-based (default 1)"`
}

type favoriteListingArgs struct {
	ListingID int    `json:"listing_id,omitempty" jsonschema:"listing ID to save or remove"`
	IDOrURL   string `json:"id_or_url,omitempty" jsonschema:"alternative listing ID or OLX.ba listing URL"`
}

func (a favoriteListingArgs) resolveID() (int, error) {
	if a.ListingID > 0 {
		return a.ListingID, nil
	}
	if strings.TrimSpace(a.IDOrURL) != "" {
		return domain.ParseListingID(a.IDOrURL)
	}
	return 0, fmt.Errorf("listing_id or id_or_url is required")
}

type followSellerArgs struct {
	Username string `json:"username" jsonschema:"seller username or numeric user ID"`
}

func registerFavoritesReadTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_favorites",
		Title:       "List saved OLX.ba favorite listings",
		Description: "List the authenticated user's native OLX.ba saved/bookmarked listings (spašeni oglasi) as a paginated schema-v1 SearchDocument with field projection and compact/full shaping.",
		Annotations: readOnlyAnnotations("List saved OLX.ba favorite listings"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in listFavoritesArgs) (*mcpsdk.CallToolResult, any, error) {
		fg, ok := port.AsFavoritesGateway(gateway)
		if !ok {
			return nil, nil, fmt.Errorf("gateway does not support favorites")
		}
		return runWithAuth(ctx, gateway, req, func(c context.Context) (any, error) {
			doc, err := fetchPagedListings(c, gateway, in.Page, in.AllPages, in.MaxPages, func(p int) (domain.SearchResult, error) {
				return fg.SavedListings(c, p)
			}, domain.FilterReport{Name: "collection", Value: "saved_listings", Kind: "enum", Source: domain.FilterServer, Applied: true})
			if err != nil {
				return nil, err
			}
			return domain.ShapeSearchDocument(doc, domain.SplitFieldsSlice(in.Fields), isCompact(in.Compact, in.Full))
		})
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_followed_sellers",
		Title:       "List followed OLX.ba sellers",
		Description: "List sellers and shops followed/saved by the authenticated OLX.ba user (spašeni korisnici).",
		Annotations: readOnlyAnnotations("List followed OLX.ba sellers"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in listFollowedSellersArgs) (*mcpsdk.CallToolResult, domain.FollowedSellersPage, error) {
		fg, ok := port.AsFavoritesGateway(gateway)
		if !ok {
			return nil, domain.FollowedSellersPage{}, fmt.Errorf("gateway does not support followed sellers")
		}
		return runWithAuth(ctx, gateway, req, func(c context.Context) (domain.FollowedSellersPage, error) {
			return fg.FollowedSellers(c, in.Page)
		})
	})
}

func registerFavoritesWriteTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "save_favorite",
		Title:       "Save an OLX.ba listing to favorites",
		Description: "Bookmark/save an OLX.ba listing to the authenticated user's native favorites (idempotent). Requires --enable-writes and OAuth write scope.",
		Annotations: writeIdempotentAnnotations("Save an OLX.ba listing to favorites"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in favoriteListingArgs) (*mcpsdk.CallToolResult, domain.FavoriteMutationResult, error) {
		fg, ok := port.AsFavoritesGateway(gateway)
		if !ok {
			return nil, domain.FavoriteMutationResult{}, fmt.Errorf("gateway does not support favorites")
		}
		var listingID int
		return runWriteTool(ctx, gateway, req, "save_favorite", in.ListingID, func(meta *writeAuditMeta) error {
			id, err := in.resolveID()
			if err != nil {
				return err
			}
			listingID = id
			meta.listingID = id
			return nil
		}, func(c context.Context, _ *writeAuditMeta) (domain.FavoriteMutationResult, error) {
			return fg.SaveListing(c, listingID)
		})
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "remove_favorite",
		Title:       "Remove an OLX.ba listing from favorites",
		Description: "Remove a listing bookmark from the authenticated user's native OLX.ba favorites (idempotent). Requires --enable-writes and OAuth write scope.",
		Annotations: writeIdempotentAnnotations("Remove an OLX.ba listing from favorites"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in favoriteListingArgs) (*mcpsdk.CallToolResult, domain.FavoriteMutationResult, error) {
		fg, ok := port.AsFavoritesGateway(gateway)
		if !ok {
			return nil, domain.FavoriteMutationResult{}, fmt.Errorf("gateway does not support favorites")
		}
		var listingID int
		return runWriteTool(ctx, gateway, req, "remove_favorite", in.ListingID, func(meta *writeAuditMeta) error {
			id, err := in.resolveID()
			if err != nil {
				return err
			}
			listingID = id
			meta.listingID = id
			return nil
		}, func(c context.Context, _ *writeAuditMeta) (domain.FavoriteMutationResult, error) {
			return fg.RemoveSavedListing(c, listingID)
		})
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "follow_seller",
		Title:       "Follow an OLX.ba seller",
		Description: "Follow/save an OLX.ba seller or shop by username or user ID (idempotent). Requires --enable-writes and OAuth write scope.",
		Annotations: writeIdempotentAnnotations("Follow an OLX.ba seller"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in followSellerArgs) (*mcpsdk.CallToolResult, domain.FavoriteMutationResult, error) {
		fg, ok := port.AsFavoritesGateway(gateway)
		if !ok {
			return nil, domain.FavoriteMutationResult{}, fmt.Errorf("gateway does not support followed sellers")
		}
		return runWriteTool(ctx, gateway, req, "follow_seller", 0, func(*writeAuditMeta) error {
			if strings.TrimSpace(in.Username) == "" {
				return fmt.Errorf("username is required")
			}
			return nil
		}, func(c context.Context, _ *writeAuditMeta) (domain.FavoriteMutationResult, error) {
			return fg.FollowSeller(c, in.Username)
		})
	})

	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "unfollow_seller",
		Title:       "Unfollow an OLX.ba seller",
		Description: "Unfollow/remove a saved OLX.ba seller or shop by username or user ID (idempotent). Requires --enable-writes and OAuth write scope.",
		Annotations: writeIdempotentAnnotations("Unfollow an OLX.ba seller"),
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in followSellerArgs) (*mcpsdk.CallToolResult, domain.FavoriteMutationResult, error) {
		fg, ok := port.AsFavoritesGateway(gateway)
		if !ok {
			return nil, domain.FavoriteMutationResult{}, fmt.Errorf("gateway does not support followed sellers")
		}
		return runWriteTool(ctx, gateway, req, "unfollow_seller", 0, func(*writeAuditMeta) error {
			if strings.TrimSpace(in.Username) == "" {
				return fmt.Errorf("username is required")
			}
			return nil
		}, func(c context.Context, _ *writeAuditMeta) (domain.FavoriteMutationResult, error) {
			return fg.UnfollowSeller(c, in.Username)
		})
	})
}
