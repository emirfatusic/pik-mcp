package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// minimalValidWebP is a valid 1x1 lossless VP8L WebP image (base64-encoded).
const minimalValidWebPB64 = "UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA="

func syntheticImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 60) % 255),
				G: uint8((y * 60) % 255),
				B: 180,
				A: 255,
			})
		}
	}
	return img
}

func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeTestWebP(t *testing.T) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(minimalValidWebPB64)
	if err != nil {
		t.Fatalf("decode base64 webp: %v", err)
	}
	return raw
}

func TestImagePreviewDecodeResizeAndHalfBlockDimensions(t *testing.T) {
	pngBytes := encodeTestPNG(t, syntheticImage(4, 4))
	jpgBytes := encodeTestJPEG(t, syntheticImage(8, 4)) // 2:1 landscape
	webpBytes := encodeTestWebP(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/b.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpgBytes)
		case "/c.webp":
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write(webpBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	eng := newImagePreviewEngine(t.TempDir(), srv.Client())

	cases := []struct {
		name     string
		path     string
		cols     int
		rows     int
		wantCols int
		wantRows int
	}{
		{name: "4x4 PNG square", path: "/a.png", cols: 20, rows: 10, wantCols: 20, wantRows: 10},
		{name: "8x4 JPEG landscape aspect fit", path: "/b.jpg", cols: 20, rows: 10, wantCols: 20, wantRows: 5},
		{name: "WebP square", path: "/c.webp", cols: 12, rows: 6, wantCols: 12, wantRows: 6},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := eng.FetchAndRender(context.Background(), srv.URL+tc.path, tc.cols, tc.rows, ProtoHalfBlock)
			if err != nil {
				t.Fatalf("FetchAndRender(%s): %v", tc.path, err)
			}
			if !strings.Contains(out, "▀") || !strings.Contains(out, "\x1b[38;2;") {
				t.Fatalf("expected TrueColor half-block output, got: %q", out)
			}
			lines := strings.Split(out, "\n")
			if len(lines) != tc.wantRows {
				t.Fatalf("rendered row count = %d, want %d", len(lines), tc.wantRows)
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w != tc.wantCols {
					t.Fatalf("line %d display width = %d, want %d", i, w, tc.wantCols)
				}
			}
		})
	}
}

func TestImagePreviewNoColorAndProtoOffDisableNetworkFetches(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(encodeTestPNG(t, syntheticImage(4, 4)))
	}))
	defer srv.Close()

	eng := newImagePreviewEngine(t.TempDir(), srv.Client())

	// Direct ProtoOff must never hit the network.
	out, err := eng.FetchAndRender(context.Background(), srv.URL+"/photo.png", 20, 10, ProtoOff)
	if err != nil || out != "" {
		t.Fatalf("ProtoOff: want empty/nil, got out=%q err=%v", out, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("ProtoOff made %d HTTP requests, want 0", hits.Load())
	}

	// NO_COLOR with ProtoAuto must resolve to ProtoOff and trigger zero fetches in detailModel.
	t.Setenv("NO_COLOR", "1")
	origProfile := detectColorProfile
	detectColorProfile = func() termenv.Profile { return termenv.TrueColor }
	defer func() { detectColorProfile = origProfile }()

	if got := resolveInlineProtocol(ProtoAuto); got != ProtoOff {
		t.Fatalf("NO_COLOR resolveInlineProtocol = %q, want off", got)
	}
	if got := resolveLightboxProtocol(ProtoAuto); got != ProtoOff {
		t.Fatalf("NO_COLOR resolveLightboxProtocol = %q, want off", got)
	}

	d := newDetail(domain.Ad{ID: 101, Title: "Test", Images: []string{srv.URL + "/photo.png"}}, 120, 30)
	d.imgEngine = eng
	d.imgProto = ProtoAuto
	if cmd := d.fetchCurrentPreviewCmd(context.Background(), imageTargetSearchDetail); cmd != nil {
		t.Fatal("expected nil preview cmd when NO_COLOR is set")
	}
	if !strings.Contains(d.View(), "[Photos: 1 — press 'o' to open in browser]") {
		t.Fatalf("expected degraded photo notice in View:\n%s", d.View())
	}
	if hits.Load() != 0 {
		t.Fatalf("NO_COLOR made %d HTTP requests, want 0", hits.Load())
	}
}

