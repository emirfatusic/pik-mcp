package service

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

const (
	// CompareMinListings is the minimum number of distinct listings required for comparison.
	CompareMinListings = 2
	// CompareMaxListings is the maximum number of distinct listings supported in one comparison.
	CompareMaxListings = 10
)

// CompareOptions configures side-by-side listing comparison across CLI and MCP.
type CompareOptions struct {
	IDs          []string
	OnlyDiff     bool
	Near         string
	NearPoint    *domain.GeoPoint
	Currency     string
	IncludeEmpty bool
	Fresh        bool
}

// ResolveNearPoint resolves a city name or "lat,lon" string into a GeoPoint.
func ResolveNearPoint(ctx context.Context, gateway port.OlxGateway, value string) (*domain.GeoPoint, error) {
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
	_, byID, err := LoadCityHierarchy(ctx, gateway)
	if err != nil {
		return nil, fmt.Errorf("loading locations for --near %q: %w", value, err)
	}
	want := domain.NormaliseText(value)
	var exact, partial []domain.City
	for _, info := range byID {
		n := domain.NormaliseText(info.City.Name)
		switch {
		case n == want:
			exact = append(exact, info.City)
		case strings.Contains(n, want):
			partial = append(partial, info.City)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = partial
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("unknown --near city %q", value)
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].ID < matches[j].ID })
	city := matches[0]
	lat, lon, ok := city.Location.Float()
	if !ok {
		return nil, fmt.Errorf("city %q has no coordinates", city.Name)
	}
	return &domain.GeoPoint{Lat: lat, Lon: lon, Name: city.Name}, nil
}

