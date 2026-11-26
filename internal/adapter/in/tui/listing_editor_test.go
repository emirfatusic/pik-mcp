package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

type editorTestGateway struct {
	sellerWriteStubGateway

	categories    []domain.Category
	suggestions   []domain.CategorySuggestion
	catDetails    map[int]domain.CategoryDetail
	catAttrs      map[int][]domain.CategoryAttribute
	brands        map[int][]domain.Brand
	models        map[int][]domain.Model
	countries     []domain.Country
	cities        map[int][]domain.City

	createdInputs []domain.ListingWriteInput
	updatedInputs []struct {
		id    int
		input domain.ListingWriteInput
	}
	uploadedBatches []struct {
		id      int
		sources []string
	}
	deletedImages []struct {
		id      int
		imageID string
	}
	mainImages []struct {
		id      int
		imageID string
	}
	publishedIDs []int
	nextCreatedID int
	callLog       []string
}

func (g *editorTestGateway) Categories(context.Context) ([]domain.Category, error) {
	return g.categories, nil
}

func (g *editorTestGateway) CategoryAttributes(_ context.Context, catID int) ([]domain.CategoryAttribute, error) {
	return g.catAttrs[catID], nil
}

func (g *editorTestGateway) Brands(_ context.Context, catID int) ([]domain.Brand, domain.BrandMeta, error) {
	return g.brands[catID], domain.BrandMeta{}, nil
}

func (g *editorTestGateway) Models(_ context.Context, _, brandID int) ([]domain.Model, error) {
	return g.models[brandID], nil
}

func (g *editorTestGateway) Locations(context.Context) ([]domain.Country, error) {
	return g.countries, nil
}

func (g *editorTestGateway) Cities(_ context.Context, cantonID int) ([]domain.City, error) {
	return g.cities[cantonID], nil
}

// PikDiscoveryGateway implementation.
func (g *editorTestGateway) SuggestCategories(_ context.Context, _ string) ([]domain.CategorySuggestion, error) {
	return g.suggestions, nil
}
func (g *editorTestGateway) FindCategories(_ context.Context, _ string) ([]domain.CategoryMatch, error) {
	return nil, nil
}
func (g *editorTestGateway) CategoryChildren(_ context.Context, _ int) ([]domain.CategoryDetail, error) {
	return nil, nil
}
func (g *editorTestGateway) Category(_ context.Context, id int) (domain.CategoryDetail, error) {
	if d, ok := g.catDetails[id]; ok {
		return d, nil
	}
	return domain.CategoryDetail{ID: id, Name: "Category", ShowPrice: true, ShowCondition: true}, nil
}
func (g *editorTestGateway) AllCities(context.Context) ([]domain.Country, error) {
	return g.countries, nil
}
func (g *editorTestGateway) City(_ context.Context, id int) (domain.CityDetail, error) {
	return domain.CityDetail{ID: id}, nil
}
func (g *editorTestGateway) Countries(context.Context) ([]domain.Country, error) {
	return g.countries, nil
}
func (g *editorTestGateway) UserListings(_ context.Context, _ string, _ int) (domain.SearchResult, error) {
	return domain.SearchResult{}, nil
}

// PikWriteGateway overrides.
func (g *editorTestGateway) CreateListing(_ context.Context, in domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	g.callLog = append(g.callLog, "create")
	g.createdInputs = append(g.createdInputs, in)
	id := g.nextCreatedID
	if id <= 0 {
		id = 9001
	}
	return domain.ListingMutationResult{ID: id, Message: "draft created"}, nil
}

func (g *editorTestGateway) UpdateListing(_ context.Context, id int, in domain.ListingWriteInput) (domain.ListingMutationResult, error) {
	g.callLog = append(g.callLog, "update")
	g.updatedInputs = append(g.updatedInputs, struct {
		id    int
		input domain.ListingWriteInput
	}{id: id, input: in})
	return domain.ListingMutationResult{ID: id, Message: "listing updated"}, nil
}

func (g *editorTestGateway) PublishListing(_ context.Context, id int) (domain.ListingMutationResult, error) {
	g.callLog = append(g.callLog, "publish")
	g.publishedIDs = append(g.publishedIDs, id)
	return domain.ListingMutationResult{ID: id, Message: "listing published"}, nil
}

func (g *editorTestGateway) UploadListingImages(_ context.Context, id int, sources []string) (domain.ImageUploadResult, error) {
	g.callLog = append(g.callLog, "upload")
	g.uploadedBatches = append(g.uploadedBatches, struct {
		id      int
		sources []string
	}{id: id, sources: append([]string(nil), sources...)})
	return domain.ImageUploadResult{ListingID: id, Uploaded: len(sources)}, nil
}

