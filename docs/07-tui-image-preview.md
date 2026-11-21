# 07 — Terminal Image Preview in TUI

**Priority:** P3 — UX, Background Services & Distribution  
**Status:** Proposed  
**Primary Surfaces:** TUI (`internal/adapter/in/tui/detail.go`, `inventory.go`, `image_preview.go`), Config (`tui.json`)

---

## 1. Problem Statement & Motivation

In `pik tui`, `detailModel` (`internal/adapter/in/tui/detail.go`) displays rich listing metadata, attributes, seller details, and descriptions, but listing photos (`ListingDetail.Images []string`) can only be viewed by pressing `o` to launch an external web browser.

When evaluating physical condition of used laptops, cars, or apartments on OLX.ba, inspecting photos is essential. Rendering an **inline terminal image gallery** inside the detail view (with automatic protocol detection and graceful fallback) lets users inspect photos without breaking keyboard flow.

---

## 2. Scope & Non-Goals

### In Scope
- Opt-in or auto-detected inline image preview in `detailModel` (both `Search` detail and `Account` detail) and in the `Account` image modal (`i`).
- Multi-protocol renderer with automatic capability detection and clean degradation:
  1. **Half-block Unicode (`▀` / `▄` with 24-bit TrueColor ANSI)** — zero terminal protocol quirks, works inside `Bubble Tea` virtual screen diffing, `tmux`, SSH, VS Code terminal, Ghostty, WezTerm, Kitty, Alacritty, and Windows Terminal!
  2. **Kitty Graphics Protocol** (optional high-res mode for Kitty / Ghostty / WezTerm when not inside unsupported multiplexers, with explicit cleanup escape sequence on scroll/exit).
  3. **Sixel** (optional high-res mode for xterm/foot/mlterm/WezTerm when detected).
- Gallery navigation inside detail view (`[` / `]` or `h` / `l` when gallery is focused, or `p` to toggle preview panel) showing `Photo 2 / 8`.
- Local disk cache for downloaded thumbnails under `<UserCacheDir>/olx-ba/images/` (bounded LRU / max size e.g. 50 MB) so scrolling back never re-downloads images.
- Toggleable in `~/.config/olx-ba/tui.json` (`image_preview: "auto" | "halfblock" | "kitty" | "sixel" | "off"`).

### Non-Goals
- Heavy CGo image libraries (`libvips`, `imagemagick`) — must remain 100% pure Go (`image/jpeg`, `image/png`, `golang.org/x/image/webp` + `golang.org/x/image/draw` for bilinear/Catmull-Rom downscaling) to preserve `CGO_ENABLED=0` cross-compilation.
- Inline image rendering in plain CLI commands (`pik search`, `pik show`) — CLI stdout stays clean text/JSON.

---

## 3. Architecture & Rendering Design

### 3.1 Why Half-Block TrueColor Is the Primary Default

Bubble Tea (`github.com/charmbracelet/bubbletea`) manages an alternate screen buffer and diffs cell strings on every `View()` call. Raw Kitty/Sixel escape sequences can desync Bubble Tea's cell-width calculations and leave ghost graphics on scroll or pane resize unless carefully cleared.

By contrast, **Unicode half-block rendering** (`▀` with foreground = top pixel RGB, background = bottom pixel RGB):
- packs **2 vertical pixels per terminal row**, producing crisp thumbnails at 40×20 cells (= 40×40 px) or 60×30 cells (= 60×60 px),
- works natively inside `lipgloss` borders, scrolling viewports, `tmux`, and SSH with zero cursor corruption,
- requires zero protocol handshakes and never leaves artifacts on screen clear.

High-resolution Kitty/Sixel can then be offered as an **explicit full-frame lightbox modal (`P`)** where Bubble Tea temporarily clears the overlay region cleanly on close (`\x1b_Ga=d\x1b\\` for Kitty).

### 3.2 Package & Component Design (`internal/adapter/in/tui/image_preview.go`)