// CompareListings fetches 2..10 listings concurrently, normalizes their category
// attributes, and builds a transposed side-by-side comparison matrix.
func CompareListings(ctx context.Context, gateway port.OlxGateway, opts CompareOptions) (domain.CompareDocument, error) {
	currency := strings.ToUpper(strings.TrimSpace(opts.Currency))
	if currency == "" {
		currency = domain.CurrencyKM
	}
	if currency != domain.CurrencyKM && currency != domain.CurrencyEUR {
		return domain.CompareDocument{}, fmt.Errorf("unsupported currency %q (use KM or EUR)", opts.Currency)
	}

	var warnings []string
	uniqueIDs := make([]int, 0, len(opts.IDs))
	seen := make(map[int]bool, len(opts.IDs))
	var dupes []string
	for _, raw := range opts.IDs {
		id, err := domain.ParseListingID(raw)
		if err != nil {
			return domain.CompareDocument{}, err
		}
		if seen[id] {
			dupes = append(dupes, strconv.Itoa(id))
			continue
		}
		seen[id] = true
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(dupes) > 0 {
		warnings = append(warnings, fmt.Sprintf("duplicate listing IDs ignored: %s", strings.Join(dupes, ", ")))
	}
	if len(uniqueIDs) < CompareMinListings {
		return domain.CompareDocument{}, fmt.Errorf("compare requires at least %d distinct listing IDs", CompareMinListings)
	}
	if len(uniqueIDs) > CompareMaxListings {
		return domain.CompareDocument{}, fmt.Errorf(
			"compare supports at most %d listings (got %d); use 'olx show --compact' or '--json' for bulk inspection",
			CompareMaxListings, len(uniqueIDs),
		)
	}

	nearPoint := opts.NearPoint
	if nearPoint == nil && strings.TrimSpace(opts.Near) != "" {
		var err error
		nearPoint, err = ResolveNearPoint(ctx, gateway, opts.Near)
		if err != nil {
			return domain.CompareDocument{}, err
		}
	}

	// Fetch listing details concurrently with a polite concurrency cap.
	fetchCtx, tracker := port.WithFetchTracker(ctx)
	if opts.Fresh {
		fetchCtx = port.WithNoCache(fetchCtx)
	}
	type fetchResult struct {
		detail domain.ListingDetail
		err    error
	}
	fetched := make([]fetchResult, len(uniqueIDs))
	sem := make(chan struct{}, min(len(uniqueIDs), 4))
	var wg sync.WaitGroup
	for i, id := range uniqueIDs {
		i, id := i, id
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			d, err := gateway.Listing(fetchCtx, id)
			fetched[i] = fetchResult{detail: d, err: err}
		}()
	}
	wg.Wait()

	details := make([]domain.ListingDetail, 0, len(uniqueIDs))
	for i, r := range fetched {
		if r.err != nil {
			warnings = append(warnings, fmt.Sprintf("listing %d could not be fetched and was omitted: %v", uniqueIDs[i], r.err))
			continue
		}
		if r.detail.ID == 0 {
			r.detail.ID = uniqueIDs[i]
		}
		details = append(details, r.detail)
	}
	if len(details) < CompareMinListings {
		return domain.CompareDocument{}, fmt.Errorf(
			"compare requires at least %d available listings; only %d of %d could be fetched",
			CompareMinListings, len(details), len(uniqueIDs),
		)
	}

	// Normalize category attribute types once per unique category.
	attrCache := make(map[int]domain.AttributeSet)
	ptrs := make([]*domain.ListingDetail, len(details))
	for i := range details {
		ptrs[i] = &details[i]
	}
	NormalizeListingAttributeTypesWithCache(ctx, gateway, attrCache, ptrs...)

	// Cross-category and availability warnings.
	catOrder := make([]int, 0, len(details))
	catSeen := make(map[int]bool, len(details))
	for _, d := range details {
		if d.CategoryID > 0 && !catSeen[d.CategoryID] {
			catSeen[d.CategoryID] = true
			catOrder = append(catOrder, d.CategoryID)
		}
		if !domain.IsEffectivelyAvailable(d.CategoryID, d.Available, d.Status) {
			status := strings.TrimSpace(d.Status)
			if status == "" {
				status = "unavailable"
			}
			warnings = append(warnings, fmt.Sprintf("listing %d is unavailable (status: %s)", d.ID, status))
		}
	}
	if len(catOrder) > 1 {
		parts := make([]string, len(catOrder))
		for i, c := range catOrder {
			parts[i] = strconv.Itoa(c)
		}
		warnings = append(warnings, fmt.Sprintf("comparing listings from different categories: %s", strings.Join(parts, ", ")))
	}

	// Optional city hierarchy lookup when we need coordinates for --near.
	var citiesByID map[int]CityInfo
	if nearPoint != nil {
		needCityLookup := false
		for _, d := range details {
			if c := d.MainCity(); c != nil {
				if _, _, ok := c.Location.Float(); !ok && c.ID > 0 {
					needCityLookup = true
					break
				}
			}
		}
		if needCityLookup {
			citiesByID = LoadAllCities(ctx, gateway)
		}
	}

	// Build column summaries.
	now := time.Now().UTC()
	summaries := make([]domain.CompareListingSummary, len(details))
	anyFromCache := false
	hasFetchMeta := false
	for i, d := range details {
		cityName := ""
		if c := d.MainCity(); c != nil {
			cityName = c.Name
		}
		sellerType := "private"
		if strings.EqualFold(d.User.Type, "shop") {
			sellerType = "shop"
		}
		pi := domain.PriceFromDetail(d)
		priceConfirmed := pi.Confirmed != nil && *pi.Confirmed
		if !priceConfirmed {
			msg := fmt.Sprintf("listing %d price is unconfirmed", d.ID)
			if pi.Warning != "" {
				msg = fmt.Sprintf("listing %d: %s", d.ID, pi.Warning)
			}
			warnings = append(warnings, msg)
		}
		fetchedAt := now
		if rec, ok := tracker.LatestForSubstring(fmt.Sprintf("/listings/%d", d.ID)); ok && !rec.FetchedAt.IsZero() {
			fetchedAt = rec.FetchedAt
			hasFetchMeta = true
			if rec.FromCache {
				anyFromCache = true
			}
		}
		fetchedStr := fetchedAt.Format(time.RFC3339)
		var createdStr, updatedStr, refreshedStr *string
		pub := d.CreatedAt
		if pub <= 0 {
			pub = d.Additional.CreatedAt
		}
		if pub > 0 {
			s := time.Unix(pub, 0).UTC().Format(time.RFC3339)
			createdStr = &s
		}
		if d.Additional.UpdatedAt > 0 {
			s := time.Unix(d.Additional.UpdatedAt, 0).UTC().Format(time.RFC3339)
			updatedStr = &s
		}
		if d.Date > 0 {
			s := time.Unix(d.Date, 0).UTC().Format(time.RFC3339)
			refreshedStr = &s
		}
		effAvail := domain.IsEffectivelyAvailable(d.CategoryID, d.Available, d.Status)
		summaries[i] = domain.CompareListingSummary{
			ID:             d.ID,
			Title:          d.Title,
			URL:            d.URL(),
			Price:          convertMoney(pi.Amount, currency),
			Currency:       currency,
			PriceConfirmed: priceConfirmed,
			PriceUpdatedAt: pi.PriceUpdatedAt,
			CategoryID:     d.CategoryID,
			City:           cityName,
			SellerType:     sellerType,
			Available:      effAvail,
			VerifiedActive: effAvail,
			Status:         d.Status,
			CreatedAt:      createdStr,
			UpdatedAt:      updatedStr,
			RefreshedAt:    refreshedStr,
			FetchedAt:      &fetchedStr,
		}
	}

	// Assemble rows.
	var rows []domain.CompareRow
	addRow := func(key, label, kind string, values []any, optional bool) {
		if optional && !opts.IncludeEmpty && allValuesEmpty(values) {
			return
		}
		allEq := compareValuesAllEqual(values)
		if opts.OnlyDiff && allEq {
			return
		}
		row := domain.CompareRow{
			Key:       key,
			Label:     label,
			Kind:      kind,
			AllEqual:  allEq,
			BestIndex: computeBestIndex(key, values),
			Values:    values,
		}
		rows = append(rows, row)
	}

	// --- Core & Derived rows ---
	priceVals := make([]any, len(details))
	discountVals := make([]any, len(details))
	hasAnyDiscount := false
	for i, d := range details {
		if !d.PriceByAgreement && d.Price > 0 {
			priceVals[i] = convertMoney(d.Price, currency)
		}
		if pct, reg, ok := activeDiscount(d); ok {
			hasAnyDiscount = true
			discountVals[i] = fmt.Sprintf("-%.0f%% (was %s)", pct, domain.FormatMoney(reg, currency))
		}
	}
	addRow("price", "Price", domain.CompareKindCore, priceVals, false)
	if hasAnyDiscount {
		addRow("discount", "Discount", domain.CompareKindDerived, discountVals, true)
	}

	// Price/m² when any listing is real estate or has a computable price per m².
	hasRealEstate := false
	pm2Vals := make([]any, len(details))
	for i, d := range details {
		if domain.IsRealEstateCategory(d.CategoryID) {
			hasRealEstate = true
		}
		ad := domain.Ad{ID: d.ID, Title: d.Title, Price: d.Price, CategoryID: d.CategoryID}
		if pm2 := domain.PricePerM2(ad, &d); pm2 != nil && *pm2 > 0 {
			hasRealEstate = true
			pm2Vals[i] = convertMoney(*pm2, currency)
		}
	}
	if hasRealEstate {
		addRow("price_per_m2", "Price/m²", domain.CompareKindDerived, pm2Vals, false)
	}

	condVals := make([]any, len(details))
	statusVals := make([]any, len(details))
	cityVals := make([]any, len(details))
	distVals := make([]any, len(details))
	deliveryVals := make([]any, len(details))
	viewsVals := make([]any, len(details))
	publishedVals := make([]any, len(details))
	refreshedVals := make([]any, len(details))
	updatedVals := make([]any, len(details))
	photosVals := make([]any, len(details))

	for i, d := range details {
		cond := strings.TrimSpace(d.State)
		if cond == "" {
			cond = domain.ListingCondition(&d)
		}
		if cond != "" {
			condVals[i] = cond
		}

		if domain.IsEffectivelyAvailable(d.CategoryID, d.Available, d.Status) {
			statusVals[i] = "available"
		} else if s := strings.TrimSpace(d.Status); s != "" {
			statusVals[i] = s
		} else {
			statusVals[i] = "unavailable"
		}

		if c := d.MainCity(); c != nil && strings.TrimSpace(c.Name) != "" {
			cityLabel := c.Name
			if citiesByID != nil {
				if info, ok := citiesByID[c.ID]; ok && info.CantonName != "" {
					cityLabel = fmt.Sprintf("%s (%s)", c.Name, info.CantonName)
				}
			}
			cityVals[i] = cityLabel
		}

		if nearPoint != nil {
			if dist, ok := listingDistanceKM(d, nearPoint, citiesByID); ok {
				distVals[i] = math.Round(dist*10) / 10
			}
		}

		deliveryVals[i] = d.HasDelivery()
		viewsVals[i] = d.Views

		pub := d.CreatedAt
		if pub <= 0 {
			pub = d.Additional.CreatedAt
		}
		if pub > 0 {
			publishedVals[i] = time.Unix(pub, 0).UTC().Format("2006-01-02")
		}
		if d.Date > 0 {
			refreshedVals[i] = time.Unix(d.Date, 0).UTC().Format("2006-01-02")
		}
		if d.Additional.UpdatedAt > 0 {
			updatedVals[i] = time.Unix(d.Additional.UpdatedAt, 0).UTC().Format("2006-01-02")
		}
		photosVals[i] = len(d.Images)
	}

	addRow("condition", "Condition", domain.CompareKindCore, condVals, false)
	addRow("status", "Status", domain.CompareKindCore, statusVals, false)
	addRow("city", "City", domain.CompareKindCore, cityVals, false)
	if nearPoint != nil {
		addRow("distance_km", "Distance (km)", domain.CompareKindDerived, distVals, false)
	}
	addRow("delivery", "Delivery", domain.CompareKindCore, deliveryVals, false)
	addRow("views", "Views", domain.CompareKindCore, viewsVals, false)
	addRow("published", "Published", domain.CompareKindCore, publishedVals, true)
	addRow("refreshed", "Refreshed", domain.CompareKindCore, refreshedVals, true)
	addRow("updated", "Updated", domain.CompareKindCore, updatedVals, true)
	addRow("photos", "Photos", domain.CompareKindCore, photosVals, false)

	// --- Seller rows ---
	sellerVals := make([]any, len(details))
	phoneVals := make([]any, len(details))
	respVals := make([]any, len(details))
	medalsVals := make([]any, len(details))
	for i, d := range details {
		stype := "private"
		if strings.EqualFold(d.User.Type, "shop") {
			stype = "shop"
		}
		if u := strings.TrimSpace(d.User.Username); u != "" {
			sellerVals[i] = fmt.Sprintf("%s (%s)", u, stype)
		} else {
			sellerVals[i] = stype
		}
		phoneVals[i] = d.User.PhoneVerified
		if d.User.AvgResponseTime > 0 {
			respVals[i] = d.User.AvgResponseTime
		}
		medalsVals[i] = len(d.User.Medals)
	}
	addRow("seller", "Seller", domain.CompareKindSeller, sellerVals, false)
	addRow("seller_phone_verified", "Phone Verified", domain.CompareKindSeller, phoneVals, false)
	addRow("seller_response_time", "Avg Response (h)", domain.CompareKindSeller, respVals, true)
	addRow("seller_medals", "Medals", domain.CompareKindSeller, medalsVals, false)

	// --- Attribute rows ---
	triMaps := make([]map[string]any, len(details))
	attrLabels := make(map[string]string)
	attrCodes := make(map[string]bool)
	for i, d := range details {
		triMaps[i] = d.TriStateAttributes()
		for _, a := range d.Attributes {
			code := a.Code
			if code == "" {
				code = domain.NormaliseText(a.Name)
			}
			if code == "" {
				continue
			}
			attrCodes[code] = true
			if _, exists := attrLabels[code]; !exists && strings.TrimSpace(a.Name) != "" {
				attrLabels[code] = strings.TrimSpace(a.Name)
			}
		}
	}

	// Order attributes by descriptor order when all listings share a single category.
	descriptorRank := make(map[string]int)
	if len(catOrder) == 1 {
		if set, ok := attrCache[catOrder[0]]; ok {
			for idx, desc := range set.Descriptors {
				descriptorRank[desc.Code] = idx
				if _, exists := attrLabels[desc.Code]; !exists && strings.TrimSpace(desc.Name) != "" {
					attrLabels[desc.Code] = strings.TrimSpace(desc.Name)
				}
			}
		}
	}

	sortedCodes := make([]string, 0, len(attrCodes))
	for code := range attrCodes {
		sortedCodes = append(sortedCodes, code)
	}
	sort.Slice(sortedCodes, func(i, j int) bool {
		ri, oki := descriptorRank[sortedCodes[i]]
		rj, okj := descriptorRank[sortedCodes[j]]
		switch {
		case oki && okj:
			if ri != rj {
				return ri < rj
			}
		case oki:
			return true
		case okj:
			return false
		}
		return sortedCodes[i] < sortedCodes[j]
	})

	for _, code := range sortedCodes {
		vals := make([]any, len(details))
		for i := range details {
			vals[i] = triMaps[i][code]
		}
		label := attrLabels[code]
		if label == "" {
			label = code
		}
		addRow("attr:"+code, label, domain.CompareKindAttribute, vals, true)
	}

	var fromCachePtr *bool
	if hasFetchMeta {
		v := anyFromCache
		fromCachePtr = &v
	}
	nowStr := now.Format(time.RFC3339)
	return domain.CompareDocument{
		SchemaVersion:   domain.SchemaVersion,
		GeneratedAt:     nowStr,
		FetchedAt:       nowStr,
		FromCache:       fromCachePtr,
		SessionVerified: true,
		Listings:        summaries,
		Rows:            rows,
		Warnings:        warnings,
	}, nil
}