func (g *editorTestGateway) DeleteListingImage(_ context.Context, listingID int, imageID string) (domain.ListingMutationResult, error) {
	g.callLog = append(g.callLog, "image_delete")
	g.deletedImages = append(g.deletedImages, struct {
		id      int
		imageID string
	}{id: listingID, imageID: imageID})
	return domain.ListingMutationResult{ID: listingID, Message: "image deleted"}, nil
}

func (g *editorTestGateway) SetMainListingImage(_ context.Context, listingID int, imageID string) (domain.ListingMutationResult, error) {
	g.callLog = append(g.callLog, "image_main")
	g.mainImages = append(g.mainImages, struct {
		id      int
		imageID string
	}{id: listingID, imageID: imageID})
	return domain.ListingMutationResult{ID: listingID, Message: "main image updated"}, nil
}

func newEditorTestGateway() *editorTestGateway {
	return &editorTestGateway{
		sellerWriteStubGateway: sellerWriteStubGateway{
			accountOnlyStubGateway: accountOnlyStubGateway{
				authStubGateway: authStubGateway{
					status: domain.AuthStatus{Authenticated: true, Source: domain.AuthSourceFile, Username: "proseller"},
				},
				listings: map[domain.ListingState][]domain.Ad{
					domain.ListingStateActive: {
						{ID: 501, Title: "iPhone 15 Pro", CategoryID: 23, Price: 1800, DisplayPrice: "1.800 KM", Status: "active"},
					},
					domain.ListingStateInactive: {
						{ID: 502, Title: "Draft ThinkPad", CategoryID: 39, Price: 1200, DisplayPrice: "1.200 KM", Status: "inactive"},
					},
				},
				detailByID: map[int]domain.ListingDetail{
					501: {
						ID:          501,
						Title:       "iPhone 15 Pro",
						CategoryID:  23,
						Category:    domain.Ref{ID: 23, Name: "Mobiteli"},
						Brand:       domain.Ref{ID: 5, Name: "Apple"},
						Price:       1800,
						State:       "used",
						ListingType: "sell",
						Status:      "active",
						Additional:  domain.Additional{Description: "Mint condition"},
						Images: []string{
							"https://cdn.olx.ba/artikli/501/photo-a.jpg",
							"https://cdn.olx.ba/artikli/501/photo-b.jpg",
						},
					},
					502: {
						ID:          502,
						Title:       "Draft ThinkPad",
						CategoryID:  39,
						Category:    domain.Ref{ID: 39, Name: "Laptopi"},
						Price:       1200,
						State:       "used",
						ListingType: "sell",
						Status:      "inactive",
						Additional:  domain.Additional{Description: "Initial draft description"},
						Attributes: []domain.Attribute{
							{ID: 101, Code: "ram", Name: "RAM", Value: "16 GB"},
						},
					},
				},
			},
		},
		categories: []domain.Category{
			{ID: 23, Name: "Mobiteli"},
			{ID: 39, Name: "Laptopi"},
		},
		suggestions: []domain.CategorySuggestion{
			{ID: 23, Name: "Mobiteli", ParentCategories: []string{"Tehnika"}},
		},
		catDetails: map[int]domain.CategoryDetail{
			23: {
				ID:            23,
				Name:          "Mobiteli",
				ShowPrice:     true,
				ShowBrand:     true,
				BrandRequired: true,
				ShowCondition: true,
			},
			39: {
				ID:            39,
				Name:          "Laptopi",
				ShowPrice:     true,
				ShowBrand:     true,
				ShowCondition: true,
			},
		},
		catAttrs: map[int][]domain.CategoryAttribute{
			23: {
				{ID: 201, Type: "enum", Name: "memorija", DisplayName: "Memorija", InputType: "select", Options: []string{"128 GB", "256 GB"}, Required: true},
				{ID: 202, Type: "number", Name: "baterija", DisplayName: "Baterija %", InputType: "number"},
			},
			39: {
				{ID: 101, Type: "enum", Name: "ram", DisplayName: "RAM", InputType: "select", Options: []string{"8 GB", "16 GB", "32 GB"}, Required: true},
			},
		},
		brands: map[int][]domain.Brand{
			23: {{ID: 5, Name: "Apple"}, {ID: 6, Name: "Samsung"}},
		},
		nextCreatedID: 9999,
	}
}

