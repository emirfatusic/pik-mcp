package domain

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// SimilarOptions configures candidate query generation for `pik similar`.
type SimilarOptions struct {
	PriceMargin float64
	PriceFrom   *int
	PriceTo     *int
	BrandIDs    []int
	CantonIDs   []int
	CityIDs     []int
	SameBrand   bool
	SameState   bool
	PerPage     int
}

// BuildSimilarQueries produces a compact set of complementary SearchQueries to
// collect candidate listings similar to src without hammering the API.
func BuildSimilarQueries(src ListingDetail, opts SimilarOptions) []SearchQuery {
	perPage := opts.PerPage
	if perPage <= 0 {
		perPage = MaxPerPage
	}

	priceFrom, priceTo := resolveSimilarPriceWindow(src.Price, opts)
	state := ""
	if opts.SameState && src.State != "" {
		state = src.State
	}

	base := SearchQuery{
		PriceFrom: priceFrom,
		PriceTo:   priceTo,
		CantonIDs: append([]int(nil), opts.CantonIDs...),
		CityIDs:   append([]int(nil), opts.CityIDs...),
		State:     state,
		PerPage:   perPage,
		Page:      1,
	}
	if src.CategoryID != 0 {
		cat := src.CategoryID
		base.CategoryID = &cat
	}

	var queries []SearchQuery
	seenKeys := map[string]bool{}
	add := func(q SearchQuery) {
		k := querySignature(q)
		if seenKeys[k] {
			return
		}
		seenKeys[k] = true
		queries = append(queries, q)
	}

	brandIDs := append([]int(nil), opts.BrandIDs...)
	if len(brandIDs) == 0 && (opts.SameBrand || src.Brand.ID != 0) && src.Brand.ID != 0 {
		brandIDs = []int{src.Brand.ID}
	}

	// 1. Same brand (and model if available) within category & price window.
	if len(brandIDs) > 0 {
		if src.ModelID != 0 {
			qModel := base
			qModel.BrandIDs = brandIDs
			m := src.ModelID
			qModel.ModelID = &m
			add(qModel)
		}
		qBrand := base
		qBrand.BrandIDs = brandIDs
		add(qBrand)
	}

	// 2. Spec/model token queries (across all brands unless --same-brand).
	if !opts.SameBrand || len(brandIDs) == 0 {
		for _, kw := range extractSearchKeywords(src) {
			qKW := base
			qKW.Keyword = kw
			if opts.SameBrand && len(brandIDs) > 0 {
				qKW.BrandIDs = brandIDs
			}
			add(qKW)
		}
	} else {
		// Even with --same-brand, add the top distinctive spec keyword so
		// sellers who left the brand attribute unset or have >100 results match.
		kws := extractSearchKeywords(src)
		if len(kws) > 0 {
			qKW := base
			qKW.BrandIDs = brandIDs
			qKW.Keyword = kws[0]
			add(qKW)
		}
	}

	// 3. Fallback broad category query when neither brand nor keywords yielded anything.
	if len(queries) == 0 {
		add(base)
	}
	return queries
}

func resolveSimilarPriceWindow(srcPrice float64, opts SimilarOptions) (*int, *int) {
	pf, pt := opts.PriceFrom, opts.PriceTo
	if srcPrice > 0 && opts.PriceMargin > 0 {
		if pf == nil {
			v := int(math.Floor(srcPrice * (1 - opts.PriceMargin)))
			if v < 1 {
				v = 1
			}
			pf = &v
		}
		if pt == nil {
			v := int(math.Ceil(srcPrice * (1 + opts.PriceMargin)))
			if v < 1 {
				v = 1
			}
			pt = &v
		}
	}
	return pf, pt
}

func querySignature(q SearchQuery) string {
	var b strings.Builder
	b.WriteString(q.Keyword)
	b.WriteByte('|')
	if q.CategoryID != nil {
		b.WriteString(strconv.Itoa(*q.CategoryID))
	}
	b.WriteByte('|')
	for i, id := range q.BrandIDs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(id))
	}
	b.WriteByte('|')
	if q.ModelID != nil {
		b.WriteString(strconv.Itoa(*q.ModelID))
	}
	b.WriteByte('|')
	b.WriteString(q.State)
	return b.String()
}

