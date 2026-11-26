package pik

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

func newSellerTestClient(baseURL, cacheDir string, noCache bool) *Client {
	return NewClientWithOptions(port.HTTPOptions{
		BaseURL:     baseURL,
		CacheDir:    cacheDir,
		CacheTTL:    time.Hour,
		NoCache:     noCache,
		RPS:         100,
		Concurrency: 4,
		MaxRetries:  2,
		Timeout:     2 * time.Second,
	})
}

func TestAccountEndpointsAndMyListingsStates(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-seller")

	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-seller" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		paths = append(paths, r.Method+" "+r.URL.RequestURI())
		switch r.URL.Path {
		case "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": 42, "username": "mustafa", "credit": 12.5}})
		case "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 100, "title": "Active Ad", "price": 500, "available": true, "status": "active"}},
				"meta": map[string]any{"total": 1, "last_page": 1, "current_page": 1, "per_page": 20},
			})
		case "/users/42/listings/expired":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": 101, "title": "Expired Ad", "price": 250, "available": false, "status": "expired"}},
				"meta": map[string]any{"total": 1, "last_page": 2, "current_page": 2, "per_page": 20},
			})
		case "/listing-limits":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cars":        map[string]any{"limit": 3, "count": 1, "remaining": 2},
				"real-estate": map[string]any{"limit": 5, "used": 2, "remaining": 3},
				"other":       map[string]any{"limit": 20, "used": 4, "remaining": 16},
			})
		case "/listing/refresh/limits":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"free_limit": 5, "free_count": 2, "paid_count": 1, "listing_count": 3,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newSellerTestClient(srv.URL, "", true)
	ctx := context.Background()

	active, err := c.MyListings(ctx, domain.ListingStateActive, 1)
	if err != nil || len(active.Ads) != 1 || active.Ads[0].ID != 100 {
		t.Fatalf("MyListings active: err=%v res=%+v", err, active)
	}
	expired, err := c.MyListings(ctx, domain.ListingStateExpired, 2)
	if err != nil || len(expired.Ads) != 1 || expired.Ads[0].ID != 101 {
		t.Fatalf("MyListings expired: err=%v res=%+v", err, expired)
	}

	limits, err := c.ListingLimits(ctx)
	if err != nil || limits.Cars == nil || limits.Cars.Limit != 3 || limits.Cars.Used != 1 || limits.RealEstate == nil || limits.RealEstate.Remaining != 3 {
		t.Fatalf("ListingLimits: err=%v res=%+v", err, limits)
	}
	ref, err := c.RefreshLimits(ctx)
	if err != nil || ref.FreeLimit != 5 || ref.FreeCount != 2 || ref.PaidCount != 1 || ref.ListingCount != 3 {
		t.Fatalf("RefreshLimits: err=%v res=%+v", err, ref)
	}

	joined := strings.Join(paths, "\n")
	if !strings.Contains(joined, "GET /users/mustafa/listings") || !strings.Contains(joined, "GET /users/42/listings/expired?page=2") {
		t.Fatalf("unexpected paths:\n%s", joined)
	}
}

