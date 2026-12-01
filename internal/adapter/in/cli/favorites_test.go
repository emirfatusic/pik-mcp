package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

type favoritesStubGateway struct {
	port.PikGateway
	profile       string
	savedListings domain.SearchResult
	sellers       domain.FollowedSellersPage
	savedID       int
	removedID     int
	followedUser  string
	unfollowed    string
}

func (g *favoritesStubGateway) SetProfile(profile string) error {
	g.profile = profile
	return nil
}

func (g *favoritesStubGateway) Locations(_ context.Context) ([]domain.Country, error) {
	return nil, nil
}

func (g *favoritesStubGateway) SavedListings(_ context.Context, _ int) (domain.SearchResult, error) {
	return g.savedListings, nil
}

func (g *favoritesStubGateway) SaveListing(_ context.Context, listingID int) (domain.FavoriteMutationResult, error) {
	g.savedID = listingID
	return domain.FavoriteMutationResult{ListingID: listingID, Saved: true, Message: "Oglas snimljen"}, nil
}

func (g *favoritesStubGateway) RemoveSavedListing(_ context.Context, listingID int) (domain.FavoriteMutationResult, error) {
	g.removedID = listingID
	return domain.FavoriteMutationResult{ListingID: listingID, Saved: false, Message: "Oglas izbrisan"}, nil
}

func (g *favoritesStubGateway) FollowedSellers(_ context.Context, _ int) (domain.FollowedSellersPage, error) {
	return g.sellers, nil
}

func (g *favoritesStubGateway) FollowSeller(_ context.Context, usernameOrID string) (domain.FavoriteMutationResult, error) {
	g.followedUser = usernameOrID
	return domain.FavoriteMutationResult{Username: usernameOrID, Saved: true, Message: "Korisnik snimljen"}, nil
}

func (g *favoritesStubGateway) UnfollowSeller(_ context.Context, usernameOrID string) (domain.FavoriteMutationResult, error) {
	g.unfollowed = usernameOrID
	return domain.FavoriteMutationResult{Username: usernameOrID, Saved: false, Message: "Korisnik izbrisan"}, nil
}

var _ port.PikFavoritesGateway = (*favoritesStubGateway)(nil)
var _ port.ProfileConfigurable = (*favoritesStubGateway)(nil)

func TestCLIFavoritesAndFollowingCommands(t *testing.T) {
	ad := domain.Ad{
		ID:           79571154,
		Title:        "Laptop Lenovo i5",
		DisplayPrice: "500 KM",
		Price:        500,
	}
	ad.Enrich()

	gw := &favoritesStubGateway{
		savedListings: domain.SearchResult{
			Ads:  []domain.Ad{ad},
			Meta: domain.SearchMeta{Total: 1, CurrentPage: 1, LastPage: 1, PerPage: 20},
		},
		sellers: domain.FollowedSellersPage{
			Page:     1,
			LastPage: 1,
			Total:    1,
			Sellers: []domain.FollowedSeller{
				{ID: 4366863, Username: "fargo123", ProfileURL: "https://olx.ba/profil/fargo123/aktivni"},
			},
		},
	}

	// pik --profile work favorites list --json (schema-v1 SearchDocument)
	var out bytes.Buffer
	code := Run(context.Background(), []string{"pik", "--profile", "work", "favorites", "list", "--json"}, gw, &out)
	if code != 0 {
		t.Fatalf("favorites list exit=%d out=%s", code, out.String())
	}
	if gw.profile != "work" {
		t.Fatalf("expected profile=work, got %q", gw.profile)
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("decode favorites SearchDocument: %v (raw=%s)", err, out.String())
	}
	if doc.SchemaVersion != domain.SchemaVersion || len(doc.Items) != 1 || doc.Items[0].ID != 79571154 {
		t.Fatalf("unexpected favorites SearchDocument: %+v", doc)
	}

	// pik favorites add https://olx.ba/artikal/laptop-lenovo-79571154 --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "favorites", "add", "https://olx.ba/artikal/laptop-lenovo-79571154", "--json"}, gw, &out)
	if code != 0 || gw.savedID != 79571154 {
		t.Fatalf("favorites add failed: code=%d savedID=%d out=%s", code, gw.savedID, out.String())
	}

	// pik favorites rm 79571154 --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "favorites", "rm", "79571154", "--json"}, gw, &out)
	if code != 0 || gw.removedID != 79571154 {
		t.Fatalf("favorites rm failed: code=%d removedID=%d out=%s", code, gw.removedID, out.String())
	}

	// pik following list --json & --jsonl
	out.Reset()
	code = Run(context.Background(), []string{"pik", "following", "list", "--json"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), `"fargo123"`) {
		t.Fatalf("following list --json failed: code=%d out=%s", code, out.String())
	}
	out.Reset()
	code = Run(context.Background(), []string{"pik", "following", "list", "--jsonl"}, gw, &out)
	if code != 0 || !strings.Contains(out.String(), `"fargo123"`) {
		t.Fatalf("following list --jsonl failed: code=%d out=%s", code, out.String())
	}

	// pik following add fargo123 --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "following", "add", "fargo123", "--json"}, gw, &out)
	if code != 0 || gw.followedUser != "fargo123" {
		t.Fatalf("following add failed: code=%d followed=%q out=%s", code, gw.followedUser, out.String())
	}

	// pik following rm fargo123 --json
	out.Reset()
	code = Run(context.Background(), []string{"pik", "following", "rm", "fargo123", "--json"}, gw, &out)
	if code != 0 || gw.unfollowed != "fargo123" {
		t.Fatalf("following rm failed: code=%d unfollowed=%q out=%s", code, gw.unfollowed, out.String())
	}
}