func newEditorTestModel(gw *editorTestGateway) Model {
	m := newModel(context.Background(), gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = runNonTickCmds(updated.(Model), updated.(Model).Init())
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab}) // Account tab
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // Focus inventory
	return updated.(Model)
}

func TestListingEditorStepNavigationAndValidation(t *testing.T) {
	gw := newEditorTestGateway()
	m := newEditorTestModel(gw)

	// Open Create Listing wizard with 'n'.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = runNonTickCmds(updated.(Model), cmd)
	if m.account.inv.viewMode != invViewEditor {
		t.Fatalf("expected invViewEditor, got %v", m.account.inv.viewMode)
	}
	if m.account.inv.editor.step != stepCategory {
		t.Fatalf("expected initial stepCategory, got %v", m.account.inv.editor.step)
	}
	if m.quittable() {
		t.Fatal("quittable() must be false inside listing editor")
	}

	// Attempting ctrl+s with empty category & title must block submission with validation error.
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = runNonTickCmds(updated.(Model), cmd)
	if len(gw.createdInputs) != 0 {
		t.Fatalf("expected CreateListing to be blocked when required fields missing, got %d calls", len(gw.createdInputs))
	}
	if m.account.inv.editor.errMsg == "" {
		t.Fatal("expected inline validation error message when submitting empty form")
	}

	// Step navigation forward through all 5 steps via F2 and backwards via F3.
	expectedForward := []editorStep{stepCoreFields, stepAttributes, stepImages, stepReview, stepCategory}
	for _, want := range expectedForward {
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
		m = updated.(Model)
		if m.account.inv.editor.step != want {
			t.Fatalf("F2 step navigation: want %v, got %v", want, m.account.inv.editor.step)
		}
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyF3})
	m = updated.(Model)
	if m.account.inv.editor.step != stepReview {
		t.Fatalf("F3 step navigation backwards: want stepReview, got %v", m.account.inv.editor.step)
	}
}

func TestListingEditorCreateUploadAndPublishSequence(t *testing.T) {
	gw := newEditorTestGateway()
	m := newEditorTestModel(gw)

	// Create a valid temp JPEG file for staging.
	tmpImg := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(tmpImg, []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}, 0o600); err != nil {
		t.Fatalf("write temp image: %v", err)
	}

	// Open create wizard ('n').
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)

	// Step 1: Search category "mob" -> Enter -> pick first suggestion -> advances to stepCoreFields.
	m = typeRunes(m, "mob")
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if len(m.account.inv.editor.catMatches) == 0 {
		t.Fatal("expected category search matches")
	}
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if m.account.inv.editor.categoryID != 23 {
		t.Fatalf("expected categoryID 23, got %d", m.account.inv.editor.categoryID)
	}
	if m.account.inv.editor.step != stepCoreFields {
		t.Fatalf("expected auto-advance to stepCoreFields, got %v", m.account.inv.editor.step)
	}

	// Step 2: Fill Title, pick Brand (required for category 23), set Price.
	m = typeRunes(m, "iPhone 16 Pro 256GB")
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // Brand field
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // open Brand picker
	m = runNonTickCmds(updated.(Model), cmd)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // pick Apple
	m = runNonTickCmds(updated.(Model), cmd)
	if m.account.inv.editor.brandID != 5 {
		t.Fatalf("expected brandID 5 (Apple), got %d", m.account.inv.editor.brandID)
	}

	// Move to Price field and type 2200.
	for m.account.inv.editor.coreFocus != edFieldPrice {
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = updated.(Model)
	}
	m = typeRunes(m, "2200")

	// Trying to submit now should still fail because required attribute "Memorija" is missing!
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = updated.(Model)
	if !strings.Contains(m.account.inv.editor.errMsg, "Memorija") {
		t.Fatalf("expected missing required attribute error for Memorija, got %q", m.account.inv.editor.errMsg)
	}

	// Step 3: Attributes -> set required "Memorija" to "128 GB".
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = updated.(Model)
	if m.account.inv.editor.step != stepAttributes {
		t.Fatalf("expected stepAttributes, got %v", m.account.inv.editor.step)
	}
	if !strings.Contains(m.View(), "[required]") {
		t.Fatalf("expected [required] indicator in attributes view:\n%s", m.View())
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // open Memorija values
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // select first value "128 GB"
	m = updated.(Model)
	if len(m.account.inv.editor.attrEditor.missingRequired()) != 0 {
		t.Fatalf("expected 0 missing required attributes, got %+v", m.account.inv.editor.attrEditor.missingRequired())
	}

	// Step 4: Images -> reject nonexistent path, stage temp local file + remote URL.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = updated.(Model)
	m = typeRunes(m, "/nonexistent/file.jpg")
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.account.inv.editor.errMsg == "" || len(m.account.inv.editor.stagedImages) != 0 {
		t.Fatalf("expected nonexistent local image to be rejected, err=%q staged=%v", m.account.inv.editor.errMsg, m.account.inv.editor.stagedImages)
	}
	m.account.inv.editor.imgInput.SetValue(tmpImg)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	m.account.inv.editor.imgInput.SetValue("https://example.com/pic2.png")
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if len(m.account.inv.editor.stagedImages) != 2 {
		t.Fatalf("expected 2 staged images, got %v", m.account.inv.editor.stagedImages)
	}

	// Step 5: Review & Save+Publish (ctrl+p -> confirm 'y').
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = updated.(Model)
	if m.account.inv.editor.step != stepReview {
		t.Fatalf("expected stepReview, got %v", m.account.inv.editor.step)
	}
	if !strings.Contains(m.View(), "Ready to submit") {
		t.Fatalf("expected Ready to submit in review view:\n%s", m.View())
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = updated.(Model)
	if m.account.inv.editor.confirm != edConfirmPublish {
		t.Fatalf("expected publish confirmation prompt, got %v", m.account.inv.editor.confirm)
	}
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)

	// Verify exact CreateListing -> UploadListingImages (x2) -> PublishListing sequence!
	wantSeq := []string{"create", "upload", "upload", "publish"}
	if len(gw.callLog) != len(wantSeq) {
		t.Fatalf("call sequence: want %v, got %v (err=%q)", wantSeq, gw.callLog, m.account.inv.editor.errMsg)
	}
	for i := range wantSeq {
		if gw.callLog[i] != wantSeq[i] {
			t.Fatalf("call[%d]: want %q, got %q (all=%v)", i, wantSeq[i], gw.callLog[i], gw.callLog)
		}
	}
	if m.account.inv.viewMode != invViewList {
		t.Fatalf("expected editor to close back to invViewList after save, got %v", m.account.inv.viewMode)
	}
	if len(gw.createdInputs) != 1 || gw.createdInputs[0].Title != "iPhone 16 Pro 256GB" || len(gw.createdInputs[0].Attributes) != 1 {
		t.Fatalf("unexpected CreateListing input: %+v", gw.createdInputs)
	}
}