func TestImagePreviewDiskCacheHitAvoidsSecondHTTPRequest(t *testing.T) {
	var hits atomic.Int32
	pngBytes := encodeTestPNG(t, syntheticImage(4, 4))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	eng1 := newImagePreviewEngine(cacheDir, srv.Client())
	if _, err := eng1.FetchAndRender(context.Background(), srv.URL+"/cached.png", 16, 8, ProtoHalfBlock); err != nil {
		t.Fatalf("first fetch failed: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit after first fetch, got %d", hits.Load())
	}

	// Second fresh engine instance pointing to the same disk cache must not hit HTTP.
	eng2 := newImagePreviewEngine(cacheDir, srv.Client())
	if _, err := eng2.FetchAndRender(context.Background(), srv.URL+"/cached.png", 20, 10, ProtoHalfBlock); err != nil {
		t.Fatalf("second fetch from disk cache failed: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected disk cache hit (still 1 HTTP request), got %d", hits.Load())
	}
}

func TestImagePreviewRejectsOversizedAndNonImageContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html>not an image</html>"))
		case "/huge":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(bytes.Repeat([]byte("A"), 2048))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	eng := newImagePreviewEngine(t.TempDir(), srv.Client())
	eng.maxBodyBytes = 1024 // small cap for fast deterministic test

	if _, err := eng.FetchAndRender(context.Background(), srv.URL+"/html", 16, 8, ProtoHalfBlock); err == nil {
		t.Fatal("expected non-image Content-Type to be rejected")
	}
	if _, err := eng.FetchAndRender(context.Background(), srv.URL+"/huge", 16, 8, ProtoHalfBlock); err == nil {
		t.Fatal("expected oversized body to be rejected")
	}
	if _, err := eng.FetchAndRender(context.Background(), srv.URL+"/missing", 16, 8, ProtoHalfBlock); err == nil {
		t.Fatal("expected 404 to fail")
	}
}

func TestImagePreviewKittyAndSixelEncodersAndProtocolDetection(t *testing.T) {
	img := syntheticImage(16, 16)

	kittyOut, err := renderKitty(img, 20, 10)
	if err != nil {
		t.Fatalf("renderKitty: %v", err)
	}
	if !strings.HasPrefix(kittyOut, "\x1b_Ga=T,f=100,c=20,r=10,q=2,") || !strings.HasSuffix(kittyOut, "\x1b\\") {
		t.Fatalf("unexpected kitty sequence: %q", kittyOut[:min(len(kittyOut), 64)])
	}

	sixelOut := renderSixel(img, 20, 10)
	if !strings.HasPrefix(sixelOut, "\x1bPq") || !strings.HasSuffix(sixelOut, "\x1b\\") {
		t.Fatalf("unexpected sixel sequence: %q", sixelOut[:min(len(sixelOut), 64)])
	}

	origProfile := detectColorProfile
	detectColorProfile = func() termenv.Profile { return termenv.TrueColor }
	defer func() { detectColorProfile = origProfile }()

	t.Setenv("NO_COLOR", "")
	t.Setenv("TMUX", "")
	t.Setenv("STY", "")
	t.Setenv("KITTY_WINDOW_ID", "1")
	t.Setenv("TERM", "xterm-kitty")
	t.Setenv("TERM_PROGRAM", "")
	if got := resolveLightboxProtocol(ProtoAuto); got != ProtoKitty {
		t.Fatalf("expected kitty lightbox protocol, got %q", got)
	}
	if got := resolveInlineProtocol(ProtoAuto); got != ProtoHalfBlock {
		t.Fatalf("expected halfblock inline protocol, got %q", got)
	}

	// Inside tmux, auto lightbox falls back to halfblock.
	t.Setenv("TMUX", "/tmp/tmux-1000/default,123,0")
	if got := resolveLightboxProtocol(ProtoAuto); got != ProtoHalfBlock {
		t.Fatalf("expected halfblock inside tmux, got %q", got)
	}

	// Sixel detection outside tmux.
	t.Setenv("TMUX", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("TERM", "foot")
	if got := resolveLightboxProtocol(ProtoAuto); got != ProtoSixel {
		t.Fatalf("expected sixel lightbox protocol for foot, got %q", got)
	}
}

func TestConfigPersistsImagePreviewPreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "olx-ba", "tui.json")
	cfg := defaultConfig()
	cfg.ImagePreview = ProtoKitty
	if err := saveConfigTo(path, cfg); err != nil {
		t.Fatalf("saveConfigTo: %v", err)
	}
	got, err := loadConfigFrom(path)
	if err != nil {
		t.Fatalf("loadConfigFrom: %v", err)
	}
	if got.ImagePreview != ProtoKitty {
		t.Fatalf("reloaded ImagePreview = %q, want %q", got.ImagePreview, ProtoKitty)
	}

	// Invalid value falls back to ProtoAuto.
	if s := sanitize(mcpConfig{ImagePreview: "bogus"}); s.ImagePreview != ProtoAuto {
		t.Fatalf("sanitize invalid ImagePreview = %q, want %q", s.ImagePreview, ProtoAuto)
	}
}

