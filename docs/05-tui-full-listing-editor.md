# 05 — Full Listing Creation & Editing in TUI (`Account` Tab)

**Priority:** P2 — Power-Seller & Bulk Workflows  
**Status:** Proposed  
**Primary Surfaces:** TUI (`internal/adapter/in/tui/`), Core (`internal/core/domain/seller.go`)

---

## 1. Problem Statement & Motivation

The TUI `Account` tab (`internal/adapter/in/tui/inventory.go` and `inventory_modals.go`) currently supports browsing all 5 inventory states (`active`, `finished`, `inactive`, `expired`, `hidden`) and quick actions:
- `e` — quick price edit,
- `c` / `%` — set/finish 3/7/30-day discount,
- `i` — view/promote main cover image,
- `b` / `v` / `a` / `x` / `d` — bump, hide/unhide, publish, finish, delete.

However, sellers still have to drop back to the CLI (`pik listings create --interactive`, `pik listings update`, `pik listings image upload`) to:
- create a brand-new listing,
- edit title, description, condition, location, or category attributes on an existing listing,
- upload new photos or delete unwanted photos.

Bringing full listing creation and editing into the TUI reuses existing Bubble Tea components (`picker.go`, `attributes.go`, `inventory_modals.go`) to deliver a complete keyboard-driven seller studio.

---

## 2. Scope & Non-Goals

### In Scope
- **New Listing Wizard (`n` in `Account` tab):** Multi-step form modal/subview inside `Account`:
  1. Category picker (live search via `SuggestCategories` / `FindCategories` + tree picker, then fetches `Category(id)` rules: `brand_required`, `model_required`, `show_price`, `show_condition`).
  2. Core fields form: Title, Brand/Model pickers (when applicable), Price / Po dogovoru, Condition (`new`/`used`), Listing type (`sell`/`buy`/`rent`), Canton/City picker, Quantity, SKU, Free Delivery, Description (multi-line `bubbles/textarea`).
  3. Category Attributes editor (reusing and adapting `internal/adapter/in/tui/attributes.go` for write mode with required-field indicators).
  4. Image attachment step (add local file paths with filesystem autocomplete or paste HTTP URLs; upload sequentially with progress bar after `POST /listings` creates the `DRAFT`).
  5. Review & Submit (`Save as Draft` or `Save & Publish`).
- **Full Listing Editor (`E` / `shift+e` on a selected listing):**
  - Pre-populates the same form from `ListingDetail` (`GET /listings/:id`), tracks dirty fields, sends only modified fields (or full validated payload) to `PUT /listings/:id`, and preserves the explicit `DRAFT` auto-publish confirmation warning.
- **Image Manager Enhancements (`i` modal):**
  - Add `u` (upload local file or URL via `UploadListingImages`) and `d` (delete image via `DeleteListingImage` with confirmation) alongside existing main-image promotion.

### Non-Goals
- Rich WYSIWYG HTML description editor (OLX descriptions are plain text / basic line breaks; `bubbles/textarea` is ideal).
- Drag-and-drop image upload (terminal limitation; path input + file picker covers local files).

---

## 3. Architecture & TUI State Machine

### 3.1 New View Mode in `internal/adapter/in/tui/inventory.go`

Extend `invViewMode`:
```go
type invViewMode int

const (
	invViewList invViewMode = iota
	invViewDetail
	invViewEditor // New: full-screen create/edit subview inside Account tab
)
```

### 3.2 Editor Model (`internal/adapter/in/tui/listing_editor.go`)

```go
type editorMode int

const (
	editorCreate editorMode = iota
	editorEdit
)

type editorStep int

const (
	stepCategory editorStep = iota
	stepCoreFields
	stepAttributes
	stepImages
	stepReview
)

type listingEditorModel struct {
	mode        editorMode
	step        editorStep
	listingID   int // 0 when creating, >0 when editing
	wasDraft    bool

	// Category metadata & validated attributes
	catInfo     *domain.CategoryInfo
	attrSet     domain.AttributeSet
	attrEditor  attrEditorModel // reused/adapted from attributes.go

	// Form inputs (bubbles/textinput + bubbles/textarea + picker overlays)
	title       textinput.Model
	price       textinput.Model
	sku         textinput.Model
	quantity    textinput.Model
	description textarea.Model
	// Pickers: brand, model, canton, city, state, listingType
	// Staged image paths/URLs for upload
	stagedImages []string

	submitting  bool
	statusMsg   string
	errMsg      string
}
```