func TestListingLifecycleCacheInvalidationAndNoWriteRetries(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-write")

	cacheDir := t.TempDir()
	var postCount atomic.Int32
	var listingTitle atomic.Value
	listingTitle.Store("Original Title")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/listings/555":
			tVal, _ := listingTitle.Load().(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "title": tVal, "status": "active"})
		case r.Method == http.MethodGet && r.URL.Path == "/users/mustafa/listings":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": 555, "title": "Original Title"}}, "meta": map[string]any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/listings":
			if postCount.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"boom"}`))
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 777, "status": "draft", "title": body["title"]})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/555":
			listingTitle.Store("Updated Title")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/555/publish":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "status": "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/555/finish":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "status": "finished"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/555/hide":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "status": "hidden"})
		case r.Method == http.MethodPost && r.URL.Path == "/listings/555/unhide":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "status": "active"})
		case r.Method == http.MethodPut && r.URL.Path == "/listings/555/refresh":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "status": "active"})
		case r.Method == http.MethodDelete && r.URL.Path == "/listings/555":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newSellerTestClient(srv.URL, cacheDir, false)
	ctx := context.Background()

	// Warm caches for /listings/555 and /users/mustafa/listings.
	d1, err := c.Listing(ctx, 555)
	if err != nil || d1.Title != "Original Title" {
		t.Fatalf("warm Listing: err=%v d=%+v", err, d1)
	}
	if _, err := c.UserListings(ctx, "mustafa", 1); err != nil {
		t.Fatalf("warm UserListings: %v", err)
	}

	// POST 500 must NOT retry (postCount must remain 1 after first CreateListing failure).
	cat := 18
	_, err = c.CreateListing(ctx, domain.ListingWriteInput{Title: "New Car", CategoryID: &cat})
	if !errors.Is(err, ErrServerError) || postCount.Load() != 1 {
		t.Fatalf("expected immediate 500 failure without retry, err=%v postCount=%d", err, postCount.Load())
	}

	// Second CreateListing succeeds.
	created, err := c.CreateListing(ctx, domain.ListingWriteInput{
		Title:      "New Car",
		CategoryID: &cat,
		Attributes: []domain.ListingAttributeInput{{ID: 7, Value: "Dizel"}},
	})
	if err != nil || created.ID != 777 || created.Status != "draft" {
		t.Fatalf("CreateListing: err=%v res=%+v", err, created)
	}

	// UpdateListing invalidates /listings/555 cache and includes DRAFT warning.
	updated, err := c.UpdateListing(ctx, 555, domain.ListingWriteInput{Title: "Updated Title"})
	if err != nil || updated.Warning == "" {
		t.Fatalf("UpdateListing: err=%v res=%+v", err, updated)
	}
	d2, err := c.Listing(ctx, 555)
	if err != nil || d2.Title != "Updated Title" {
		t.Fatalf("expected invalidated cache to fetch Updated Title, got err=%v title=%q", err, d2.Title)
	}

	for name, fn := range map[string]func() (domain.ListingMutationResult, error){
		"publish": func() (domain.ListingMutationResult, error) { return c.PublishListing(ctx, 555) },
		"finish":  func() (domain.ListingMutationResult, error) { return c.FinishListing(ctx, 555) },
		"hide":    func() (domain.ListingMutationResult, error) { return c.HideListing(ctx, 555) },
		"unhide":  func() (domain.ListingMutationResult, error) { return c.UnhideListing(ctx, 555) },
		"refresh": func() (domain.ListingMutationResult, error) { return c.RefreshListing(ctx, 555) },
		"delete":  func() (domain.ListingMutationResult, error) { return c.DeleteListing(ctx, 555) },
	} {
		if _, err := fn(); err != nil {
			t.Errorf("%s failed: %v", name, err)
		}
	}
}

func TestImageUploadValidationAndMultipartMIME(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-img")

	var gotParts []string
	var gotTypes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/remote.webp":
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "))
		case "/too-big-header.jpg":
			w.Header().Set("Content-Length", "20000000")
			w.WriteHeader(http.StatusOK)
		case "/too-big-stream.jpg":
			// No Content-Length via Flusher/chunked transfer.
			w.Header().Set("Content-Type", "image/jpeg")
			chunk := bytes.Repeat([]byte("a"), 1024*1024)
			for i := 0; i < 16; i++ {
				_, _ = w.Write(chunk)
			}
		case "/listings/555/image-upload":
			_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mr := multipart.NewReader(r.Body, params["boundary"])
			for {
				p, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				gotParts = append(gotParts, p.FormName()+":"+p.FileName())
				gotTypes = append(gotTypes, p.Header.Get("Content-Type"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "ok", "images": []string{"a.jpg", "remote.webp"}})
		case "/listings/555/image-delete", "/listings/555/image-main":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["imageId"] == "" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	jpgPath := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(jpgPath, []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}, 0o600); err != nil {
		t.Fatal(err)
	}
	txtPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("plain text"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := newSellerTestClient(srv.URL, "", true)
	ctx := context.Background()

	// Reject unsupported file type (never send application/octet-stream).
	if _, err := c.UploadListingImages(ctx, 555, []string{txtPath}); err == nil {
		t.Fatal("expected unsupported MIME rejection for .txt")
	}

	// Reject oversized remote image via Content-Length before buffering.
	if _, err := c.UploadListingImages(ctx, 555, []string{srv.URL + "/too-big-header.jpg"}); err == nil || !strings.Contains(err.Error(), "15 MB") {
		t.Fatalf("expected 15 MB Content-Length rejection, got %v", err)
	}

	// Reject oversized chunked remote stream.
	if _, err := c.UploadListingImages(ctx, 555, []string{srv.URL + "/too-big-stream.jpg"}); err == nil || !strings.Contains(err.Error(), "15 MB") {
		t.Fatalf("expected 15 MB stream rejection, got %v", err)
	}

	// Upload local JPEG + remote WebP.
	res, err := c.UploadListingImages(ctx, 555, []string{jpgPath, srv.URL + "/remote.webp"})
	if err != nil {
		t.Fatalf("UploadListingImages: %v", err)
	}
	if res.Uploaded != 2 || len(res.Images) != 2 {
		t.Fatalf("unexpected upload result: %+v", res)
	}
	if len(gotParts) != 2 || gotParts[0] != "images[]:photo.jpg" || gotParts[1] != "images[]:remote.webp" {
		t.Fatalf("unexpected multipart fields: %v", gotParts)
	}
	if gotTypes[0] != "image/jpeg" || gotTypes[1] != "image/webp" {
		t.Fatalf("unexpected part Content-Types (must not be application/octet-stream): %v", gotTypes)
	}

	if _, err := c.DeleteListingImage(ctx, 555, "img-1"); err != nil {
		t.Fatalf("DeleteListingImage: %v", err)
	}
	if _, err := c.SetMainListingImage(ctx, 555, "img-2"); err != nil {
		t.Fatalf("SetMainListingImage: %v", err)
	}
}

func TestSponsorAndDiscountEndpoints(t *testing.T) {
	t.Setenv("PIK_CONFIG_DIR", t.TempDir())
	t.Setenv("PIK_TOKEN", "tok-sp")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/listings/555/sponsore/price":
			if r.URL.Query().Get("type") != "1" || r.URL.Query().Get("days") != "7" || r.URL.Query().Get("refresh_every") != "6" || r.URL.Query().Get("locations[]") != "homepage" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"search": 10.0, "refresh": 5.0, "locations": 8.0, "extras": 0.0, "total": 23.0,
			})
		case "/listings/555/sponsore":
			var req domain.SponsorPriceRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Days != 7 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "sponsored"})
		case "/listings/555/discount":
			var req domain.DiscountRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Price != 6500 || req.Days != 7 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case "/listings/555/discount/finish":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newSellerTestClient(srv.URL, "", true)
	ctx := context.Background()

	req := domain.SponsorPriceRequest{Type: 1, Days: 7, RefreshEvery: 6, Locations: []string{"homepage"}}
	price, err := c.SponsorPrice(ctx, 555, req)
	if err != nil || price.Total != 23.0 || price.Currency != "KM" {
		t.Fatalf("SponsorPrice: err=%v price=%+v", err, price)
	}
	if _, err := c.SponsorListing(ctx, 555, req); err != nil {
		t.Fatalf("SponsorListing: %v", err)
	}
	if _, err := c.SetDiscount(ctx, 555, domain.DiscountRequest{Price: 6500, Days: 7}); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	if _, err := c.FinishDiscount(ctx, 555); err != nil {
		t.Fatalf("FinishDiscount: %v", err)
	}
}
