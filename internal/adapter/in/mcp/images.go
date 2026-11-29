package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const (
	defaultListingImagesMax     = 4
	maxListingImagesAllowed     = 10
	defaultListingImageMaxWidth = 800
	minListingImageMaxWidth     = 160
	maxListingImageMaxWidth     = 1600
	defaultListingImageQuality  = 80
	minListingImageQuality      = 40
	maxListingImageQuality      = 95
	maxRawImageDownloadBytes    = 10 * 1024 * 1024 // 10 MB per raw image
	maxPassthroughImageBytes    = 2 * 1024 * 1024  // 2 MB cap for undecoded formats (e.g. WebP)
	imageFetchConcurrency       = 4
	imageFetchTimeout           = 12 * time.Second
)

// imageHTTPClient is the HTTP client used by get_listing_images to fetch remote
// listing photos. Tests may override it to point at an httptest server.
var imageHTTPClient = &http.Client{
	Timeout: imageFetchTimeout,
}

type listingImagesArgs struct {
	ID        int    `json:"id,omitempty" jsonschema:"numeric PIK listing ID (optional if id_or_url is provided)"`
	IDOrURL   string `json:"id_or_url,omitempty" jsonschema:"numeric listing ID or full PIK artikal URL (including slugged URLs)"`
	MaxImages int    `json:"max_images,omitempty" jsonschema:"maximum number of photos to return as inline MCP image blocks (default 4, range 1-10)"`
	Offset    int    `json:"offset,omitempty" jsonschema:"0-based index of the first photo to fetch for pagination (default 0)"`
	MaxWidth  int    `json:"max_width,omitempty" jsonschema:"maximum pixel width for downscaled JPEG thumbnails (default 800, range 160-1600)"`
	Quality   int    `json:"quality,omitempty" jsonschema:"JPEG compression quality for downscaled photos (default 80, range 40-95)"`
	UserOnly  bool   `json:"user_only,omitempty" jsonschema:"hint to the MCP client via annotations.audience=['user'] to display photos to the user without adding them to assistant context"`
	Fresh     *bool  `json:"fresh,omitempty" jsonschema:"bypass HTTP cache when fetching the listing (default true)"`
}

