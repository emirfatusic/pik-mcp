package cli

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
	"github.com/mustafaGlobal/pik-mcp/internal/core/service"
)

// resolver turns human names (canton, city, brand, model) into the numeric
// IDs the API wants, and enriches cards with city/canton/coordinates.
type resolver struct {
	ctx     context.Context
	gateway port.OlxGateway
	verbose bool
	log     io.Writer

	countries []domain.Country
	loaded    bool

	categories       []domain.Category
	categoriesLoaded bool

	citiesByCanton  map[int][]domain.City
	allCities       []domain.City
	citiesLoaded    map[int]bool
	allCitiesLoaded bool
	missingCities   map[int]bool

	brands map[int]map[int]domain.Brand // category -> brand id -> brand
}

func newResolver(ctx context.Context, gateway port.OlxGateway) *resolver {
	return &resolver{
		ctx:            ctx,
		gateway:        gateway,
		citiesByCanton: map[int][]domain.City{},
		citiesLoaded:   map[int]bool{},
		missingCities:  map[int]bool{},
		brands:         map[int]map[int]domain.Brand{},
	}
}

func (r *resolver) setVerbose(verbose bool, log io.Writer) {
	r.verbose = verbose
	r.log = log
}

func (r *resolver) logf(format string, args ...any) {
	if r.verbose && r.log != nil {
		fmt.Fprintf(r.log, "olx: "+format+"\n", args...)
	}
}

func (r *resolver) loadLocations() error {
	if r.loaded {
		return nil
	}
	countries, err := r.gateway.Locations(r.ctx)
	if err != nil {
		return fmt.Errorf("loading locations: %w", err)
	}
	r.countries = countries
	r.loaded = true
	return nil
}

func (r *resolver) loadAllCities() error {
	if r.allCitiesLoaded {
		return nil
	}
	countries, _, err := service.LoadCityHierarchy(r.ctx, r.gateway)
	if err != nil {
		return fmt.Errorf("loading locations: %w", err)
	}
	r.countries = countries
	r.loaded = true
	r.allCities = nil
	for _, country := range countries {
		for _, canton := range country.Cantons {
			cities := make([]domain.City, len(canton.Cities))
			copy(cities, canton.Cities)
			for i := range cities {
				if cities[i].CantonID == 0 {
					cities[i].CantonID = canton.ID
				}
			}
			r.citiesByCanton[canton.ID] = cities
			r.allCities = append(r.allCities, cities...)
			r.citiesLoaded[canton.ID] = true
		}
	}
	r.allCitiesLoaded = true
	return nil
}

func (r *resolver) loadCantonCities(cantonID int) error {
	if r.citiesLoaded[cantonID] {
		return nil
	}
	cities, err := r.gateway.Cities(r.ctx, cantonID)
	if err != nil {
		return fmt.Errorf("loading cities of canton %d: %w", cantonID, err)
	}
	for i := range cities {
		if cities[i].CantonID == 0 {
			cities[i].CantonID = cantonID
		}
	}
	r.citiesByCanton[cantonID] = cities
	r.allCities = append(r.allCities, cities...)
	r.citiesLoaded[cantonID] = true
	return nil
}

func (r *resolver) loadCategories() error {
	if r.categoriesLoaded {
		return nil
	}
	cats, err := r.gateway.Categories(r.ctx)
	if err != nil {
		return fmt.Errorf("loading categories: %w", err)
	}
	r.categories = cats
	r.categoriesLoaded = true
	return nil
}

// ResolveCategories resolves repeatable/comma-separated category IDs or names.
func (r *resolver) ResolveCategories(values []string) ([]int, error) {
	var out []int
	seen := map[int]bool{}
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			id, err := r.ResolveCategory(part)
			if err != nil {
				return nil, err
			}
			if id != nil && !seen[*id] {
				seen[*id] = true
				out = append(out, *id)
			}
		}
	}
	return out, nil
}

// ResolveCategory resolves a category ID or name to its numeric ID.
func (r *resolver) ResolveCategory(value string) (*int, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return nil, nil
	}
	if id, err := strconv.Atoi(v); err == nil {
		return &id, nil
	}
	if err := r.loadCategories(); err != nil {
		return nil, err
	}
	want := domain.NormaliseText(v)
	var exact, partial []domain.Category
	var walk func([]domain.Category)
	walk = func(list []domain.Category) {
		for _, c := range list {
			n := domain.NormaliseText(c.Name)
			switch {
			case n == want:
				exact = append(exact, c)
			case strings.Contains(n, want):
				partial = append(partial, c)
			}
			if len(c.SubCategories) > 0 {
				walk(c.SubCategories)
			}
		}
	}
	walk(r.categories)

	matches := exact
	if len(matches) == 0 {
		matches = partial
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("unknown category %q (run 'olx categories' to list IDs)", value)
	}
	if len(matches) > 1 {
		sort.Slice(matches, func(i, j int) bool { return matches[i].ID < matches[j].ID })
		var hints []string
		for i, m := range matches {
			if i >= 5 {
				hints = append(hints, "...")
				break
			}
			hints = append(hints, fmt.Sprintf("[%d] %s", m.ID, m.Name))
		}
		return nil, fmt.Errorf("ambiguous category %q (matches: %s)", value, strings.Join(hints, ", "))
	}
	id := matches[0].ID
	return &id, nil
}