var similarStopWords = map[string]bool{
	"prodajem": true, "prodaja": true, "akcija": true, "hitno": true, "novo": true, "nov": true,
	"polovan": true, "polovno": true, "stanje": true, "odlicno": true, "odlican": true, "kao": true,
	"top": true, "super": true, "extra": true, "bez": true, "zamjena": true, "zamjene": true,
	"garancija": true, "mjeseci": true, "godina": true, "laptop": true, "racunar": true,
	"auto": true, "automobil": true, "vozilo": true, "stan": true, "kuca": true, "mobitel": true,
	"telefon": true, "sa": true, "za": true, "na": true, "od": true, "do": true, "ili": true,
	"je": true, "su": true, "ima": true, "nema": true, "full": true, "oprema": true,
	"gb": true, "tb": true, "ssd": true, "hdd": true, "ram": true, "ddr4": true, "ddr5": true,
	"fhd": true, "ips": true, "led": true, "win": true, "windows": true, "refurb": true,
	"novi": true, "model": true, "akcijska": true, "cijena": true, "garanciji": true, "kutija": true,
	"original": true, "orginal": true, "gratis": true, "dostava": true, "besplatna": true, "crni": true,
	"bijeli": true, "plavi": true, "zlatni": true, "gold": true, "black": true, "white": true, "silver": true,
	"dual": true, "sim": true, "wifi": true, "smart": true, "gaming": true, "digitalni": true, "fotoaparat": true,
	"monitor": true, "televizor": true, "bicikl": true, "biciklo": true, "sat": true, "muski": true, "zenski": true,
}

func isSpecUnitToken(tok string) bool {
	s := strings.ToLower(tok)
	if s == "" {
		return false
	}
	i := 0
	for i < len(s) && (s[i] >= '0' && s[i] <= '9') {
		i++
	}
	if i == 0 || i == len(s) {
		return false
	}
	unit := s[i:]
	switch unit {
	case "gb", "tb", "mb", "kb", "hz", "mhz", "ghz", "w", "kw", "ks", "mah",
		"mp", "mm", "cm", "kg", "gr", "g", "l", "ml", "v", "a", "bit", "fps", "ms", "km", "god", "mj", "h", "in", "pa":
		return true
	}
	return false
}

// extractSearchKeywords picks up to 2 high-signal search keywords from src
// (for example a CPU model like "1235U" or a concise model phrase from title).
func extractSearchKeywords(src ListingDetail) []string {
	var kws []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		key := strings.ToLower(s)
		if s == "" || seen[key] {
			return
		}
		seen[key] = true
		kws = append(kws, s)
	}

	attrs := src.TriStateAttributes()
	for _, code := range []string{"model-procesora", "model", "oznaka"} {
		if raw, ok := attrs[code]; ok && raw != nil {
			tokens := alphaNumTokens(fmtString(raw))
			// Prefer a specific alphanumeric code (contains both letters and digits).
			for _, tok := range tokens {
				if hasLetterAndDigit(tok) && len(tok) >= 4 {
					add(tok)
					break
				}
			}
		}
	}

	// Look for high-signal alphanumeric model codes in the title (e.g. 1235U, L14, T14s, 5650U).
	for _, kw := range ExtractTitleKeywords(src.Title, src.Brand.Name) {
		if len(kws) >= 2 {
			break
		}
		add(kw)
	}

	// Fall back to high-signal spec/model codes in description when title and
	// structured attributes yielded fewer than 2 keywords.
	if len(kws) < 2 && src.DescriptionText() != "" {
		brandNorm := NormaliseText(src.Brand.Name)
		for _, tok := range alphaNumTokens(src.DescriptionText()) {
			if len(kws) >= 2 {
				break
			}
			norm := NormaliseText(tok)
			if norm == brandNorm || similarStopWords[norm] || isSpecUnitToken(tok) {
				continue
			}
			if hasLetterAndDigit(tok) && len(tok) >= 4 && len(tok) <= 10 && digitCount(tok) <= 5 {
				add(tok)
			}
		}
	}
	return kws
}