type listingImageInfo struct {
	Index    int    `json:"index"`
	URL      string `json:"url"`
	MIMEType string `json:"mime_type,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Bytes    int    `json:"bytes,omitempty"`
	Error    string `json:"error,omitempty"`
}

type listingImagesOutput struct {
	ListingID   int                `json:"listing_id"`
	Title       string             `json:"title"`
	URL         string             `json:"url"`
	TotalImages int                `json:"total_images"`
	Offset      int                `json:"offset"`
	Returned    int                `json:"returned"`
	HasMore     bool               `json:"has_more"`
	Images      []listingImageInfo `json:"images"`
}

type fetchedListingImage struct {
	info listingImageInfo
	data []byte
}

func registerImageTools(server *mcpsdk.Server, gateway port.PikGateway) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:  "get_listing_images",
		Title: "Get listing images",
		Description: "Fetch and return actual listing photos as native MCP ImageContent blocks so clients can display them inline and the model can visually inspect them. " +
			"Accepts numeric id or id_or_url (including full OLX/PIK URLs). " +
			"Photos are fetched in parallel and automatically downscaled to compact JPEG thumbnails (default max_images=4, max_width=800) to keep context and latency low. " +
			"Use offset to paginate through additional photos.",
		Annotations: readOnlyAnnotations("Get listing images"),
		// Out is `any` and we return a nil structured output intentionally:
		// many MCP clients ignore `content` (dropping ImageContent blocks) when
		// `outputSchema` / `structuredContent` is present.
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, in listingImagesArgs) (*mcpsdk.CallToolResult, any, error) {
		doc, err := runMCPGetListing(ctx, gateway, listingArgs{
			ID:      in.ID,
			IDOrURL: in.IDOrURL,
			Fresh:   in.Fresh,
		})
		if err != nil {
			return nil, nil, formatToolError(err)
		}

		maxImages := clampInt(in.MaxImages, defaultListingImagesMax, 1, maxListingImagesAllowed)
		maxWidth := clampInt(in.MaxWidth, defaultListingImageMaxWidth, minListingImageMaxWidth, maxListingImageMaxWidth)
		quality := clampInt(in.Quality, defaultListingImageQuality, minListingImageQuality, maxListingImageQuality)
		offset := in.Offset
		if offset < 0 {
			offset = 0
		}

		total := len(doc.Images)
		out := listingImagesOutput{
			ListingID:   doc.ID,
			Title:       doc.Title,
			URL:         doc.URL,
			TotalImages: total,
			Offset:      offset,
			Images:      []listingImageInfo{},
		}

		if total == 0 || offset >= total {
			summary, _ := json.Marshal(out)
			return &mcpsdk.CallToolResult{
				Content: []mcpsdk.Content{
					&mcpsdk.TextContent{Text: string(summary)},
				},
			}, nil, nil
		}

		end := offset + maxImages
		if end > total {
			end = total
		}
		out.HasMore = end < total

		selected := doc.Images[offset:end]
		fetched := fetchListingImagesParallel(ctx, selected, offset, maxWidth, quality)

		var annotations *mcpsdk.Annotations
		if in.UserOnly {
			annotations = &mcpsdk.Annotations{
				Audience: []mcpsdk.Role{"user"},
			}
		}

		imageContents := make([]mcpsdk.Content, 0, len(fetched))
		for _, item := range fetched {
			out.Images = append(out.Images, item.info)
			if len(item.data) > 0 && item.info.Error == "" {
				out.Returned++
				imageContents = append(imageContents, &mcpsdk.ImageContent{
					Data:        item.data,
					MIMEType:    item.info.MIMEType,
					Annotations: annotations,
				})
			}
		}

		summary, _ := json.Marshal(out)
		content := make([]mcpsdk.Content, 0, 1+len(imageContents))
		content = append(content, &mcpsdk.TextContent{Text: string(summary)})
		content = append(content, imageContents...)

		return &mcpsdk.CallToolResult{Content: content}, nil, nil
	})
}

func clampInt(val, def, minVal, maxVal int) int {
	if val <= 0 {
		return def
	}
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}

func fetchListingImagesParallel(ctx context.Context, urls []string, offset, maxWidth, quality int) []fetchedListingImage {
	results := make([]fetchedListingImage, len(urls))
	sem := make(chan struct{}, imageFetchConcurrency)
	var wg sync.WaitGroup

	for i, rawURL := range urls {
		wg.Add(1)
		go func(idx int, imgURL string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = fetchedListingImage{
					info: listingImageInfo{
						Index: offset + idx,
						URL:   imgURL,
						Error: ctx.Err().Error(),
					},
				}
				return
			}
			results[idx] = fetchAndProcessImage(ctx, offset+idx, imgURL, maxWidth, quality)
		}(i, rawURL)
	}
	wg.Wait()
	return results
}

func fetchAndProcessImage(ctx context.Context, index int, rawURL string, maxWidth, quality int) fetchedListingImage {
	info := listingImageInfo{
		Index: index,
		URL:   rawURL,
	}

	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		info.Error = "invalid image URL"
		return fetchedListingImage{info: info}
	}

	reqCtx, cancel := context.WithTimeout(ctx, imageFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		info.Error = fmt.Sprintf("build request: %v", err)
		return fetchedListingImage{info: info}
	}
	req.Header.Set("Accept", "image/jpeg,image/png,image/webp,image/*;q=0.8")
	req.Header.Set("User-Agent", "pik-mcp/1.0")

	resp, err := imageHTTPClient.Do(req)
	if err != nil {
		info.Error = fmt.Sprintf("fetch image: %v", err)
		return fetchedListingImage{info: info}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		info.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return fetchedListingImage{info: info}
	}

	limited := io.LimitReader(resp.Body, maxRawImageDownloadBytes+1)
	rawBytes, err := io.ReadAll(limited)
	if err != nil {
		info.Error = fmt.Sprintf("read image: %v", err)
		return fetchedListingImage{info: info}
	}
	if len(rawBytes) == 0 {
		info.Error = "empty image response"
		return fetchedListingImage{info: info}
	}
	if len(rawBytes) > maxRawImageDownloadBytes {
		info.Error = "image exceeds 10 MB download limit"
		return fetchedListingImage{info: info}
	}

	data, mimeType, width, height, err := processImageBytes(rawBytes, resp.Header.Get("Content-Type"), maxWidth, quality)
	if err != nil {
		info.Error = err.Error()
		return fetchedListingImage{info: info}
	}

	info.MIMEType = mimeType
	info.Width = width
	info.Height = height
	info.Bytes = len(data)
	return fetchedListingImage{info: info, data: data}
}

func processImageBytes(raw []byte, headerContentType string, maxWidth, quality int) ([]byte, string, int, int, error) {
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err == nil {
		bounds := img.Bounds()
		w, h := bounds.Dx(), bounds.Dy()
		if w <= 0 || h <= 0 {
			return nil, "", 0, 0, fmt.Errorf("invalid image dimensions %dx%d", w, h)
		}

		resized := img
		needsReencode := format != "jpeg"
		if w > maxWidth {
			newH := int(math.Round(float64(h) * float64(maxWidth) / float64(w)))
			if newH < 1 {
				newH = 1
			}
			resized = resizeBilinear(img, maxWidth, newH)
			w, h = maxWidth, newH
			needsReencode = true
		}

		// Keep already-compact JPEGs as-is to avoid unnecessary quality loss.
		if !needsReencode && len(raw) <= 250*1024 {
			return raw, "image/jpeg", w, h, nil
		}

		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: quality}); err != nil {
			return nil, "", 0, 0, fmt.Errorf("encode jpeg: %w", err)
		}
		return buf.Bytes(), "image/jpeg", w, h, nil
	}

	// Fallback for formats not decoded by Go stdlib (e.g. WebP/AVIF): pass
	// through if detected as a valid image and within the passthrough cap.
	mimeType := detectImageMIME(raw, headerContentType)
	if mimeType == "" {
		return nil, "", 0, 0, fmt.Errorf("unsupported image format: %v", err)
	}
	if len(raw) > maxPassthroughImageBytes {
		return nil, "", 0, 0, fmt.Errorf("%s image exceeds %d byte passthrough limit", mimeType, maxPassthroughImageBytes)
	}
	return raw, mimeType, 0, 0, nil
}

func detectImageMIME(raw []byte, headerContentType string) string {
	sniffed := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(raw), ";")[0]))
	if strings.HasPrefix(sniffed, "image/") {
		return sniffed
	}
	header := strings.ToLower(strings.TrimSpace(strings.Split(headerContentType, ";")[0]))
	if strings.HasPrefix(header, "image/") {
		return header
	}
	return ""
}

// resizeBilinear scales src to dstW x dstH using bilinear interpolation.
func resizeBilinear(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	if dstW <= 0 || dstH <= 0 || srcW <= 0 || srcH <= 0 {
		return dst
	}

	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		fy := sy - float64(y0)
		if y0 < 0 {
			y0, y1, fy = 0, 0, 0
		} else if y1 >= srcH {
			y0, y1, fy = srcH-1, srcH-1, 0
		}

		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*xRatio - 0.5
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			fx := sx - float64(x0)
			if x0 < 0 {
				x0, x1, fx = 0, 0, 0
			} else if x1 >= srcW {
				x0, x1, fx = srcW-1, srcW-1, 0
			}

			r00, g00, b00, a00 := src.At(sb.Min.X+x0, sb.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(sb.Min.X+x1, sb.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(sb.Min.X+x0, sb.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(sb.Min.X+x1, sb.Min.Y+y1).RGBA()

			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy

			r := uint8((float64(r00)*w00 + float64(r10)*w10 + float64(r01)*w01 + float64(r11)*w11) / 257.0)
			g := uint8((float64(g00)*w00 + float64(g10)*w10 + float64(g01)*w01 + float64(g11)*w11) / 257.0)
			b := uint8((float64(b00)*w00 + float64(b10)*w10 + float64(b01)*w01 + float64(b11)*w11) / 257.0)
			a := uint8((float64(a00)*w00 + float64(a10)*w10 + float64(a01)*w01 + float64(a11)*w11) / 257.0)

			dst.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
		}
	}
	return dst
}
