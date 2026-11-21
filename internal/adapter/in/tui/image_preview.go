package tui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ImageProtocol selects how listing photos are rendered inside the TUI.
type ImageProtocol string

const (
	ProtoAuto      ImageProtocol = "auto"
	ProtoHalfBlock ImageProtocol = "halfblock"
	ProtoKitty     ImageProtocol = "kitty"
	ProtoSixel     ImageProtocol = "sixel"
	ProtoOff       ImageProtocol = "off"
)

func validImageProtocol(p ImageProtocol) bool {
	switch p {
	case ProtoAuto, ProtoHalfBlock, ProtoKitty, ProtoSixel, ProtoOff:
		return true
	default:
		return false
	}
}

type imagePreviewTarget int

const (
	imageTargetSearchDetail imagePreviewTarget = iota
	imageTargetAccountDetail
	imageTargetAccountModal
)

type imagePreviewMsg struct {
	target    imagePreviewTarget
	listingID int
	index     int
	url       string
	cols      int
	rows      int
	lightbox  bool
	rendered  string // pre-rendered ANSI lines for target width/height
	err       string
}

type imageResizeDebounceMsg struct {
	target imagePreviewTarget
	seq    int
}

const (
	imageHTTPTimeout    = 5 * time.Second
	imageMaxBodyBytes   = 10 * 1024 * 1024 // 10 MB
	imageMaxCacheBytes  = 50 * 1024 * 1024 // 50 MB
	imageMaxDecodedMem  = 24
	imageMaxRenderedMem = 64
	kittyDeleteAllSeq   = "\x1b_Ga=d,q=2\x1b\\"
)

// detectColorProfile is a package variable so unit tests can simulate
// TrueColor vs. non-TrueColor terminals deterministically.
var detectColorProfile = func() termenv.Profile {
	return termenv.ColorProfile()
}

// resolveInlineProtocol returns the effective protocol for inline panels inside
// Bubble Tea layouts. Inline views always use half-block Unicode (or off) to
// avoid cell-width desync and ghost graphics during scrolling.
func resolveInlineProtocol(pref ImageProtocol) ImageProtocol {
	switch pref {
	case ProtoOff:
		return ProtoOff
	case ProtoHalfBlock, ProtoKitty, ProtoSixel:
		return ProtoHalfBlock
	default: // ProtoAuto or empty
		if os.Getenv("NO_COLOR") != "" {
			return ProtoOff
		}
		if detectColorProfile() < termenv.TrueColor {
			return ProtoOff
		}
		return ProtoHalfBlock
	}
}

// resolveLightboxProtocol returns the effective protocol for the full-frame
// lightbox modal (`P`), upgrading to Kitty or Sixel when supported.
func resolveLightboxProtocol(pref ImageProtocol) ImageProtocol {
	switch pref {
	case ProtoOff:
		return ProtoOff
	case ProtoHalfBlock, ProtoKitty, ProtoSixel:
		return pref
	default: // ProtoAuto or empty
		if os.Getenv("NO_COLOR") != "" {
			return ProtoOff
		}
		if detectColorProfile() < termenv.TrueColor {
			return ProtoOff
		}
		inMux := os.Getenv("TMUX") != "" || os.Getenv("STY") != ""
		term := strings.ToLower(os.Getenv("TERM"))
		termProg := strings.ToLower(os.Getenv("TERM_PROGRAM"))
		if !inMux {
			if os.Getenv("KITTY_WINDOW_ID") != "" || term == "xterm-kitty" || termProg == "ghostty" || termProg == "wezterm" {
				return ProtoKitty
			}
			if strings.Contains(term, "sixel") || strings.Contains(term, "foot") || strings.Contains(term, "mlterm") || strings.Contains(term, "yaft") || termProg == "mintty" {
				return ProtoSixel
			}
		}
		return ProtoHalfBlock
	}
}

