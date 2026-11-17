package port

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// DefaultOLXBaseURL is the production OLX.ba JSON API base URL.
const DefaultOLXBaseURL = "https://api.olx.ba"

// Sentinel errors returned by OlxGateway implementations.
var (
	// ErrRateLimited is returned when the OLX API returns 429 (Too Many Requests).
	ErrRateLimited = errors.New("rate limited by OLX API")

	// ErrBlocked is returned when the OLX API returns 403 (Forbidden/Banned).
	ErrBlocked = errors.New("blocked by OLX API")

	// ErrNotFound is returned when the OLX API returns 404.
	ErrNotFound = errors.New("resource not found on OLX API")

	// ErrServerError is returned when the OLX API returns 5xx.
	ErrServerError = errors.New("OLX API server error")

	// ErrCacheMiss is returned in --offline mode when the URL is not cached.
	ErrCacheMiss = errors.New("no cached response")
)

// OlxGateway is an outbound (driven) port: how the core queries OLX.ba.
type OlxGateway interface {
	// SearchAds runs an article search and returns one page plus pagination metadata.
	SearchAds(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error)
	// Listing returns the full detail of one listing.
	Listing(ctx context.Context, id int) (domain.ListingDetail, error)
	// Categories returns the full category tree.
	Categories(ctx context.Context) ([]domain.Category, error)
	// CategoryAttributes returns the filterable attributes of a category.
	CategoryAttributes(ctx context.Context, categoryID int) ([]domain.CategoryAttribute, error)
	// Locations returns countries with their cantons.
	Locations(ctx context.Context) ([]domain.Country, error)
	// Cities returns the cities of a canton.
	Cities(ctx context.Context, cantonID int) ([]domain.City, error)
	// Brands returns the brands of a category plus selection metadata.
	Brands(ctx context.Context, categoryID int) ([]domain.Brand, domain.BrandMeta, error)
	// Models returns the models of a brand within a category.
	Models(ctx context.Context, categoryID, brandID int) ([]domain.Model, error)
}

// OlxDiscoveryGateway is an optional outbound port covering additional
// discovery and seller-browse endpoints on OLX.ba. Separating it from
// OlxGateway keeps read-only test doubles simple while allowing adapters to
// detect and use faster bulk/lookup endpoints with graceful fallback.
type OlxDiscoveryGateway interface {
	// SuggestCategories returns suggested categories for a keyword.
	SuggestCategories(ctx context.Context, keyword string) ([]domain.CategorySuggestion, error)
	// FindCategories returns categories matching a name with full tree paths.
	FindCategories(ctx context.Context, name string) ([]domain.CategoryMatch, error)
	// CategoryChildren returns direct child categories of a parent category.
	CategoryChildren(ctx context.Context, parentID int) ([]domain.CategoryDetail, error)
	// Category returns metadata and listing rules for a single category.
	Category(ctx context.Context, id int) (domain.CategoryDetail, error)
	// AllCities returns the full country -> canton -> city hierarchy in one call.
	AllCities(ctx context.Context) ([]domain.Country, error)
	// City returns the detailed city record for a single city ID.
	City(ctx context.Context, id int) (domain.CityDetail, error)
	// Countries returns the list of countries with ISO codes.
	Countries(ctx context.Context) ([]domain.Country, error)
	// UserListings returns one page of active listings for a seller username.
	UserListings(ctx context.Context, username string, page int) (domain.SearchResult, error)
}

// HTTPOptions configure base URL, pacing, retries and the response cache of an
// adapter that supports them.
type HTTPOptions struct {
	BaseURL     string
	Timeout     time.Duration
	RPS         float64
	Concurrency int
	CacheDir    string
	CacheTTL    time.Duration
	NoCache     bool
	Offline     bool
	Verbose     bool
	Log         io.Writer
	MaxRetries  int
}

// DefaultBaseURL returns OLX_BASE_URL when set, otherwise DefaultOLXBaseURL.
func DefaultBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("OLX_BASE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return DefaultOLXBaseURL
}

// DefaultHTTPOptions returns the polite defaults from the feature request:
// about two requests per second, two in flight, a 15 minute cache and five
// retries with backoff.
func DefaultHTTPOptions() HTTPOptions {
	return HTTPOptions{
		BaseURL:     DefaultBaseURL(),
		Timeout:     20 * time.Second,
		RPS:         2,
		Concurrency: 2,
		CacheTTL:    15 * time.Minute,
		MaxRetries:  5,
		Log:         io.Discard,
	}
}

// Configurable is implemented by gateways whose transport can be tuned per
// command invocation (cache directory, rate, timeout, verbosity).
type Configurable interface {
	Configure(HTTPOptions)
}

// Configure applies opts to gateway when supported; it is a no-op otherwise,
// so test doubles and alternative adapters stay simple.
func Configure(gateway OlxGateway, opts HTTPOptions) {
	if c, ok := gateway.(Configurable); ok {
		c.Configure(opts)
	}
}

// URLExplainer is implemented by gateways that can render the exact HTTP
// request for a search query, for --explain.
type URLExplainer interface {
	SearchURL(q domain.SearchQuery) string
}

// ExplainSearch returns the resolved URL when the gateway can explain it.
func ExplainSearch(gateway OlxGateway, q domain.SearchQuery) (string, bool) {
	if e, ok := gateway.(URLExplainer); ok {
		return e.SearchURL(q), true
	}
	return "", false
}
