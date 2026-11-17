package olx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const (
	maxImageBytes        = 15 * 1024 * 1024 // 15 MB per image
	imageDownloadTimeout = 30 * time.Second
)

var extToImageMIME = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".avif": "image/avif",
	".heic": "image/heic",
	".heif": "image/heic",
}

var allowedImageMIMEs = map[string]string{
	"image/jpeg": ".jpg",
	"image/jpg":  ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/avif": ".avif",
	"image/heic": ".heic",
	"image/heif": ".heic",
}

type loadedImage struct {
	filename string
	mimeType string
	data     []byte
}

// UploadListingImages implements port.OlxWriteGateway.
func (c *Client) UploadListingImages(ctx context.Context, id int, sources []string) (domain.ImageUploadResult, error) {
	if id <= 0 {
		return domain.ImageUploadResult{}, fmt.Errorf("listing id must be positive")
	}
	if len(sources) == 0 {
		return domain.ImageUploadResult{}, fmt.Errorf("at least one image file path or URL is required")
	}

	images := make([]loadedImage, 0, len(sources))
	for _, src := range sources {
		img, err := loadImageSource(ctx, src)
		if err != nil {
			return domain.ImageUploadResult{}, err
		}
		images = append(images, img)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, img := range images {
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="images[]"; filename=%q`, img.filename))
		h.Set("Content-Type", img.mimeType)
		pw, err := mw.CreatePart(h)
		if err != nil {
			return domain.ImageUploadResult{}, fmt.Errorf("build multipart part: %w", err)
		}
		if _, err := pw.Write(img.data); err != nil {
			return domain.ImageUploadResult{}, fmt.Errorf("write multipart part: %w", err)
		}
	}
	if err := mw.Close(); err != nil {
		return domain.ImageUploadResult{}, fmt.Errorf("finalize multipart form: %w", err)
	}

	endpoint := fmt.Sprintf("%s/listings/%d/image-upload", c.baseURL(), id)
	body, err := c.doAuthedContentType(ctx, http.MethodPost, endpoint, buf.Bytes(), mw.FormDataContentType(), true, true)
	if err != nil {
		return domain.ImageUploadResult{}, err
	}
	c.invalidateListingCache(id)

	out := domain.ImageUploadResult{
		ListingID: id,
		Uploaded:  len(images),
	}
	if trimmed := bytes.TrimSpace(body); len(trimmed) > 0 {
		var raw map[string]any
		if err := json.Unmarshal(trimmed, &raw); err == nil {
			out.Raw = raw
			if msg, ok := raw["message"].(string); ok {
				out.Message = msg
			}
			if imgs, ok := raw["images"].([]any); ok {
				for _, item := range imgs {
					if s, ok := item.(string); ok && s != "" {
						out.Images = append(out.Images, s)
					}
				}
			}
		}
	}
	return out, nil
}

// DeleteListingImage implements port.OlxWriteGateway.
func (c *Client) DeleteListingImage(ctx context.Context, listingID int, imageID string) (domain.ListingMutationResult, error) {
	return c.mutateListingImage(ctx, listingID, imageID, "/image-delete")
}

// SetMainListingImage implements port.OlxWriteGateway.
func (c *Client) SetMainListingImage(ctx context.Context, listingID int, imageID string) (domain.ListingMutationResult, error) {
	return c.mutateListingImage(ctx, listingID, imageID, "/image-main")
}

func (c *Client) mutateListingImage(ctx context.Context, listingID int, imageID, suffix string) (domain.ListingMutationResult, error) {
	if listingID <= 0 {
		return domain.ListingMutationResult{}, fmt.Errorf("listing id must be positive")
	}
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return domain.ListingMutationResult{}, fmt.Errorf("image_id is required")
	}
	payload, err := json.Marshal(map[string]string{"imageId": imageID})
	if err != nil {
		return domain.ListingMutationResult{}, fmt.Errorf("encode image request: %w", err)
	}
	return c.mutateListingEndpoint(ctx, http.MethodPost, listingID, suffix, payload)
}

func loadImageSource(ctx context.Context, source string) (loadedImage, error) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return loadedImage{}, fmt.Errorf("image source cannot be empty")
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return downloadRemoteImage(ctx, trimmed)
	}
	return readLocalImage(trimmed)
}

func readLocalImage(filePath string) (loadedImage, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return loadedImage{}, fmt.Errorf("stat image %q: %w", filePath, err)
	}
	if info.IsDir() {
		return loadedImage{}, fmt.Errorf("image path %q is a directory", filePath)
	}
	if info.Size() > maxImageBytes {
		return loadedImage{}, fmt.Errorf("image %q is %d bytes, exceeding the 15 MB per-image limit", filePath, info.Size())
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return loadedImage{}, fmt.Errorf("read image %q: %w", filePath, err)
	}
	if len(data) == 0 {
		return loadedImage{}, fmt.Errorf("image %q is empty", filePath)
	}
	filename := filepath.Base(filePath)
	mimeType, err := resolveImageMIME(filename, "", data)
	if err != nil {
		return loadedImage{}, fmt.Errorf("image %q: %w", filePath, err)
	}
	return loadedImage{filename: filename, mimeType: mimeType, data: data}, nil
}

func downloadRemoteImage(ctx context.Context, rawURL string) (loadedImage, error) {
	dlCtx, cancel := context.WithTimeout(ctx, imageDownloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return loadedImage{}, fmt.Errorf("invalid image URL %q: %w", rawURL, err)
	}
	client := &http.Client{Timeout: imageDownloadTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return loadedImage{}, fmt.Errorf("download image %q: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return loadedImage{}, fmt.Errorf("download image %q returned HTTP %d", rawURL, resp.StatusCode)
	}
	if resp.ContentLength > maxImageBytes {
		return loadedImage{}, fmt.Errorf("remote image %q Content-Length %d exceeds 15 MB per-image limit", rawURL, resp.ContentLength)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return loadedImage{}, fmt.Errorf("read remote image %q: %w", rawURL, err)
	}
	if int64(len(data)) > maxImageBytes {
		return loadedImage{}, fmt.Errorf("remote image %q exceeds 15 MB per-image limit", rawURL)
	}
	if len(data) == 0 {
		return loadedImage{}, fmt.Errorf("remote image %q is empty", rawURL)
	}

	filename := "image"
	if parsed, err := url.Parse(rawURL); err == nil {
		if base := path.Base(parsed.Path); base != "" && base != "/" && base != "." {
			filename = base
		}
	}
	mimeType, err := resolveImageMIME(filename, resp.Header.Get("Content-Type"), data)
	if err != nil {
		return loadedImage{}, fmt.Errorf("remote image %q: %w", rawURL, err)
	}
	if filepath.Ext(filename) == "" {
		if ext, ok := allowedImageMIMEs[mimeType]; ok {
			filename += ext
		}
	}
	return loadedImage{filename: filename, mimeType: mimeType, data: data}, nil
}

func resolveImageMIME(filename, headerCT string, data []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if mimeType, ok := extToImageMIME[ext]; ok {
		return mimeType, nil
	}

	if ct := normalizeImageMIME(headerCT); ct != "" {
		return ct, nil
	}

	if len(data) > 0 {
		detected := normalizeImageMIME(http.DetectContentType(data))
		if detected != "" {
			return detected, nil
		}
	}

	return "", fmt.Errorf("unsupported image type (supported: jpeg, png, webp, avif, heic; application/octet-stream is rejected)")
}

func normalizeImageMIME(ct string) string {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	if ct == "image/jpg" {
		return "image/jpeg"
	}
	if ct == "image/heif" {
		return "image/heic"
	}
	if _, ok := allowedImageMIMEs[ct]; ok {
		return ct
	}
	return ""
}