func digitCount(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			n++
		}
	}
	return n
}

// ExtractTitleKeywords picks up to 2 high-signal search keywords from a listing
// title, preferring alphanumeric model codes and falling back to a 2-token phrase.
func ExtractTitleKeywords(title, brand string) []string {
	var kws []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		key := strings.ToLower(s)
		if s == "" || seen[key] {
			return
		}
		seen[key] = true
		kws = append(kws, s)
	}
	brandNorm := NormaliseText(brand)
	titleTokens := alphaNumTokens(title)
	for _, tok := range titleTokens {
		norm := NormaliseText(tok)
		if norm == brandNorm || similarStopWords[norm] || isSpecUnitToken(tok) {
			continue
		}
		if hasLetterAndDigit(tok) && len(tok) >= 3 && len(kws) < 2 {
			add(tok)
		}
	}
	if len(kws) < 2 {
		var parts []string
		for _, tok := range titleTokens {
			norm := NormaliseText(tok)
			if norm == brandNorm || similarStopWords[norm] || isSpecUnitToken(tok) || len(tok) < 2 {
				continue
			}
			parts = append(parts, tok)
			if len(parts) == 2 {
				break
			}
		}
		if len(parts) > 0 {
			add(strings.Join(parts, " "))
		}
	}
	return kws
}

var dealBenchmarkStopWords = map[string]bool{
	"god": true, "godiste": true, "g": true,
	"moze": true, "moguca": true, "moguce": true, "zamjena": true,
	"fiksno": true, "kes": true, "povoljno": true,
	"navigacija": true, "navi": true, "klima": true, "kuka": true, "panorama": true, "koza": true,
	"reg": true, "registrovan": true, "registrovana": true, "registrovano": true, "registracije": true,
	"tek": true, "uvezen": true, "uvezena": true, "uvezeno": true, "placeno": true, "carina": true, "sve": true,
	"facelift": true, "restyling": true, "optic": true, "optik": true, "look": true,
	"paket": true, "edition": true, "exclusive": true, "line": true,
	"xdrive": true, "quattro": true, "4motion": true, "4matic": true, "awd": true, "4x4": true,
	"tdi": true, "cdi": true, "cdti": true, "hdi": true, "dci": true, "tsi": true, "tfsi": true,
	"fsi": true, "jtd": true, "crdi": true, "mpi": true, "sdi": true, "dti": true, "d4d": true,
	"benzin": true, "dizel": true, "plin": true, "hybrid": true, "hibrid": true,
	"servis": true, "servisna": true, "kljuc": true, "kljuca": true, "vlasnik": true, "prvi": true,
	"automatik": true, "manuelni": true, "manual": true, "dsg": true,
	"usisivac": true, "usisivaci": true, "usisavac": true, "vacuum": true, "cleaner": true,
	"stapni": true, "akumulatorski": true, "aku": true, "bezicni": true, "2u1": true, "3u1": true, "4u1": true,
	"busilica": true, "brusilica": true, "grijalica": true, "kalolifer": true, "freza": true, "snijeg": true,
	"stolica": true, "uredska": true, "kancelarijska": true, "komplet": true, "set": true,
}

var dealCosmeticMarkers = map[string]bool{
	"optic": true, "optik": true, "look": true, "replika": true, "replica": true,
}

var dealCosmeticTrimTokens = map[string]bool{
	"rs": true, "vrs": true, "amg": true, "gti": true, "gtd": true, "gte": true,
	"rline": true, "sline": true, "m": true, "r": true, "s": true,
}

// ExtractDealBenchmarkQuery builds a concise 2-3 token brand/model query from a
// listing title for benchmarking comparable listings on the market.
func ExtractDealBenchmarkQuery(title, brand string) string {
	return extractDealQuery(title, brand, true)
}

// ExtractDealModelQuery extracts 1-2 concise model tokens from a listing title
// when the brand is already constrained via BrandID on the search API.
func ExtractDealModelQuery(title, brand string) string {
	return extractDealQuery(title, brand, false)
}