// kittyClearCmd emits the Kitty Graphics Protocol delete-all escape sequence so
// closing a Kitty lightbox leaves no ghost graphics on screen.
func kittyClearCmd() tea.Cmd {
	return func() tea.Msg {
		_, _ = io.WriteString(os.Stdout, kittyDeleteAllSeq)
		return nil
	}
}

type renderCacheKey struct {
	url   string
	cols  int
	rows  int
	proto ImageProtocol
}

type imagePreviewEngine struct {
	client        *http.Client
	cacheDir      string
	maxBodyBytes  int64
	maxCacheBytes int64

	mu           sync.Mutex
	decoded      map[string]image.Image
	decodedOrder []string
	rendered     map[renderCacheKey]string
	renderOrder  []renderCacheKey
}

var (
	defaultImgEngineOnce sync.Once
	defaultImgEngine     *imagePreviewEngine
)

func defaultImagePreviewEngine() *imagePreviewEngine {
	defaultImgEngineOnce.Do(func() {
		cacheDir := ""
		if base, err := os.UserCacheDir(); err == nil && base != "" {
			cacheDir = filepath.Join(base, "olx-ba", "images")
		}
		defaultImgEngine = newImagePreviewEngine(cacheDir, nil)
	})
	return defaultImgEngine
}

func newImagePreviewEngine(cacheDir string, client *http.Client) *imagePreviewEngine {
	if client == nil {
		client = &http.Client{Timeout: imageHTTPTimeout}
	}
	return &imagePreviewEngine{
		client:        client,
		cacheDir:      cacheDir,
		maxBodyBytes:  imageMaxBodyBytes,
		maxCacheBytes: imageMaxCacheBytes,
		decoded:       make(map[string]image.Image),
		rendered:      make(map[renderCacheKey]string),
	}
}

// FetchAndRender fetches (via disk cache or HTTP), decodes, scales, and renders
// an image URL for the target terminal grid. Returns empty string without any
// network activity if proto == ProtoOff.
func (e *imagePreviewEngine) FetchAndRender(ctx context.Context, rawURL string, cols, rows int, proto ImageProtocol) (string, error) {
	if proto == ProtoOff {
		return "", nil
	}
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", errors.New("empty image URL")
	}
	cols = max(cols, 4)
	rows = max(rows, 2)

	rkey := renderCacheKey{url: rawURL, cols: cols, rows: rows, proto: proto}
	e.mu.Lock()
	if hit, ok := e.rendered[rkey]; ok {
		e.mu.Unlock()
		return hit, nil
	}
	img, hasDecoded := e.decoded[rawURL]
	e.mu.Unlock()

	if !hasDecoded {
		raw, err := e.fetchBytes(ctx, rawURL)
		if err != nil {
			return "", err
		}
		decoded, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return "", fmt.Errorf("decode image: %w", err)
		}
		img = decoded
		e.putDecoded(rawURL, img)
	}

	out, err := renderImage(img, cols, rows, proto)
	if err != nil {
		return "", err
	}
	e.putRendered(rkey, out)
	return out, nil
}

// RenderCached re-renders an already-decoded image in memory without touching
// the network or disk cache. Used on debounced window resize events.
func (e *imagePreviewEngine) RenderCached(rawURL string, cols, rows int, proto ImageProtocol) (string, bool) {
	if proto == ProtoOff || rawURL == "" {
		return "", false
	}
	cols = max(cols, 4)
	rows = max(rows, 2)

	rkey := renderCacheKey{url: rawURL, cols: cols, rows: rows, proto: proto}
	e.mu.Lock()
	if hit, ok := e.rendered[rkey]; ok {
		e.mu.Unlock()
		return hit, true
	}
	img, ok := e.decoded[rawURL]
	e.mu.Unlock()
	if !ok {
		return "", false
	}
	out, err := renderImage(img, cols, rows, proto)
	if err != nil {
		return "", false
	}
	e.putRendered(rkey, out)
	return out, true
}