// ResolveCantons resolves names/IDs. "all" means no filter (empty result).
func (r *resolver) ResolveCantons(values []string) ([]int, error) {
	var raw []string
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				raw = append(raw, p)
			}
		}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	for _, p := range raw {
		if strings.EqualFold(p, "all") {
			return nil, nil
		}
	}
	if err := r.loadLocations(); err != nil {
		return nil, err
	}
	var out []int
	var unknown []string
	for _, p := range raw {
		if id, err := strconv.Atoi(p); err == nil {
			out = append(out, id)
			continue
		}
		matches := r.matchCantons(p)
		if len(matches) == 0 {
			unknown = append(unknown, p)
			continue
		}
		out = append(out, matches[0].ID)
	}
	if len(unknown) > 0 {
		var names []string
		for _, c := range r.cantons() {
			names = append(names, fmt.Sprintf("%d %s", c.ID, c.Name))
		}
		return nil, fmt.Errorf("unknown canton %q (try: %s)", strings.Join(unknown, ", "), strings.Join(names, ", "))
	}
	return dedupeInts(out), nil
}

// ResolveCities resolves city names/IDs.
func (r *resolver) ResolveCities(values []string) ([]int, error) {
	var raw []string
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				raw = append(raw, p)
			}
		}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var out []int
	var unknown []string
	var direct []string
	for _, p := range raw {
		if id, err := strconv.Atoi(p); err == nil {
			out = append(out, id)
			continue
		}
		direct = append(direct, p)
	}
	if len(direct) > 0 {
		if err := r.loadAllCities(); err != nil {
			return nil, err
		}
	}
	for _, p := range direct {
		matches := r.matchCities(p)
		switch len(matches) {
		case 0:
			unknown = append(unknown, p)
		case 1:
			out = append(out, matches[0].ID)
		default:
			var labels []string
			for _, c := range matches {
				labels = append(labels, fmt.Sprintf("%s (%d, canton %d)", c.Name, c.ID, c.CantonID))
			}
			return nil, fmt.Errorf("city %q is ambiguous: %s", p, strings.Join(labels, "; "))
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown city %q", strings.Join(unknown, ", "))
	}
	return dedupeInts(out), nil
}

// ResolveNear turns a city name or "lat,lon" into a point.
func (r *resolver) ResolveNear(value string) (*domain.GeoPoint, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	if strings.Contains(value, ",") {
		parts := strings.SplitN(value, ",", 2)
		lat, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		lon, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("invalid --near %q: expected CITY or lat,lon", value)
		}
		return &domain.GeoPoint{Lat: lat, Lon: lon, Name: value}, nil
	}
	if err := r.loadAllCities(); err != nil {
		return nil, err
	}
	matches := r.matchCities(value)
	if len(matches) == 0 {
		return nil, fmt.Errorf("unknown --near city %q", value)
	}
	city := matches[0]
	lat, lon, ok := city.Location.Float()
	if !ok {
		return nil, fmt.Errorf("city %q has no coordinates", city.Name)
	}
	return &domain.GeoPoint{Lat: lat, Lon: lon, Name: city.Name}, nil
}

// Enrich fills city name/canton/coordinates and category name on ads.
func (r *resolver) Enrich(ads []domain.Ad) {
	r.enrichCategories(ads)
	if err := r.loadAllCities(); err != nil {
		r.logf("city lookup unavailable: %v", err)
		return
	}
	for i := range ads {
		if ads[i].CityID == 0 {
			continue
		}
		city, ok := r.cityByID(ads[i].CityID)
		if !ok {
			if !r.missingCities[ads[i].CityID] {
				r.missingCities[ads[i].CityID] = true
				r.logf("city_id %d missing from location lookup (listing %d)", ads[i].CityID, ads[i].ID)
			}
			continue
		}
		ads[i].CityName = city.Name
		ads[i].CantonID = city.CantonID
		ads[i].CantonName = r.cantonName(city.CantonID)
		if lat, lon, ok := city.Location.Float(); ok {
			ads[i].CityLat, ads[i].CityLon = lat, lon
		}
	}
}