func extractDealQuery(title, brand string, includeBrand bool) string {
	titleTokens := alphaNumTokens(title)
	var parts []string
	seen := map[string]bool{}
	if b := strings.TrimSpace(brand); b != "" {
		if includeBrand {
			parts = append(parts, b)
		}
		seen[NormaliseText(b)] = true
		for _, bt := range alphaNumTokens(b) {
			seen[NormaliseText(bt)] = true
		}
		if NormaliseText(b) == "volkswagen" {
			seen["vw"] = true
		}
	}

	maxParts := 2
	minParts := 1
	if includeBrand {
		maxParts = 3
		minParts = 2
	}

	hasCosmeticMarker := false
	for _, tok := range titleTokens {
		if dealCosmeticMarkers[NormaliseText(tok)] {
			hasCosmeticMarker = true
			break
		}
	}

	isSkippable := func(idx int) bool {
		tok := titleTokens[idx]
		norm := NormaliseText(tok)
		if similarStopWords[norm] || dealBenchmarkStopWords[norm] || isSpecUnitToken(tok) || seen[norm] {
			return true
		}
		if hasCosmeticMarker && dealCosmeticTrimTokens[norm] {
			return true
		}
		if isLikelyYearOrPhoneToken(tok) {
			return true
		}
		if hasDigit(tok) {
			for _, suf := range []string{"tdi", "cdi", "hdi", "dci", "tsi", "tfsi", "jtd", "crdi", "sdi", "mpi"} {
				if strings.HasSuffix(norm, suf) {
					return true
				}
			}
			if isDisplacementPart(title, titleTokens, idx) {
				return true
			}
		}
		return false
	}

	for i := 0; i < len(titleTokens); i++ {
		tok := titleTokens[i]
		norm := NormaliseText(tok)
		if isSkippable(i) {
			continue
		}
		// Collapse "X Drive" / "X-Drive" since it denotes drivetrain rather than a model.
		if norm == "x" && i+1 < len(titleTokens) && NormaliseText(titleTokens[i+1]) == "drive" {
			i++
			continue
		}
		// Skip decimal display diagonals (e.g. "15.6\"", "17,3\"") so they are not
		// emitted as standalone model tokens like "HP 17 3".
		if isDisplayInchPair(title, titleTokens, i) {
			i++
			continue
		}
		if len(tok) == 1 && !hasDigit(tok) {
			// Preserve single-letter vehicle class/series codes (e.g. "A 160", "B 180",
			// "C 200", "E 220", "S 350", "X 5", "Q 5") when followed by a numeric token,
			// while ignoring standalone letters or common Bosnian prepositions ("i", "u", "o", "k").
			c := norm[0]
			isModelLetter := c >= 'a' && c <= 'z' && c != 'i' && c != 'u' && c != 'o' && c != 'k'
			nextStartsDigit := false
			for j := i + 1; j < len(titleTokens); j++ {
				if isSkippable(j) {
					continue
				}
				nt := titleTokens[j]
				nextStartsDigit = nt[0] >= '0' && nt[0] <= '9'
				break
			}
			if !isModelLetter || !nextStartsDigit {
				continue
			}
		}
		seen[norm] = true
		parts = append(parts, tok)
		if len(parts) == maxParts {
			break
		}
	}
	if len(parts) < minParts {
		return ""
	}
	return strings.Join(parts, " ")
}

func isDisplacementPart(title string, tokens []string, i int) bool {
	tok := tokens[i]
	if len(tok) != 1 || tok[0] < '1' || tok[0] > '6' || i+1 >= len(tokens) {
		return false
	}
	next := tokens[i+1]
	if next == "" || next[0] < '0' || next[0] > '9' {
		return false
	}
	// Match literal "X.Y" engine displacements like "2.0", "1.6", "2.7tdi".
	needle := tok + "." + next[:1]
	return strings.Contains(title, needle)
}