func (e *imagePreviewEngine) putDecoded(url string, img image.Image) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.decoded[url]; !exists {
		e.decodedOrder = append(e.decodedOrder, url)
	}
	e.decoded[url] = img
	for len(e.decodedOrder) > imageMaxDecodedMem {
		evict := e.decodedOrder[0]
		e.decodedOrder = e.decodedOrder[1:]
		delete(e.decoded, evict)
	}
}

func (e *imagePreviewEngine) putRendered(key renderCacheKey, val string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.rendered[key]; !exists {
		e.renderOrder = append(e.renderOrder, key)
	}
	e.rendered[key] = val
	for len(e.renderOrder) > imageMaxRenderedMem {
		evict := e.renderOrder[0]
		e.renderOrder = e.renderOrder[1:]
		delete(e.rendered, evict)
	}
}

func (e *imagePreviewEngine) cachePath(rawURL string) string {
	if e.cacheDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(e.cacheDir, hex.EncodeToString(sum[:])+".img")
}

func (e *imagePreviewEngine) fetchBytes(ctx context.Context, rawURL string) ([]byte, error) {
	if path := e.cachePath(rawURL); path != "" {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			now := time.Now()
			_ = os.Chtimes(path, now, now)
			return data, nil
		}
	}

	reqCtx, cancel := context.WithTimeout(ctx, imageHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid image URL: %w", err)
	}
	req.Header.Set("User-Agent", "pik-mcp/tui")
	req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/*;q=0.8")

	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch image: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image HTTP %d", resp.StatusCode)
	}

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	if !strings.HasPrefix(ct, "image/") {
		return nil, fmt.Errorf("unexpected Content-Type %q", ct)
	}

	limit := e.maxBodyBytes
	if limit <= 0 {
		limit = imageMaxBodyBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("image exceeds %d MB limit", limit/(1024*1024))
	}
	if len(data) == 0 {
		return nil, errors.New("empty image body")
	}

	e.writeDiskCache(rawURL, data)
	return data, nil
}

func (e *imagePreviewEngine) writeDiskCache(rawURL string, data []byte) {
	path := e.cachePath(rawURL)
	if path == "" {
		return
	}
	if err := os.MkdirAll(e.cacheDir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(e.cacheDir, "img-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	e.pruneDiskCache()
}

func (e *imagePreviewEngine) pruneDiskCache() {
	if e.cacheDir == "" || e.maxCacheBytes <= 0 {
		return
	}
	entries, err := os.ReadDir(e.cacheDir)
	if err != nil {
		return
	}
	type cacheFile struct {
		path  string
		size  int64
		mtime time.Time
	}
	var files []cacheFile
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".img") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, cacheFile{
			path:  filepath.Join(e.cacheDir, entry.Name()),
			size:  info.Size(),
			mtime: info.ModTime(),
		})
		total += info.Size()
	}
	if total <= e.maxCacheBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].mtime.Before(files[j].mtime)
	})
	for _, f := range files {
		if total <= e.maxCacheBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}

func renderImage(img image.Image, cols, rows int, proto ImageProtocol) (string, error) {
	switch proto {
	case ProtoOff:
		return "", nil
	case ProtoKitty:
		return renderKitty(img, cols, rows)
	case ProtoSixel:
		return renderSixel(img, cols, rows), nil
	default:
		return renderHalfBlock(img, cols, rows), nil
	}
}

// resizeAspectFit scales src into a new RGBA image that fits inside maxW×maxH
// while preserving aspect ratio. Transparent pixels are composited onto a dark
// neutral backdrop so they render cleanly in terminal cells.
func resizeAspectFit(src image.Image, maxW, maxH int) *image.RGBA {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	maxW = max(maxW, 1)
	maxH = max(maxH, 1)

	scale := math.Min(float64(maxW)/float64(srcW), float64(maxH)/float64(srcH))
	dstW := max(int(math.Round(float64(srcW)*scale)), 1)
	dstH := max(int(math.Round(float64(srcH)*scale)), 1)
	if dstW > maxW {
		dstW = maxW
	}
	if dstH > maxH {
		dstH = maxH
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	bg := color.RGBA{R: 24, G: 24, B: 28, A: 255}
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i] = bg.R
		dst.Pix[i+1] = bg.G
		dst.Pix[i+2] = bg.B
		dst.Pix[i+3] = bg.A
	}
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	return dst
}

// renderHalfBlock encodes img into Unicode upper-half-block (`▀`) lines using
// 24-bit TrueColor foreground (top pixel) and background (bottom pixel) ANSI
// escapes. Each terminal row encodes 2 vertical pixels.
func renderHalfBlock(img image.Image, cols, rows int) string {
	cols = max(cols, 1)
	rows = max(rows, 1)
	rgba := resizeAspectFit(img, cols, rows*2)
	w, h := rgba.Bounds().Dx(), rgba.Bounds().Dy()

	var sb strings.Builder
	// Rough pre-allocation to minimize reallocations.
	sb.Grow(w * ((h + 1) / 2) * 28)

	for y := 0; y < h; y += 2 {
		if y > 0 {
			sb.WriteByte('\n')
		}
		hasBottom := y+1 < h
		var lastFG, lastBG [3]uint8
		haveLast := false

		for x := 0; x < w; x++ {
			tOff := rgba.PixOffset(x, y)
			fg := [3]uint8{rgba.Pix[tOff], rgba.Pix[tOff+1], rgba.Pix[tOff+2]}

			if hasBottom {
				bOff := rgba.PixOffset(x, y+1)
				bg := [3]uint8{rgba.Pix[bOff], rgba.Pix[bOff+1], rgba.Pix[bOff+2]}
				if !haveLast || fg != lastFG || bg != lastBG {
					sb.WriteString("\x1b[38;2;")
					writeUint8(&sb, fg[0])
					sb.WriteByte(';')
					writeUint8(&sb, fg[1])
					sb.WriteByte(';')
					writeUint8(&sb, fg[2])
					sb.WriteString(";48;2;")
					writeUint8(&sb, bg[0])
					sb.WriteByte(';')
					writeUint8(&sb, bg[1])
					sb.WriteByte(';')
					writeUint8(&sb, bg[2])
					sb.WriteByte('m')
					lastFG, lastBG = fg, bg
					haveLast = true
				}
			} else {
				if !haveLast || fg != lastFG {
					sb.WriteString("\x1b[38;2;")
					writeUint8(&sb, fg[0])
					sb.WriteByte(';')
					writeUint8(&sb, fg[1])
					sb.WriteByte(';')
					writeUint8(&sb, fg[2])
					sb.WriteString(";49m")
					lastFG = fg
					haveLast = true
				}
			}
			sb.WriteString("▀")
		}
		sb.WriteString("\x1b[0m")
	}
	return sb.String()
}

func writeUint8(sb *strings.Builder, v uint8) {
	sb.WriteString(strconv.Itoa(int(v)))
}

// renderKitty encodes img as a chunked PNG payload using the Kitty Graphics
// Protocol. Intended for full-frame lightbox display where the overlay is
// explicitly cleared on close via kittyClearCmd.
func renderKitty(img image.Image, cols, rows int) (string, error) {
	maxW := min(max(cols*8, 64), 960)
	maxH := min(max(rows*16, 64), 640)
	rgba := resizeAspectFit(img, maxW, maxH)

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, rgba); err != nil {
		return "", fmt.Errorf("encode kitty png: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	const chunkSize = 4096
	var sb strings.Builder
	sb.Grow(len(encoded) + 256)
	for offset := 0; offset < len(encoded); offset += chunkSize {
		end := min(offset+chunkSize, len(encoded))
		more := 0
		if end < len(encoded) {
			more = 1
		}
		if offset == 0 {
			fmt.Fprintf(&sb, "\x1b_Ga=T,f=100,c=%d,r=%d,q=2,m=%d;%s\x1b\\", cols, rows, more, encoded[offset:end])
		} else {
			fmt.Fprintf(&sb, "\x1b_Gm=%d;%s\x1b\\", more, encoded[offset:end])
		}
	}
	return sb.String(), nil
}

// renderSixel encodes img into a pure-Go Sixel DCS stream using a 6×6×6 web
// color cube palette with simple run-length encoding.
func renderSixel(img image.Image, cols, rows int) string {
	maxW := min(max(cols*8, 48), 640)
	maxH := min(max(rows*16, 48), 480)
	rgba := resizeAspectFit(img, maxW, maxH)
	w, h := rgba.Bounds().Dx(), rgba.Bounds().Dy()

	// Quantize pixels into 6×6×6 cube (216 indices).
	indices := make([]uint8, w*h)
	used := make([]bool, 216)
	for y := range h {
		for x := range w {
			off := rgba.PixOffset(x, y)
			r := int(rgba.Pix[off]) * 5 / 255
			g := int(rgba.Pix[off+1]) * 5 / 255
			b := int(rgba.Pix[off+2]) * 5 / 255
			idx := uint8(r*36 + g*6 + b)
			indices[y*w+x] = idx
			used[idx] = true
		}
	}

	var sb strings.Builder
	sb.WriteString("\x1bPq")
	fmt.Fprintf(&sb, "\"1;1;%d;%d", w, h)

	// Define only palette registers actually referenced in this image.
	for idx := range 216 {
		if !used[idx] {
			continue
		}
		r := (idx / 36) * 20
		g := ((idx / 6) % 6) * 20
		b := (idx % 6) * 20
		fmt.Fprintf(&sb, "#%d;2;%d;%d;%d", idx, r, g, b)
	}

	// Emit 6-pixel-tall bands.
	for bandY := 0; bandY < h; bandY += 6 {
		bandH := min(6, h-bandY)
		var bandColors [216]bool
		for dy := range bandH {
			rowOff := (bandY + dy) * w
			for x := range w {
				bandColors[indices[rowOff+x]] = true
			}
		}

		firstColor := true
		for idx := range 216 {
			if !bandColors[idx] {
				continue
			}
			if !firstColor {
				sb.WriteByte('$') // carriage return within band
			}
			firstColor = false
			fmt.Fprintf(&sb, "#%d", idx)

			var runChar byte
			runLen := 0
			flushRun := func() {
				if runLen == 0 {
					return
				}
				if runLen >= 4 {
					fmt.Fprintf(&sb, "!%d%c", runLen, runChar)
				} else {
					for range runLen {
						sb.WriteByte(runChar)
					}
				}
				runLen = 0
			}

			for x := range w {
				var bits byte
				for dy := range bandH {
					if indices[(bandY+dy)*w+x] == uint8(idx) {
						bits |= 1 << uint(dy)
					}
				}
				ch := byte(63 + bits)
				if runLen > 0 && ch == runChar {
					runLen++
				} else {
					flushRun()
					runChar = ch
					runLen = 1
				}
			}
			flushRun()
		}
		if bandY+6 < h {
			sb.WriteByte('-') // graphics newline
		}
	}

	sb.WriteString("\x1b\\")
	return sb.String()
}

// renderPreviewPlaceholder renders a clean muted placeholder box when an image
// is loading or unavailable.
func renderPreviewPlaceholder(label string, cols, rows int) string {
	cols = max(cols, 14)
	rows = max(rows, 3)
	msg := truncateWidth(label, cols)
	mid := rows / 2
	lines := make([]string, rows)
	for i := range rows {
		if i == mid {
			padLeft := max((cols-len([]rune(msg)))/2, 0)
			lines[i] = styleDim.Render(strings.Repeat(" ", padLeft) + msg)
		} else {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}