func convertMoney(amountKM float64, currency string) float64 {
	if currency == domain.CurrencyEUR {
		return math.Round(domain.KMToEUR(amountKM)*100) / 100
	}
	return math.Round(amountKM*100) / 100
}

func activeDiscount(d domain.ListingDetail) (pct float64, regularKM float64, ok bool) {
	if d.RegularPrice == nil || *d.RegularPrice <= 0 || d.Price <= 0 {
		return 0, 0, false
	}
	if !d.HasDiscount && !d.HasListingDiscount && d.Price >= *d.RegularPrice {
		return 0, 0, false
	}
	if d.Price >= *d.RegularPrice {
		return 0, 0, false
	}
	pct = (*d.RegularPrice - d.Price) / *d.RegularPrice * 100
	return pct, *d.RegularPrice, true
}

func listingDistanceKM(d domain.ListingDetail, near *domain.GeoPoint, citiesByID map[int]CityInfo) (float64, bool) {
	if near == nil {
		return 0, false
	}
	city := d.MainCity()
	if city == nil {
		return 0, false
	}
	if lat, lon, ok := city.Location.Float(); ok {
		return domain.HaversineKM(near.Lat, near.Lon, lat, lon), true
	}
	if citiesByID != nil && city.ID > 0 {
		if info, ok := citiesByID[city.ID]; ok {
			if lat, lon, ok := info.City.Location.Float(); ok {
				return domain.HaversineKM(near.Lat, near.Lon, lat, lon), true
			}
		}
	}
	return 0, false
}

func isEmptyCompareValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

func allValuesEmpty(values []any) bool {
	for _, v := range values {
		if !isEmptyCompareValue(v) {
			return false
		}
	}
	return true
}

func compareValuesAllEqual(values []any) bool {
	if len(values) <= 1 {
		return true
	}
	first := values[0]
	for _, v := range values[1:] {
		if !compareValuesEqual(first, v) {
			return false
		}
	}
	return true
}

func compareValuesEqual(a, b any) bool {
	aEmpty := isEmptyCompareValue(a)
	bEmpty := isEmptyCompareValue(b)
	if aEmpty && bEmpty {
		return true
	}
	if aEmpty != bEmpty {
		return false
	}
	if ab, okA := a.(bool); okA {
		bb, okB := b.(bool)
		return okB && ab == bb
	}
	if af, okA := rawFloat(a); okA {
		if bf, okB := rawFloat(b); okB {
			return math.Abs(af-bf) < 1e-9
		}
	}
	return strings.EqualFold(strings.TrimSpace(fmt.Sprint(a)), strings.TrimSpace(fmt.Sprint(b)))
}

func rawFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		s := strings.TrimSpace(strings.ReplaceAll(n, ",", "."))
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// bestDirection returns -1 for lower-is-better, +1 for higher-is-better, or 0 for none.
func bestDirection(key string) int {
	switch key {
	case "price", "price_per_m2", "distance_km",
		"attr:kilometra-a", "attr:kilometraza", "attr:km":
		return -1
	case "attr:godiste", "attr:year",
		"attr:ssd-kapacitet-gb", "attr:hdd-kapacitet-gb", "attr:interna-memorija", "attr:memorija",
		"attr:ram", "attr:ram-memorija", "attr:radna-memorija",
		"attr:baterija-trajanje", "attr:kapacitet-baterije",
		"attr:kilovata-kw", "attr:konjskih-snaga":
		return 1
	default:
		return 0
	}
}