func isDisplayInchPair(title string, tokens []string, i int) bool {
	if i+1 >= len(tokens) {
		return false
	}
	tok, next := tokens[i], tokens[i+1]
	if len(tok) != 2 || tok[0] != '1' || tok[1] < '0' || tok[1] > '8' {
		return false
	}
	if len(next) != 1 || next[0] < '0' || next[0] > '9' {
		return false
	}
	return strings.Contains(title, tok+"."+next) || strings.Contains(title, tok+","+next)
}

func isLikelyYearOrPhoneToken(tok string) bool {
	if len(tok) < 4 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return false
		}
	}
	if len(tok) >= 6 {
		return true
	}
	if len(tok) == 4 {
		if y, err := strconv.Atoi(tok); err == nil && y >= 1980 && y <= 2035 {
			return true
		}
	}
	return false
}

func hasDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

// ScoreSimilarity computes a similarity score (>= 0) between src and cand.
// When candDetail is non-nil, full attributes and description are included.
func ScoreSimilarity(src ListingDetail, cand Ad, candDetail *ListingDetail) float64 {
	var score float64

	// 1. Brand match (+25).
	if src.Brand.ID != 0 && cand.BrandID == src.Brand.ID {
		score += 25
	} else if src.Brand.Name != "" && cand.BrandName != "" && sameText(src.Brand.Name, cand.BrandName) {
		score += 25
	} else if src.Brand.Name != "" && strings.Contains(NormaliseText(cand.Title), NormaliseText(src.Brand.Name)) {
		score += 20
	}

	// 2. Model match (+20).
	if src.Model.Name != "" && cand.ModelName != "" && sameText(src.Model.Name, cand.ModelName) {
		score += 20
	} else if src.Model.Name != "" && strings.Contains(NormaliseText(cand.Title), NormaliseText(src.Model.Name)) {
		score += 15
	}

	// 3. State match (+8).
	if src.State != "" && cand.State == src.State {
		score += 8
	}

	// 4. Price proximity (up to +25; penalize 0/missing price when source has price).
	if src.Price > 0 {
		if cand.Price > 0 {
			ratioDiff := math.Abs(cand.Price-src.Price) / src.Price
			if ratioDiff < 1 {
				score += 25 * (1 - ratioDiff)
			}
		} else {
			score -= 10
		}
	}

	// 5. Structured attribute overlap.
	srcAttrs := src.TriStateAttributes()
	if candDetail != nil {
		score += scoreDetailAttributes(srcAttrs, candDetail.TriStateAttributes())
	} else {
		score += scoreCardAttributes(srcAttrs, cand)
	}

	// 6. Title, description & key hardware attribute token overlap.
	srcText := src.Title + " " + src.DescriptionText()
	for _, code := range []string{"model-procesora", "graficka-karta-model", "ram", "model", "oznaka"} {
		if v, ok := srcAttrs[code]; ok && v != nil {
			if s := fmtString(v); s != "" {
				srcText += " " + s
			}
		}
	}
	candText := cand.Title
	if candDetail != nil && candDetail.DescriptionText() != "" {
		candText += " " + candDetail.DescriptionText()
	}
	score += scoreTokenOverlap(srcText, candText, src.Title, cand.Title)

	if score < 0 {
		return 0
	}
	return math.Round(score*10) / 10
}

