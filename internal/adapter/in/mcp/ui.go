package mcp

import (
	"context"
	_ "embed"
	"strconv"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const (
	mcpAppMIMEType      = "text/html;profile=mcp-app"
	listingGalleryUIURI = "ui://pik/listing-gallery"
	searchGalleryUIURI  = "ui://pik/search-gallery"
)

//go:embed ui/listing_gallery.html
var listingGalleryHTML string

//go:embed ui/search_gallery.html
var searchGalleryHTML string

// pikImageResourceDomains whitelists OLX/PIK image CDNs for the sandboxed MCP
// App iframes so <img src="..."> loads directly without base64 bloat.
var pikImageResourceDomains = []string{
	"https://*.olx.ba",
	"https://olx.ba",
	"https://*.pik.ba",
	"https://pik.ba",
	"https://*.cloudfront.net",
	"https://*.amazonaws.com",
}

func uiToolMeta(resourceURI string) mcpsdk.Meta {
	return mcpsdk.Meta{
		"ui": map[string]any{
			"resourceUri": resourceURI,
		},
		// ChatGPT Apps SDK compatibility alias alongside standard MCP Apps.
		"openai/outputTemplate": resourceURI,
	}
}

func uiResourceMeta() mcpsdk.Meta {
	domains := append([]string(nil), pikImageResourceDomains...)
	return mcpsdk.Meta{
		"ui": map[string]any{
			"csp": map[string]any{
				"resourceDomains": domains,
			},
		},
		// ChatGPT Apps SDK CSP declaration alongside standard MCP Apps.
		"openai/widgetCSP": map[string]any{
			"resource_domains": domains,
		},
	}
}

func registerUIResources(server *mcpsdk.Server) {
	server.AddResource(&mcpsdk.Resource{
		URI:         listingGalleryUIURI,
		Name:        "listing-gallery",
		Title:       "PIK Listing Photo Gallery",
		Description: "Interactive photo carousel and detail card for a PIK/OLX listing.",
		MIMEType:    mcpAppMIMEType,
		Meta:        uiResourceMeta(),
	}, func(_ context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		return &mcpsdk.ReadResourceResult{
			Contents: []*mcpsdk.ResourceContents{
				{
					URI:      req.Params.URI,
					MIMEType: mcpAppMIMEType,
					Text:     listingGalleryHTML,
					Meta:     uiResourceMeta(),
				},
			},
		}, nil
	})

	server.AddResource(&mcpsdk.Resource{
		URI:         searchGalleryUIURI,
		Name:        "search-gallery",
		Title:       "PIK Search Results Gallery",
		Description: "Interactive photo card grid for PIK/OLX search results.",
		MIMEType:    mcpAppMIMEType,
		Meta:        uiResourceMeta(),
	}, func(_ context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		return &mcpsdk.ReadResourceResult{
			Contents: []*mcpsdk.ResourceContents{
				{
					URI:      req.Params.URI,
					MIMEType: mcpAppMIMEType,
					Text:     searchGalleryHTML,
					Meta:     uiResourceMeta(),
				},
			},
		}, nil
	})
}

// extractSearchThumbnails returns a compact listing_id -> cover_image_url map
// placed in CallToolResult._meta so the search gallery MCP App can display
// cover photos even when compact=true omits image arrays from LLM context.
func extractSearchThumbnails(doc domain.SearchDocument) map[string]string {
	thumbs := make(map[string]string, len(doc.Items))
	for _, it := range doc.Items {
		if it.ID <= 0 {
			continue
		}
		imgURL := it.MainImageURL
		if imgURL == "" && len(it.Images) > 0 {
			imgURL = it.Images[0]
		}
		if imgURL == "" {
			continue
		}
		thumbs[strconv.Itoa(it.ID)] = imgURL
	}
	return thumbs
}