func TestListingEditorEditPrepopulateAndDraftAutoPublishConfirm(t *testing.T) {
	gw := newEditorTestGateway()
	m := newEditorTestModel(gw)

	// Switch to inactive state ('3') where Draft ThinkPad (#502) lives.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	m = runNonTickCmds(updated.(Model), cmd)

	// Open Full Listing Editor ('E').
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'E'}})
	m = runNonTickCmds(updated.(Model), cmd)
	ed := &m.account.inv.editor
	if m.account.inv.viewMode != invViewEditor || ed.mode != editorEdit {
		t.Fatalf("expected editorEdit mode, view=%v mode=%v", m.account.inv.viewMode, ed.mode)
	}
	if !ed.wasDraft {
		t.Fatal("expected wasDraft == true for inactive listing #502")
	}
	if ed.title.Value() != "Draft ThinkPad" {
		t.Fatalf("expected pre-populated title 'Draft ThinkPad', got %q", ed.title.Value())
	}
	if ed.description.Value() != "Initial draft description" {
		t.Fatalf("expected pre-populated description, got %q", ed.description.Value())
	}

	// Modify title to make editor dirty.
	m = typeRunes(m, " X1")
	if !m.account.inv.editor.dirty {
		t.Fatal("expected dirty == true after editing title")
	}

	// Pressing ctrl+s on a DRAFT listing must show DRAFT auto-publish confirmation warning.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = updated.(Model)
	if m.account.inv.editor.confirm != edConfirmDraftAutoPublish {
		t.Fatalf("expected edConfirmDraftAutoPublish, got %v", m.account.inv.editor.confirm)
	}
	if !strings.Contains(m.View(), "automatically publishes") {
		t.Fatalf("expected DRAFT auto-publish warning in view:\n%s", m.View())
	}

	// Cancel with 'n' -> no update call.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	if len(gw.updatedInputs) != 0 {
		t.Fatalf("expected no UpdateListing call on cancel, got %d", len(gw.updatedInputs))
	}

	// Confirm with ctrl+s -> 'y'.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)

	if len(gw.updatedInputs) != 1 || gw.updatedInputs[0].id != 502 {
		t.Fatalf("expected 1 UpdateListing call for #502, got %+v", gw.updatedInputs)
	}
	if gw.updatedInputs[0].input.Title != "Draft ThinkPad X1" {
		t.Fatalf("expected updated title 'Draft ThinkPad X1', got %q", gw.updatedInputs[0].input.Title)
	}
	// Untouched price should not be resent.
	if gw.updatedInputs[0].input.Price != nil {
		t.Fatalf("expected untouched price to be nil in diff update, got %v", *gw.updatedInputs[0].input.Price)
	}
}