var unitNumberRe = regexp.MustCompile(`(?i)^\s*(\d+(?:[.,]\d+)?)\s*([a-z]+)?`)

func parseComparableNumber(key string, v any) (float64, bool) {
	if isEmptyCompareValue(v) {
		return 0, false
	}
	var num float64
	var unit string
	switch n := v.(type) {
	case float64:
		num = n
	case float32:
		num = float64(n)
	case int:
		num = float64(n)
	case int64:
		num = float64(n)
	case string:
		s := strings.TrimSpace(n)
		// Strip Bosnian thousands dots like "185.000 km" -> "185000 km".
		cleaned := stripThousandsDots(s)
		m := unitNumberRe.FindStringSubmatch(cleaned)
		if len(m) < 2 {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil {
			return 0, false
		}
		num = parsed
		if len(m) >= 3 {
			unit = strings.ToLower(m[2])
		}
	default:
		return 0, false
	}

	// Normalize storage/memory units to GB for fair comparison (e.g. 1 TB vs 512 GB).
	if isCapacityKey(key) {
		switch unit {
		case "tb":
			num *= 1024
		case "mb":
			num /= 1024
		}
	}

	if (key == "price" || key == "price_per_m2") && num <= 0 {
		return 0, false
	}
	return num, true
}

func isCapacityKey(key string) bool {
	switch key {
	case "attr:ssd-kapacitet-gb", "attr:hdd-kapacitet-gb", "attr:interna-memorija",
		"attr:memorija", "attr:ram", "attr:ram-memorija", "attr:radna-memorija":
		return true
	default:
		return false
	}
}

var thousandsDotRe = regexp.MustCompile(`(\d)\.(\d{3})(?:\D|$)`)

func stripThousandsDots(s string) string {
	for thousandsDotRe.MatchString(s) {
		s = thousandsDotRe.ReplaceAllStringFunc(s, func(m string) string {
			return strings.Replace(m, ".", "", 1)
		})
	}
	return s
}

func computeBestIndex(key string, values []any) *int {
	dir := bestDirection(key)
	if dir == 0 || len(values) < 2 {
		return nil
	}
	bestIdx := -1
	var bestVal float64
	validCount := 0
	tied := false

	for i, v := range values {
		num, ok := parseComparableNumber(key, v)
		if !ok {
			continue
		}
		validCount++
		if bestIdx == -1 {
			bestIdx = i
			bestVal = num
			continue
		}
		if math.Abs(num-bestVal) < 1e-9 {
			tied = true
			continue
		}
		better := (dir < 0 && num < bestVal) || (dir > 0 && num > bestVal)
		if better {
			bestIdx = i
			bestVal = num
			tied = false
		}
	}
	if validCount < 2 || bestIdx < 0 || tied {
		return nil
	}
	return &bestIdx
}
