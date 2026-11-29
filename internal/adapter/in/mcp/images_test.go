package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 80, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestGetListingImagesTool(t *testing.T) {
	largePNG := makeTestPNG(t, 1200, 600)
	smallJPG := makeTestJPEG(t, 200, 100)

	imgServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(largePNG)
		case "/small.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(smallJPG)
		case "/missing.jpg":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer imgServer.Close()

	prevClient := imageHTTPClient
	imageHTTPClient = imgServer.Client()
	t.Cleanup(func() { imageHTTPClient = prevClient })

	gw := &stubGateway{
		detail: domain.ListingDetail{
			ID:        4242,
			Title:     "Golf 7 2.0 TDI",
			Status:    "active",
			Available: true,
			Images: []string{
				imgServer.URL + "/large.png",
				imgServer.URL + "/small.jpg",
				imgServer.URL + "/missing.jpg",
			},
		},
	}

	ctx := context.Background()
	s := NewServer(gw)
	t1, t2 := mcpsdk.NewInMemoryTransports()
	ss, err := s.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "images-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// 0. Ensure get_listing_images omits outputSchema so MCP clients do not
	// drop ImageContent blocks in favor of structuredContent.
	toolsRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	foundTool := false
	for _, tool := range toolsRes.Tools {
		if tool.Name == "get_listing_images" {
			foundTool = true
			if tool.OutputSchema != nil {
				t.Errorf("get_listing_images must omit OutputSchema so clients preserve ImageContent, got %+v", tool.OutputSchema)
			}
		}
	}
	if !foundTool {
		t.Fatalf("get_listing_images not found in ListTools")
	}

	// 1. Fetch first 2 images with max_width=400 and user_only=true.
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "get_listing_images",
		Arguments: map[string]any{
			"id":         4242,
			"max_images": 2,
			"max_width":  400,
			"user_only":  true,
		},
	})
	if err != nil {
		t.Fatalf("CallTool get_listing_images: %v", err)
	}
	if res.IsError {
		t.Fatalf("get_listing_images returned error: %+v", res.Content)
	}
	if res.StructuredContent != nil {
		t.Errorf("get_listing_images must not set StructuredContent, got %+v", res.StructuredContent)
	}

	// Expect 1 TextContent summary + 2 ImageContent blocks.
	if len(res.Content) != 3 {
		t.Fatalf("expected 3 content blocks (1 text + 2 images), got %d", len(res.Content))
	}

	tc, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("content[0] expected TextContent, got %T", res.Content[0])
	}
	var out listingImagesOutput
	if err := json.Unmarshal([]byte(tc.Text), &out); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if out.ListingID != 4242 || out.TotalImages != 3 || out.Returned != 2 || !out.HasMore {
		t.Fatalf("unexpected summary: %+v", out)
	}
	if out.Images[0].Width != 400 || out.Images[0].Height != 200 || out.Images[0].MIMEType != "image/jpeg" {
		t.Errorf("expected large.png downscaled to 400x200 jpeg, got %+v", out.Images[0])
	}
	if out.Images[1].Width != 200 || out.Images[1].Height != 100 || out.Images[1].MIMEType != "image/jpeg" {
		t.Errorf("expected small.jpg kept at 200x100 jpeg, got %+v", out.Images[1])
	}

	for i := 1; i <= 2; i++ {
		ic, ok := res.Content[i].(*mcpsdk.ImageContent)
		if !ok {
			t.Fatalf("content[%d] expected ImageContent, got %T", i, res.Content[i])
		}
		if ic.MIMEType != "image/jpeg" {
			t.Errorf("content[%d] mime = %q, want image/jpeg", i, ic.MIMEType)
		}
		if len(ic.Data) == 0 {
			t.Errorf("content[%d] empty image data", i)
		}
		if ic.Annotations == nil || len(ic.Annotations.Audience) != 1 || ic.Annotations.Audience[0] != "user" {
			t.Errorf("content[%d] expected user-only audience annotation, got %+v", i, ic.Annotations)
		}
		// Verify decoded dimensions match summary.
		cfg, _, err := image.DecodeConfig(bytes.NewReader(ic.Data))
		if err != nil {
			t.Errorf("content[%d] invalid image bytes: %v", i, err)
		}
		if cfg.Width != out.Images[i-1].Width || cfg.Height != out.Images[i-1].Height {
			t.Errorf("content[%d] decoded %dx%d != summary %dx%d", i, cfg.Width, cfg.Height, out.Images[i-1].Width, out.Images[i-1].Height)
		}
	}

	// 2. Paginate with offset=2 (hits missing.jpg -> partial error, no ImageContent).
	res2, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name: "get_listing_images",
		Arguments: map[string]any{
			"id_or_url": "https://olx.ba/artikal/4242",
			"offset":    2,
		},
	})
	if err != nil {
		t.Fatalf("CallTool offset=2: %v", err)
	}
	if res2.IsError {
		t.Fatalf("offset=2 should report per-image error, not fail tool")
	}
	if len(res2.Content) != 1 {
		t.Fatalf("expected 1 text block for missing image, got %d", len(res2.Content))
	}
	var out2 listingImagesOutput
	if err := json.Unmarshal([]byte(res2.Content[0].(*mcpsdk.TextContent).Text), &out2); err != nil {
		t.Fatalf("unmarshal out2: %v", err)
	}
	if out2.Returned != 0 || out2.HasMore || len(out2.Images) != 1 || out2.Images[0].Error == "" {
		t.Fatalf("unexpected out2: %+v", out2)
	}
}