func TestListingEditorUnsavedChangesGuardOnEscAndTab(t *testing.T) {
	gw := newEditorTestGateway()
	m := newEditorTestModel(gw)

	// Open create wizard, jump to core fields, type title to make dirty.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = updated.(Model)
	m = typeRunes(m, "Unsaved Item")

	// Esc must prompt instead of closing immediately.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.account.inv.viewMode != invViewEditor || m.account.inv.editor.confirm != edConfirmDiscard {
		t.Fatalf("expected edConfirmDiscard prompt on esc, view=%v confirm=%v", m.account.inv.viewMode, m.account.inv.editor.confirm)
	}
	// 'n' keeps editor open.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	if m.account.inv.viewMode != invViewEditor {
		t.Fatal("expected editor to stay open after cancelling discard")
	}

	// Tab must also guard unsaved changes!
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(Model)
	if m.tab != tabAccount || m.account.inv.editor.confirm != edConfirmSwitchTab {
		t.Fatalf("expected tab switch guard while editor dirty, tab=%v confirm=%v", m.tab, m.account.inv.editor.confirm)
	}
	// Confirming 'y' discards and switches tab.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)
	if m.tab == tabAccount {
		t.Fatalf("expected tab to switch after confirming discard, still on %v", m.tab)
	}
}

func TestImagesModalUploadDeleteAndPromote(t *testing.T) {
	gw := newEditorTestGateway()
	m := newEditorTestModel(gw)

	// Open images modal ('i') on #501.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = runNonTickCmds(updated.(Model), cmd)
	if m.account.inv.modal != invModalImages {
		t.Fatalf("expected invModalImages, got %v", m.account.inv.modal)
	}

	// 'u' enters upload mode -> enter valid HTTPS URL -> uploads.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = updated.(Model)
	if !m.account.inv.imagesModal.uploadMode {
		t.Fatal("expected uploadMode == true after pressing 'u'")
	}
	m = typeRunes(m, "https://example.com/new-photo.jpg")
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runNonTickCmds(updated.(Model), cmd)
	if len(gw.uploadedBatches) != 1 || gw.uploadedBatches[0].id != 501 || gw.uploadedBatches[0].sources[0] != "https://example.com/new-photo.jpg" {
		t.Fatalf("unexpected upload call: %+v", gw.uploadedBatches)
	}

	// Re-open images modal, select second image, press 'd' -> confirm 'y' -> deletes.
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = runNonTickCmds(updated.(Model), cmd)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = updated.(Model)
	if !m.account.inv.imagesModal.confirmDelete || m.account.inv.imagesModal.deleteID != "photo-b" {
		t.Fatalf("expected confirmDelete for photo-b, got confirm=%v id=%q", m.account.inv.imagesModal.confirmDelete, m.account.inv.imagesModal.deleteID)
	}
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = runNonTickCmds(updated.(Model), cmd)
	if len(gw.deletedImages) != 1 || gw.deletedImages[0].imageID != "photo-b" {
		t.Fatalf("expected DeleteListingImage(501, photo-b), got %+v", gw.deletedImages)
	}

	// Re-open images modal, press 'm' -> promotes main image.
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = runNonTickCmds(updated.(Model), cmd)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = runNonTickCmds(updated.(Model), cmd)
	if len(gw.mainImages) != 1 || gw.mainImages[0].imageID != "photo-a" {
		t.Fatalf("expected SetMainListingImage(501, photo-a), got %+v", gw.mainImages)
	}
}

func TestListingEditorNarrowTerminal80x24(t *testing.T) {
	gw := newEditorTestGateway()
	m := newEditorTestModel(gw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(Model)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	for i := range int(editorStepCount) {
		v := m.View()
		if v == "" {
			t.Fatalf("empty view on step %d at 80x24", i)
		}
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
		m = updated.(Model)
	}
}