```go
package tui

type ImageProtocol string

const (
	ProtoAuto      ImageProtocol = "auto"
	ProtoHalfBlock ImageProtocol = "halfblock"
	ProtoKitty     ImageProtocol = "kitty"
	ProtoSixel     ImageProtocol = "sixel"
	ProtoOff       ImageProtocol = "off"
)

type imagePreviewMsg struct {
	listingID int
	index     int
	url       string
	rendered  string // pre-rendered ANSI lines for target width/height
	err       string
}
```

### 3.3 Fetch, Decode & Resize Pipeline
1. **Async Bubble Tea `tea.Cmd`:** Never block the UI thread. Opening a listing triggers a background fetch of `Images[0]` only (lazy-loading subsequent photos when the user presses `[` / `]`).
2. **HTTP client safeguards:** 5-second timeout, max response body 10 MB, validate `Content-Type: image/*`, cache raw bytes on disk keyed by SHA-256 of URL.
3. **Decode & Downscale:** Decode JPEG/PNG/WebP (`golang.org/x/image/webp`), preserve aspect ratio for target `(cols, rows*2)` pixel grid using `golang.org/x/image/draw.ApproxBiLinear`.
4. **Render:** Convert resized `image.Image` into ANSI half-block string (or Kitty/Sixel payload in lightbox mode) and cache the rendered string per `(url, cols, rows)` in memory for instant scroll/resize.

---

## 4. Keybindings & UX Flow

| Context | Key | Action |
| :--- | :--- | :--- |
| Detail view (`Search` / `Account`) | `p` | Toggle inline image preview panel on/off |
| Detail view (preview visible) | `[` / `]` | Previous / Next listing photo (`Photo 1/7`) |
| Detail view | `P` | Open high-res photo lightbox (uses Kitty/Sixel if supported, else large half-block) |
| Detail view | `o` | Open listing in web browser (existing) |

Layout behavior:
- When terminal width >= 100 columns, render image preview side-by-side in the right column of `detailModel` (or top header block on narrower terminals `< 100` cols).
- If `NO_COLOR` is set or `termenv.ColorProfile() < termenv.TrueColor`, automatically degrade to `ProtoOff` (showing `[Photos: 7 — press 'o' to open in browser]`) unless explicitly overridden.

---

## 5. Edge Cases & Constraints

- **WebP images:** OLX.ba CDN serves `.webp` thumbnails frequently; adding `golang.org/x/image/webp` is mandatory so WebP decodes cleanly in pure Go.
- **Resize events (`tea.WindowSizeMsg`):** Re-render from cached decoded `image.Image` (no re-download) with a short debounce so dragging a terminal window stays smooth.
- **Broken/404 image URLs:** Render a clean muted placeholder box (`[Image unavailable]`) without disrupting the rest of `detailModel`.

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `go.mod` | Add `golang.org/x/image` (pure Go WebP + scaler). |
| 2 | `internal/adapter/in/tui/image_preview.go` | Implement disk-cached fetcher, WebP/JPEG/PNG decoder, half-block renderer, and optional Kitty/Sixel lightbox encoder. |
| 3 | `internal/adapter/in/tui/detail.go` | Integrate async `imagePreviewMsg`, `[`/`]`/`p`/`P` controls, and responsive layout. |
| 4 | `internal/adapter/in/tui/mcpconfig.go` (or `tui.json` settings) | Persist `image_preview` preference. |

---

## 7. Testing & Verification

- Unit tests (`internal/adapter/in/tui/image_preview_test.go`):
  - Synthetic 4×4 PNG/JPEG/WebP decode + aspect-ratio resize + half-block ANSI output dimensions match `(cols, rows)`.
  - `NO_COLOR` / `ProtoOff` disables network fetches completely.
  - Disk cache hit avoids second HTTP request (verified via `httptest.Server` counter).
  - Oversized body (> 10 MB) and non-image `Content-Type` rejected safely.