### 3.3 Reuse of Existing Components
- **Pickers:** Reuse `pickerModel` (`internal/adapter/in/tui/picker.go`) for Category, Brand, Model, Canton, and City selection (`/` fuzzy filter, `enter` select).
- **Attributes:** Extend `internal/adapter/in/tui/attributes.go` with a `writeMode` flag so single-select enums, numbers, strings, and checkboxes emit `[]domain.ListingAttributeInput` (`{ID, Value}`) rather than search filter strings (`CODE:VALUE`), and visually mark `required` attributes.
- **Validation:** Call `domain.ListingWriteInput.ValidateCreate()` / `ValidateUpdate()` before dispatching any network call, highlighting missing required fields inline.

---

## 4. Keybindings & User Flow

| Context | Key | Action |
| :--- | :--- | :--- |
| `Account` inventory list | `n` | Open **Create Listing** wizard (`invViewEditor`) |
| `Account` list / detail | `e` | Quick price edit modal (existing) |
| `Account` list / detail | `E` | Open **Full Listing Editor** pre-filled from `ListingDetail` |
| `Account` image modal (`i`) | `u` / `d` / `m` | Upload image / Delete image (confirm) / Set main image |
| Inside `listingEditorModel` | `ctrl+→` / `ctrl+←` (or `F2`/`F3`) | Next / Previous wizard step |
| Inside `listingEditorModel` | `ctrl+s` | Validate & Save (Draft on create; Update on edit) |
| Inside `listingEditorModel` | `ctrl+p` | Save & Publish (from Review step, with confirmation) |
| Inside `listingEditorModel` | `esc` | Cancel with unsaved-changes confirmation prompt |

---

## 5. Edge Cases & UX Safeguards

- **Unsaved changes guard:** Pressing `esc` or switching tabs (`tab`) when `dirty == true` prompts `Discard unsaved changes? (y/n)`.
- **Category change in edit mode:** OLX.ba generally restricts changing categories or resets category-specific attributes; disable category change in `editorEdit` (or warn that attributes will reset).
- **Large image uploads:** Validate local file existence and the 15 MB OLX limit client-side (matching `internal/adapter/out/olx/images.go`) before starting upload; display per-image upload progress (`Uploading 2/4...`).
- **Narrow terminals:** Stack form fields vertically and use scrollable viewport rendering (matching `detail.go`) so the editor remains usable at 80×24.

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/adapter/in/tui/attributes.go` | Support write-mode attribute editing (`[]domain.ListingAttributeInput`, required badges). |
| 2 | `internal/adapter/in/tui/listing_editor.go` | Implement `listingEditorModel` multi-step create/edit subview + validation + async submit commands. |
| 3 | `internal/adapter/in/tui/inventory_modals.go` | Add image upload (`u`) and delete (`d`) actions to the image modal. |
| 4 | `internal/adapter/in/tui/inventory.go`, `keymap.go` | Wire `n` (new), `E` (full edit), and `invViewEditor` routing + help bar entries. |

---

## 7. Testing & Verification

- Bubble Tea state-machine tests (`internal/adapter/in/tui/listing_editor_test.go`):
  - Step navigation (`stepCategory → stepCoreFields → stepAttributes → stepImages → stepReview`).
  - Required-field validation blocks submission when title/category/required attributes are empty.
  - Edit mode pre-populates from `ListingDetail` and triggers `DRAFT` auto-publish confirmation when `wasDraft == true`.
  - Unsaved-changes guard on `esc`.
  - Mock `OlxWriteGateway` verifies exact `CreateListing` + `UploadListingImages` + `PublishListing` sequence.