func (r *resolver) enrichCategories(ads []domain.Ad) {
	need := false
	for i := range ads {
		if ads[i].CategoryID != 0 && ads[i].CategoryName == "" {
			need = true
			break
		}
	}
	if !need || r.loadCategories() != nil || len(r.categories) == 0 {
		return
	}
	byID := make(map[int]string)
	var walk func([]domain.Category)
	walk = func(list []domain.Category) {
		for _, c := range list {
			byID[c.ID] = c.Name
			if len(c.SubCategories) > 0 {
				walk(c.SubCategories)
			}
		}
	}
	walk(r.categories)
	for i := range ads {
		if ads[i].CategoryID != 0 && ads[i].CategoryName == "" {
			ads[i].CategoryName = byID[ads[i].CategoryID]
		}
	}
}

// ResolveBrands resolves --brand values; names require a category.
func (r *resolver) ResolveBrands(categoryID *int, values []string) ([]int, error) {
	var raw []string
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				raw = append(raw, p)
			}
		}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var out []int
	var names []string
	for _, p := range raw {
		if id, err := strconv.Atoi(p); err == nil {
			out = append(out, id)
		} else {
			names = append(names, p)
		}
	}
	if len(names) == 0 {
		return dedupeInts(out), nil
	}
	if categoryID == nil {
		return nil, fmt.Errorf("--brand by name requires --category (-c)")
	}
	brands, err := r.brandsOf(*categoryID)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		want := domain.NormaliseText(name)
		found := 0
		for id, b := range brands {
			if domain.NormaliseText(b.Name) == want || strings.Contains(domain.NormaliseText(b.Name), want) {
				out = append(out, id)
				found++
			}
		}
		if found == 0 {
			return nil, fmt.Errorf("unknown brand %q in category %d", name, *categoryID)
		}
	}
	return dedupeInts(out), nil
}

// ResolveModels resolves --model values; names require category and brand.
func (r *resolver) ResolveModels(categoryID *int, brandIDs []int, values []string) ([]int, error) {
	var raw []string
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				raw = append(raw, p)
			}
		}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var out []int
	var names []string
	for _, p := range raw {
		if id, err := strconv.Atoi(p); err == nil {
			out = append(out, id)
		} else {
			names = append(names, p)
		}
	}
	if len(names) == 0 {
		return dedupeInts(out), nil
	}
	if categoryID == nil || len(brandIDs) == 0 {
		return nil, fmt.Errorf("--model by name requires --category and --brand")
	}
	for _, brandID := range brandIDs {
		models, err := r.gateway.Models(r.ctx, *categoryID, brandID)
		if err != nil {
			return nil, fmt.Errorf("loading models of brand %d: %w", brandID, err)
		}
		for _, name := range names {
			want := domain.NormaliseText(name)
			var walk func([]domain.Model) bool
			walk = func(list []domain.Model) bool {
				for _, m := range list {
					if domain.NormaliseText(m.Name) == want || strings.Contains(domain.NormaliseText(m.Name), want) {
						out = append(out, m.ID)
						return true
					}
					if walk(m.Models) {
						return true
					}
				}
				return false
			}
			if !walk(models) {
				return nil, fmt.Errorf("unknown model %q for brand %d", name, brandID)
			}
		}
	}
	return dedupeInts(out), nil
}

// ResolveExcludeBrands resolves --exclude-brand values. When categories are
// given and expose brand lists, names resolve to IDs + canonical names; when
// no category is set, names are kept for BrandName and title fallback matching.
func (r *resolver) ResolveExcludeBrands(categoryIDs []*int, values []string) ([]int, []string, error) {
	raw := domain.SplitCommaValues(values)
	if len(raw) == 0 {
		return nil, nil, nil
	}
	var catIDs []int
	var catBrandSlices [][]domain.Brand
	for _, ptr := range categoryIDs {
		if ptr == nil {
			continue
		}
		m, err := r.brandsOf(*ptr)
		if err != nil {
			return nil, nil, err
		}
		catIDs = append(catIDs, *ptr)
		list := make([]domain.Brand, 0, len(m))
		for _, b := range m {
			list = append(list, b)
		}
		catBrandSlices = append(catBrandSlices, list)
	}
	if len(catIDs) == 0 {
		return domain.ResolveBrandExclusions(nil, 0, values)
	}
	if len(catIDs) == 1 {
		return domain.ResolveBrandExclusions(catBrandSlices[0], catIDs[0], values)
	}

	var ids []int
	var names []string
	for _, p := range raw {
		matched := 0
		nonEmptyCats := 0
		for i, list := range catBrandSlices {
			if len(list) > 0 {
				nonEmptyCats++
			}
			cIDs, cNames, err := domain.ResolveBrandExclusions(list, catIDs[i], []string{p})
			if err != nil {
				continue
			}
			ids = append(ids, cIDs...)
			names = append(names, cNames...)
			matched++
		}
		if nonEmptyCats > 0 && matched == 0 {
			return nil, nil, fmt.Errorf("unknown brand %q", p)
		}
	}
	return domain.DedupeInts(ids), domain.DedupeStrings(names), nil
}