func scoreDetailAttributes(srcAttrs, candAttrs map[string]any) float64 {
	var attrScore float64
	var boolPts float64
	for code, sv := range srcAttrs {
		if sv == nil {
			continue
		}
		cv, ok := candAttrs[code]
		if !ok || cv == nil {
			continue
		}
		switch s := sv.(type) {
		case bool:
			if cb, ok := cv.(bool); ok && s && cb {
				boolPts += 1.5
			}
		case float64:
			if cf := floatFromAny(cv); cf != nil {
				denom := math.Max(math.Abs(s), math.Max(math.Abs(*cf), 1))
				diff := math.Abs(s-*cf) / denom
				if diff <= 0.5 {
					attrScore += 8 * (1 - diff/0.5)
				}
			}
		default:
			ss := NormaliseText(fmtString(s))
			cs := NormaliseText(fmtString(cv))
			if ss == "" || cs == "" {
				continue
			}
			if ss == cs {
				attrScore += 8
				continue
			}
			// Compare numeric-prefixed enum strings like "14" vs "14.1" or "8 GB" vs "16 GB".
			if sn, sok := leadingFloat(fmtString(s)); sok {
				if cn, cok := leadingFloat(fmtString(cv)); cok {
					denom := math.Max(math.Abs(sn), math.Max(math.Abs(cn), 1))
					diff := math.Abs(sn-cn) / denom
					if diff <= 0.5 {
						attrScore += 6 * (1 - diff/0.5)
						continue
					}
				}
			}
			if strings.Contains(cs, ss) || strings.Contains(ss, cs) {
				attrScore += 5
			} else if sharedAlphaNum(fmtString(s), fmtString(cv)) {
				attrScore += 4
			}
		}
	}
	if boolPts > 8 {
		boolPts = 8
	}
	if attrScore > 45 {
		attrScore = 45
	}
	return attrScore + boolPts
}

func scoreCardAttributes(srcAttrs map[string]any, cand Ad) float64 {
	var score float64
	if cand.Year != nil {
		if sy := floatFromAny(srcAttrs["godiste"]); sy != nil {
			diff := math.Abs(*sy - float64(*cand.Year))
			if diff <= 5 {
				score += 10 * (1 - diff/5)
			}
		}
	}
	if cand.Fuel != "" {
		if sf, ok := srcAttrs["gorivo"]; ok && sameText(fmtString(sf), cand.Fuel) {
			score += 10
		}
	}
	if cand.Transmission != "" {
		if st, ok := srcAttrs["transmisija"]; ok && sameText(fmtString(st), cand.Transmission) {
			score += 8
		}
	}
	if cand.PowerKW != nil {
		if sp := floatFromAny(srcAttrs["kilovata-kw"]); sp != nil {
			denom := math.Max(*sp, 1)
			diff := math.Abs(*sp-float64(*cand.PowerKW)) / denom
			if diff <= 0.4 {
				score += 8 * (1 - diff/0.4)
			}
		}
	}
	return score
}

func scoreTokenOverlap(srcText, candText, srcTitle, candTitle string) float64 {
	srcTokens := meaningfulTokens(srcText)
	candSet := toTokenSet(candText)
	candTitleSet := toTokenSet(candTitle)
	srcTitleSet := toTokenSet(srcTitle)

	var pts float64
	seen := map[string]bool{}
	for _, tok := range srcTokens {
		if seen[tok] {
			continue
		}
		seen[tok] = true
		if !candSet[tok] {
			continue
		}
		weight := 2.0
		if hasLetterAndDigit(tok) {
			weight = 6.0
		}
		if srcTitleSet[tok] && candTitleSet[tok] {
			weight *= 1.5
		}
		pts += weight
	}
	if pts > 35 {
		pts = 35
	}
	return pts
}

func alphaNumTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func meaningfulTokens(s string) []string {
	raw := alphaNumTokens(s)
	out := make([]string, 0, len(raw))
	for _, t := range raw {
		norm := NormaliseText(t)
		if len(norm) < 2 || similarStopWords[norm] {
			continue
		}
		out = append(out, norm)
	}
	return out
}

func toTokenSet(s string) map[string]bool {
	tokens := meaningfulTokens(s)
	m := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		m[t] = true
	}
	return m
}

func hasLetterAndDigit(s string) bool {
	hasL, hasD := false, false
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasL = true
		} else if unicode.IsDigit(r) {
			hasD = true
		}
	}
	return hasL && hasD
}

func sharedAlphaNum(a, b string) bool {
	aset := toTokenSet(a)
	for _, t := range meaningfulTokens(b) {
		if aset[t] && len(t) >= 3 {
			return true
		}
	}
	return false
}

func leadingFloat(s string) (float64, bool) {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) == 0 {
		return 0, false
	}
	return parseNumber(strings.ReplaceAll(fields[0], ",", "."))
}

func fmtString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return formatNum(t)
	case int:
		return strconv.Itoa(t)
	default:
		return ""
	}
}
