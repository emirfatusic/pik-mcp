package olx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// Client is an outbound adapter implementing port.OlxGateway over the
// OLX.ba JSON API.
type Client struct {
	mu      sync.RWMutex
	cfg     port.HTTPOptions
	http    *http.Client
	limiter *rate.Limiter
	sem     chan struct{}
	cache   *responseCache
}

// Compile-time check that the adapter satisfies the outbound port.
var _ port.OlxGateway = (*Client)(nil)
var _ port.Configurable = (*Client)(nil)
var _ port.URLExplainer = (*Client)(nil)

// NewClient creates an OLX API client with the polite defaults: paced
// requests, retry/backoff and a small on-disk cache.
func NewClient() *Client {
	c := &Client{}
	c.Configure(port.DefaultHTTPOptions())
	return c
}

// NewClientWithOptions creates a client with explicit options.
func NewClientWithOptions(opts port.HTTPOptions) *Client {
	c := &Client{}
	c.Configure(opts)
	return c
}

// Configure implements port.Configurable.
func (c *Client) Configure(opts port.HTTPOptions) {
	if strings.TrimSpace(opts.BaseURL) == "" {
		opts.BaseURL = port.DefaultBaseURL()
	} else {
		opts.BaseURL = strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 20 * time.Second
	}
	if opts.RPS <= 0 {
		opts.RPS = 2
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 2
	}
	if opts.MaxRetries <= 0 {
		opts.MaxRetries = 5
	}
	if opts.Log == nil {
		opts.Log = io.Discard
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = opts
	c.http = &http.Client{Timeout: opts.Timeout}
	c.limiter = rate.NewLimiter(rate.Limit(opts.RPS), max(1, int(opts.RPS)))
	c.sem = make(chan struct{}, opts.Concurrency)
	c.cache = newResponseCache(opts.CacheDir, opts.NoCache)
}

func (c *Client) options() port.HTTPOptions {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

func (c *Client) baseURL() string {
	if base := c.options().BaseURL; base != "" {
		return base
	}
	return port.DefaultBaseURL()
}

// SearchURL implements port.URLExplainer.
func (c *Client) SearchURL(q domain.SearchQuery) string {
	return buildSearchURLWithBase(c.baseURL(), q)
}

// SearchAds implements port.OlxGateway.
func (c *Client) SearchAds(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	var resp adListResponse
	if err := c.getJSON(ctx, c.SearchURL(q), &resp); err != nil {
		return domain.SearchResult{}, err
	}
	for i := range resp.Data {
		resp.Data[i].Enrich()
	}
	return domain.SearchResult{
		Ads: resp.Data,
		Meta: domain.SearchMeta{
			Total:       resp.Meta.Total,
			LastPage:    resp.Meta.LastPage,
			CurrentPage: resp.Meta.CurrentPage,
			PerPage:     resp.Meta.PerPage,
		},
	}, nil
}

// Listing implements port.OlxGateway.
func (c *Client) Listing(ctx context.Context, id int) (domain.ListingDetail, error) {
	var resp domain.ListingDetail
	url := fmt.Sprintf("%s/listings/%d", c.baseURL(), id)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return domain.ListingDetail{}, err
	}
	return resp, nil
}

// Categories implements port.OlxGateway.
func (c *Client) Categories(ctx context.Context) ([]domain.Category, error) {
	var resp categoryListResponse
	if err := c.getJSON(ctx, c.baseURL()+"/categories?include_all=1", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// CategoryAttributes implements port.OlxGateway.
func (c *Client) CategoryAttributes(ctx context.Context, categoryID int) ([]domain.CategoryAttribute, error) {
	var resp attributeListResponse
	url := fmt.Sprintf("%s/categories/%d/attributes", c.baseURL(), categoryID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Locations implements port.OlxGateway.
func (c *Client) Locations(ctx context.Context) ([]domain.Country, error) {
	var resp locationListResponse
	if err := c.getJSON(ctx, c.baseURL()+"/country-states", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Cities implements port.OlxGateway.
func (c *Client) Cities(ctx context.Context, cantonID int) ([]domain.City, error) {
	var resp cityListResponse
	url := fmt.Sprintf("%s/cantons/%d/cities", c.baseURL(), cantonID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Brands implements port.OlxGateway.
func (c *Client) Brands(ctx context.Context, categoryID int) ([]domain.Brand, domain.BrandMeta, error) {
	var resp brandListResponse
	url := fmt.Sprintf("%s/categories/%d/brands", c.baseURL(), categoryID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, domain.BrandMeta{}, err
	}
	return resp.Data, resp.Meta, nil
}

// Models implements port.OlxGateway.
func (c *Client) Models(ctx context.Context, categoryID, brandID int) ([]domain.Model, error) {
	var resp modelListResponse
	url := fmt.Sprintf("%s/categories/%d/brands/%d/models", c.baseURL(), categoryID, brandID)
	if err := c.getJSON(ctx, url, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// getJSON performs a GET with OLX browser-mimicking headers, caching,
// retries and rate limiting, then decodes the body into out.
func (c *Client) getJSON(ctx context.Context, url string, out any) error {
	body, err := c.get(ctx, url)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("error decoding JSON response: %w", err)
	}
	return nil
}

func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	cfg := c.options()

	if cfg.Offline {
		if body, ok := c.cacheGet(url, true); ok {
			return body, nil
		}
		return nil, fmt.Errorf("%w: %s", ErrCacheMiss, url)
	}
	if !cfg.NoCache {
		if body, ok := c.cacheGet(url, false); ok {
			c.logf("cache hit %s", url)
			return body, nil
		}
	}

	var lastErr error
	for attempt := 0; attempt <= cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			wait := backoff(attempt, lastErr)
			c.logf("retry %d/%d in %s: %v", attempt, cfg.MaxRetries, wait.Round(time.Millisecond), lastErr)
			if err := sleepCtx(ctx, wait); err != nil {
				return nil, err
			}
		}
		body, status, retryAfter, err := c.doGET(ctx, url)
		if err == nil {
			if !cfg.NoCache {
				c.cachePut(url, body)
			}
			return body, nil
		}
		lastErr = err
		if !retryable(status, err) {
			return nil, err
		}
		if status == http.StatusTooManyRequests && retryAfter > 0 {
			lastErr = &retryAfterError{err: err, wait: retryAfter}
		}
	}
	return nil, fmt.Errorf("request failed after %d retries: %w", cfg.MaxRetries, lastErr)
}

type retryAfterError struct {
	err  error
	wait time.Duration
}

func (e *retryAfterError) Error() string { return e.err.Error() }
func (e *retryAfterError) Unwrap() error { return e.err }

func backoff(attempt int, lastErr error) time.Duration {
	var ra *retryAfterError
	if errors.As(lastErr, &ra) && ra.wait > 0 {
		return ra.wait
	}
	base := time.Second
	if !errors.Is(lastErr, ErrRateLimited) {
		base = 500 * time.Millisecond
	}
	d := base * time.Duration(1<<min(attempt-1, 6))
	if d > 60*time.Second {
		d = 60 * time.Second
	}
	// ±20% jitter so parallel workers do not retry in lockstep.
	jitter := time.Duration((rand.Float64()*0.4 - 0.2) * float64(d))
	return d + jitter
}

func retryable(status int, err error) bool {
	if errors.Is(err, ErrRateLimited) || errors.Is(err, ErrServerError) {
		return true
	}
	if status >= 500 {
		return true
	}
	// Network/timeout errors have status 0 and no known HTTP cause.
	return status == 0 && !errors.Is(err, ErrBlocked) && !errors.Is(err, ErrNotFound)
}

// doGET performs one rate-limited request. It returns the body, status code
// and the parsed Retry-After duration on 429.
func (c *Client) doGET(ctx context.Context, url string) ([]byte, int, time.Duration, error) {
	c.mu.RLock()
	limiter := c.limiter
	sem := c.sem
	client := c.http
	c.mu.RUnlock()

	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return nil, 0, 0, ctx.Err()
	}
	if err := limiter.Wait(ctx); err != nil {
		return nil, 0, 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("could not create request: %w", err)
	}
	setHeaders(req)

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("error fetching data from OLX: %w", err)
	}
	defer resp.Body.Close()
	c.logf("GET %s -> %d", url, resp.StatusCode)

	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<14)) //nolint:errcheck
		return nil, resp.StatusCode, retryAfter, ErrRateLimited
	case resp.StatusCode == http.StatusForbidden:
		return nil, resp.StatusCode, 0, ErrBlocked
	case resp.StatusCode == http.StatusNotFound:
		return nil, resp.StatusCode, 0, ErrNotFound
	case resp.StatusCode >= 500:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<14)) //nolint:errcheck
		return nil, resp.StatusCode, 0, fmt.Errorf("%w: status %d", ErrServerError, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, resp.StatusCode, 0, fmt.Errorf("received non-200 status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, 0, fmt.Errorf("reading response: %w", err)
	}
	return body, resp.StatusCode, 0, nil
}

func setHeaders(req *http.Request) {
	req.Header.Set("accept", "application/json, text/plain, */*")
	req.Header.Set("accept-language", "en-US,en;q=0.9")
	req.Header.Set("priority", "u=1, i")
	req.Header.Set("sec-fetch-dest", "empty")
	req.Header.Set("sec-fetch-mode", "cors")
	req.Header.Set("sec-fetch-site", "same-origin")
	req.Header.Set("user-agent", "Mozilla/5.0 (Windows NT 11.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36")
	req.Header.Set("x-xsrf-token", generateXSRFToken())
}

func (c *Client) cacheGet(url string, ignoreTTL bool) ([]byte, bool) {
	cfg := c.options()
	if cfg.NoCache || c.cache == nil {
		return nil, false
	}
	ttl := cfg.CacheTTL
	if ignoreTTL {
		ttl = 0
	}
	return c.cache.get(url, ttl)
}

func (c *Client) cachePut(url string, body []byte) {
	cfg := c.options()
	if cfg.NoCache || c.cache == nil {
		return
	}
	c.cache.put(url, body)
}

func (c *Client) logf(format string, args ...any) {
	cfg := c.options()
	if cfg.Verbose && cfg.Log != nil {
		fmt.Fprintf(cfg.Log, "olx: "+format+"\n", args...)
	}
}

func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d > 0 {
			return d
		}
	}
	return 0
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