// ResolveExcludeModels resolves --exclude-model values. When a single category
// and brand(s) are set, names resolve to model IDs + canonical names; otherwise
// values are kept for ModelID, ModelName, and title fallback matching.
func (r *resolver) ResolveExcludeModels(categoryID *int, brandIDs []int, values []string) ([]int, []string, error) {
	if categoryID == nil || len(brandIDs) == 0 {
		return domain.ResolveModelExclusions(nil, values)
	}
	var allModels []domain.Model
	for _, brandID := range brandIDs {
		models, err := r.gateway.Models(r.ctx, *categoryID, brandID)
		if err != nil {
			return nil, nil, fmt.Errorf("loading models of brand %d: %w", brandID, err)
		}
		allModels = append(allModels, models...)
	}
	return domain.ResolveModelExclusions(allModels, values)
}

// EnrichBrands fills brand names for a category using one API call.
func (r *resolver) EnrichBrands(categoryID *int, ads []domain.Ad) {
	if categoryID != nil {
		brands, err := r.brandsOf(*categoryID)
		if err != nil {
			return
		}
		for i := range ads {
			if b, ok := brands[ads[i].BrandID]; ok {
				ads[i].BrandName = b.Name
			}
		}
		return
	}
	for i := range ads {
		if ads[i].BrandID == 0 || ads[i].BrandName != "" || ads[i].CategoryID == 0 {
			continue
		}
		if brands, ok := r.brands[ads[i].CategoryID]; ok {
			if b, ok := brands[ads[i].BrandID]; ok {
				ads[i].BrandName = b.Name
			}
		}
	}
}

func (r *resolver) brandsOf(categoryID int) (map[int]domain.Brand, error) {
	if cached, ok := r.brands[categoryID]; ok {
		return cached, nil
	}
	list, _, err := r.gateway.Brands(r.ctx, categoryID)
	if err != nil {
		return nil, fmt.Errorf("loading brands: %w", err)
	}
	m := make(map[int]domain.Brand, len(list))
	for _, b := range list {
		m[b.ID] = b
	}
	r.brands[categoryID] = m
	return m, nil
}

func (r *resolver) cantons() []domain.Canton {
	var out []domain.Canton
	for _, country := range r.countries {
		out = append(out, country.Cantons...)
	}
	return out
}

func (r *resolver) matchCantons(query string) []domain.Canton {
	want := domain.NormaliseText(query)
	var exact, partial []domain.Canton
	for _, c := range r.cantons() {
		n := domain.NormaliseText(c.Name)
		switch {
		case n == want:
			exact = append(exact, c)
		case strings.Contains(n, want):
			partial = append(partial, c)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return partial
}

func (r *resolver) matchCities(query string) []domain.City {
	want := domain.NormaliseText(query)
	var exact, partial []domain.City
	for _, c := range r.allCities {
		n := domain.NormaliseText(c.Name)
		switch {
		case n == want:
			exact = append(exact, c)
		case strings.Contains(n, want):
			partial = append(partial, c)
		}
	}
	if len(exact) > 0 {
		sort.Slice(exact, func(i, j int) bool { return exact[i].ID < exact[j].ID })
		return exact
	}
	sort.Slice(partial, func(i, j int) bool { return partial[i].ID < partial[j].ID })
	return partial
}

func (r *resolver) cityByID(id int) (domain.City, bool) {
	if r.missingCities[id] {
		return domain.City{}, false
	}
	if err := r.loadAllCities(); err == nil {
		for _, c := range r.allCities {
			if c.ID == id {
				return c, true
			}
		}
	}
	if dg, ok := r.gateway.(port.OlxDiscoveryGateway); ok {
		if detail, err := dg.City(r.ctx, id); err == nil && detail.ID != 0 {
			c := detail.ToCity()
			r.allCities = append(r.allCities, c)
			return c, true
		}
	}
	return domain.City{}, false
}

func (r *resolver) cantonName(id int) string {
	if id == 0 {
		return ""
	}
	for _, c := range r.cantons() {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

func dedupeInts(in []int) []int {
	return domain.DedupeInts(in)
}