func TestDetailModelGalleryNavigationLightboxAndResponsiveLayout(t *testing.T) {
	var hits atomic.Int32
	pngBytes := encodeTestPNG(t, syntheticImage(8, 8))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/broken.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	eng := newImagePreviewEngine(t.TempDir(), srv.Client())
	ad := domain.Ad{
		ID:    55,
		Title: "ThinkPad X1 Carbon",
		Price: 1500,
		Images: []string{
			srv.URL + "/photo1.png",
			srv.URL + "/broken.png",
		},
	}

	d := newDetail(ad, 120, 30)
	d.imgEngine = eng
	d.imgProto = ProtoHalfBlock
	d.previewOpen = true

	// Initial fetch loads photo 1.
	cmd := d.fetchCurrentPreviewCmd(context.Background(), imageTargetSearchDetail)
	if cmd == nil {
		t.Fatal("expected preview fetch cmd")
	}
	msg, ok := cmd().(imagePreviewMsg)
	if !ok {
		t.Fatalf("expected imagePreviewMsg, got %T", msg)
	}
	d.applyImagePreview(msg)

	wideView := d.View()
	if !strings.Contains(wideView, "Photo 1 / 2") || !strings.Contains(wideView, "▀") {
		t.Fatalf("expected side-by-side preview card with Photo 1 / 2:\n%s", wideView)
	}

	// Narrow terminal (< 100 cols) still renders inline top preview block.
	d.width = 80
	narrowView := d.View()
	if !strings.Contains(narrowView, "Photo 1 / 2") {
		t.Fatalf("expected top preview block on narrow terminal:\n%s", narrowView)
	}
	d.width = 120

	// Press ']' to navigate to photo 2 (404 -> clean [Image unavailable] placeholder).
	cmd, handled := d.handleImageKey(context.Background(), imageTargetSearchDetail, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("]")})
	if !handled || cmd == nil {
		t.Fatal("expected ']' to advance photo and trigger fetch")
	}
	d.applyImagePreview(cmd().(imagePreviewMsg))
	if !strings.Contains(d.View(), "Photo 2 / 2") || !strings.Contains(d.View(), "[Image unavailable]") {
		t.Fatalf("expected Photo 2 / 2 unavailable placeholder:\n%s", d.View())
	}

	// Press '[' to go back to photo 1 (served from in-memory cache, zero extra HTTP!).
	hitsBefore := hits.Load()
	cmd, handled = d.handleImageKey(context.Background(), imageTargetSearchDetail, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("[")})
	if !handled {
		t.Fatal("expected '[' to be handled")
	}
	if cmd != nil {
		d.applyImagePreview(cmd().(imagePreviewMsg))
	}
	if hits.Load() != hitsBefore {
		t.Fatalf("expected photo 1 to be cached, hits went %d -> %d", hitsBefore, hits.Load())
	}

	// Press 'P' to open lightbox, then Esc to close.
	cmd, handled = d.handleImageKey(context.Background(), imageTargetSearchDetail, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	if !handled || !d.lightboxOpen {
		t.Fatal("expected 'P' to open lightbox")
	}
	if cmd != nil {
		d.applyImagePreview(cmd().(imagePreviewMsg))
	}
	lbView := d.View()
	if !strings.Contains(lbView, "Photo 1 / 2") || !strings.Contains(lbView, "esc/P close") {
		t.Fatalf("unexpected lightbox view:\n%s", lbView)
	}

	_, handled = d.handleImageKey(context.Background(), imageTargetSearchDetail, tea.KeyMsg{Type: tea.KeyEsc})
	if !handled || d.lightboxOpen {
		t.Fatal("expected Esc to close lightbox")
	}

	// Press 'p' to hide inline preview panel.
	_, handled = d.handleImageKey(context.Background(), imageTargetSearchDetail, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if !handled || d.previewOpen {
		t.Fatal("expected 'p' to toggle preview off")
	}
}

func TestImagesModalInlineThumbnailPreview(t *testing.T) {
	pngBytes := encodeTestPNG(t, syntheticImage(8, 8))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	eng := newImagePreviewEngine(t.TempDir(), srv.Client())
	ad := domain.Ad{ID: 77, Title: "Camera", Images: []string{srv.URL + "/1.png", srv.URL + "/2.png"}}
	im := newImagesEditModal(ad, &domain.ListingDetail{ID: 77, Images: ad.Images})
	im.imgEngine = eng
	im.imgProto = ProtoHalfBlock
	im.previewOpen = true

	cmd := im.fetchSelectedPreviewCmd(context.Background())
	if cmd == nil {
		t.Fatal("expected modal preview fetch cmd")
	}
	im.applyImagePreview(cmd().(imagePreviewMsg))
	view := im.View(110, 26, true)
	if !strings.Contains(view, "Photo 1 / 2") || !strings.Contains(view, "▀") {
		t.Fatalf("expected inline thumbnail in images modal:\n%s", view)
	}
}
