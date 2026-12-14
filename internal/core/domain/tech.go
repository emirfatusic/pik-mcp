package domain

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// TechSpecs holds normalized hardware specifications derived from listing
// detail attributes and/or title text for computers, laptops, tablets, and phones.
type TechSpecs struct {
	CPUVendor   string   `json:"cpu_vendor,omitempty"`   // "intel" | "amd" | "apple"
	CPUTier     string   `json:"cpu_tier,omitempty"`     // "i3" | "i5" | "i7" | "i9" | "ryzen3" | "ryzen5" | "ryzen7" | "ryzen9" | "m1" | ...
	CPUModel    string   `json:"cpu_model,omitempty"`    // e.g. "i5-1235U", "Ryzen 7 5825U", "M2 Pro"
	CPUGen      *int     `json:"cpu_gen,omitempty"`      // Intel 1..14; AMD series 2..9 (e.g. 5 for 5825U); Apple 1..4
	RAMGB       *int     `json:"ram_gb,omitempty"`       // e.g. 16
	RAMType     string   `json:"ram_type,omitempty"`     // "ddr3" | "ddr4" | "ddr5" | "lpddr4" | "lpddr4x" | "lpddr5" | "lpddr5x"
	SSDGB       *int     `json:"ssd_gb,omitempty"`       // e.g. 512 (1TB / 1024GB normalized to 1000)
	StorageType string   `json:"storage_type,omitempty"` // "nvme" | "ssd" | "hdd"
	DisplayInch *float64 `json:"display_inch,omitempty"` // e.g. 14, 15.6
	Resolution  string   `json:"resolution,omitempty"`   // "hd" | "fhd" | "qhd" | "4k"
	IPS         bool     `json:"ips,omitempty"`
	OLED        bool     `json:"oled,omitempty"`
	Touch       bool     `json:"touch,omitempty"`
}

// IsEmpty reports whether no tech specification fields were extracted.
func (t *TechSpecs) IsEmpty() bool {
	if t == nil {
		return true
	}
	return t.CPUVendor == "" &&
		t.CPUTier == "" &&
		t.CPUModel == "" &&
		t.CPUGen == nil &&
		t.RAMGB == nil &&
		t.RAMType == "" &&
		t.SSDGB == nil &&
		t.StorageType == "" &&
		t.DisplayInch == nil &&
		t.Resolution == "" &&
		!t.IPS &&
		!t.OLED &&
		!t.Touch
}

// techCategoryIDs covers PIK Computers & Electronics categories where
// structured attributes are frequently omitted or misentered by sellers.
var techCategoryIDs = map[int]bool{
	6:   true, // Kompjuteri
	7:   true, // Mobilni uređaji
	31:  true, // Mobiteli
	39:  true, // Laptopi
	40:  true, // Desktop računari
	41:  true, // Serveri
	147: true, // Komponente
	151: true, // Procesori
	153: true, // RAM memorija
	154: true, // Hard diskovi / SSD
	155: true, // Grafičke kartice
	156: true, // Matične ploče
	160: true, // Monitori
	754: true, // Tableti
}

// IsTechCategory reports whether categoryID belongs to Computers & Electronics
// (Laptops, Desktop PCs, Components, Tablets, Phones).
func IsTechCategory(categoryID int) bool {
	return techCategoryIDs[categoryID]
}

var (
	// GPU + VRAM stripping patterns so discrete GPU memory ("Quadro P620 4GB",
	// "MX150 2GB", "GTX 1650 4GB", "RTX 3060 6GB") is never misparsed as RAM.
	gpuVRAMPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(?:nvidia\s+)?(?:geforce\s+)?(?:rtx|gtx|gt|mx)\s*\d{3,4}(?:\s*(?:ti|super|max-?q))?\s*[-/]?\s*\d{1,2}\s*gb(?:\s*g?ddr\d+x?)?\b`),
		regexp.MustCompile(`(?i)\b(?:nvidia\s+)?quadro\s+[a-z]?\d{3,4}[a-z]?\s*[-/]?\s*\d{1,2}\s*gb(?:\s*g?ddr\d+x?)?\b`),
		regexp.MustCompile(`(?i)\b(?:amd\s+)?radeon(?:\s+(?:rx|pro|vega|r\d))?\s*[a-z]?\d{3,4}[a-z]?\s*[-/]?\s*\d{1,2}\s*gb(?:\s*g?ddr\d+x?)?\b`),
		regexp.MustCompile(`(?i)\b(?:rx)\s*\d{3,4}[a-z]?\s*[-/]?\s*\d{1,2}\s*gb(?:\s*g?ddr\d+x?)?\b`),
		regexp.MustCompile(`(?i)\b(?:radeon|geforce|nvidia|grafik[ae]?|gpu|vram)\s+\d{1,2}\s*gb(?:\s*g?ddr\d+x?)?\b`),
		regexp.MustCompile(`(?i)\b\d{1,2}\s*gb\s*(?:vram|gddr\d+x?|grafik[ae]?)\b`),
	}

	// M.2 SSD context stripping so "512GB M2 SSD" or "NVMe M2" is not misparsed as Apple M2.
	m2StorageContextRe = regexp.MustCompile(`(?i)(?:(?:ssd|nvme|sata|pcie|disk|slot|\d+\s*(?:gb|tb)?)\s+m\.?2\b|\bm\.?2\s+(?:ssd|nvme|sata|pcie|2280|2242|2230|(?:128|240|250|256|480|500|512|1000|1024|2000)\s*(?:gb)?|[1-8]\s*tb)\b)`)

	// Swap/trade clause stripping so "MOZE ZAMJENA ZA M1 AIR" does not pollute
	// the advertised device's CPU, RAM, or storage specs.
	swapClauseRe = regexp.MustCompile(`(?i)\b(?:mo[zž]e\s+)?(?:zamj?ena|mijenjam|menjam)\s+za\b[^\n]*`)

	// Integrated GPU names containing HD/UHD (e.g. "Intel UHD Graphics", "UHD 620",
	// "UHD INTRL") so they are not misparsed as 4K/HD display resolutions.
	igpuHDRe = regexp.MustCompile(`(?i)\b(?:intel\s+u?hd(?:\s+graphics)?(?:\s+(?:[4-7]\d{2}|[3-5]\d00))?|u?hd\s+(?:graphics|grafik[ae]?|intel|intrl|(?:[4-7]\d{2}|[3-5]\d00)))\b`)

	// Non-touchscreen "touch" hardware features ("Touch ID", "Touch Bar", "TouchPad").
	nonScreenTouchRe = regexp.MustCompile(`(?i)\btouch\s*(?:id|bar|pad)\b`)

	// CPU patterns
	intelFullRe      = regexp.MustCompile(`(?i)\bi([3579])[-\s]?(\d{4,5}(?:\s+(?:g[147]|h[kqxs])|[a-z]{1,2}\d?)?)\b`)
	intelGenAfterRe  = regexp.MustCompile(`(?i)\bi([3579])[-\s]+(\d{1,2})(?:\.?\s*gen(?:eracij[ae])?|\s*(?:th|nd|rd|st)(?:\s*gen(?:eracij[ae])?)?)\b`)
	intelGenBeforeRe = regexp.MustCompile(`(?i)\b(\d{1,2})(?:\.?\s*gen(?:eracij[ae])?|\s*(?:th|nd|rd|st)(?:\s*gen(?:eracij[ae])?)?)\s+(?:core\s+)?i([3579])\b`)
	intelBareRe      = regexp.MustCompile(`(?i)\b(?:core\s+)?i([3579])\b`)

	amdRyzenRe      = regexp.MustCompile(`(?i)\b(?:amd\s+)?ryzen\s*([3579])(?:\s*(pro))?(?:[-\s]+(\d{4}[a-z]{0,2}))?\b`)
	amdShortRe      = regexp.MustCompile(`(?i)\br([3579])[-\s](\d{4}[a-z]{1,2})\b`)
	appleSiliconRe  = regexp.MustCompile(`(?i)\b(?:apple\s+)?(m[1-4])(?:\s+(pro|max|ultra))?\b`)
	leadingDigitsRe = regexp.MustCompile(`^\d+`)

	// RAM & storage patterns
	ramTypeRe         = regexp.MustCompile(`(?i)(?:\b|ram)(lpddr5x?|lpddr4x?|ddr[345])\b`)
	ramAfterWithGBRe  = regexp.MustCompile(`(?i)\b(\d{1,3})\s*gb\s*(?:ram(?:\s*(?:ddr[345]|lpddr[45]x?))?|ddr[345]|lpddr[45]x?)\b`)
	ramAfterNoGBRe    = regexp.MustCompile(`(?i)\b(\d{1,3})\s+(?:ram(?:\s*(?:ddr[345]|lpddr[45]x?))?|ddr[345]|lpddr[45]x?)\b`)
	ramBeforeRe       = regexp.MustCompile(`(?i)\bram\s*[:=-]?\s*(\d{1,3})\s*(?:gb)?\b`)
	storageNVMeRe     = regexp.MustCompile(`(?i)(?:\b|\d)(?:nvme|pcie\s*ssd)\b`)
	storageSSDRe      = regexp.MustCompile(`(?i)(?:\b|\d)(?:ssd|m\.?2)\b`)
	storageHDDRe      = regexp.MustCompile(`(?i)(?:\b|\d)hdd\b`)
	ssdTBAfterRe      = regexp.MustCompile(`(?i)\b([1-8])\s*tb\b(?:\s*(nvme|ssd|m\.?2|hdd))?`)
	ssdTBBeforeRe     = regexp.MustCompile(`(?i)\b(?:(?:nvme|ssd)\s*[:=-]?\s*|m\.?2(?:\s*[:=-]\s*|\s+))([1-8])\s*tb\b`)
	ssdGBAfterRe      = regexp.MustCompile(`(?i)\b(\d{2,4})(\s*gb)?\s*(?:nvme|ssd|m\.?2)\b`)
	ssdGBBeforeRe     = regexp.MustCompile(`(?i)\b(?:(?:nvme|ssd)\s*[:=-]?\s*|m\.?2(?:\s*[:=-]\s*|\s+))(\d{2,4})(\s*gb)?\b`)
	slashGBRe         = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:gb)?\s*/+\s*(\d{2,4})\s*(?:gb)?\b`)
	slashReversedGBRe = regexp.MustCompile(`(?i)\b(\d{2,4})\s*gb\s*/+\s*(\d{1,2})\s*gb\b`)
	slashTBRe         = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:gb)?\s*/+\s*([1-8])\s*tb\b`)
	genericGBRe       = regexp.MustCompile(`(?i)\b(\d{1,4})\s*gb\b`)

	// Display, resolution, panel patterns
	displayInchQuoteDecimalRe = regexp.MustCompile(`\b(\d{2})(?:"|''|”)(\d)\b`)
	displayInchRe             = regexp.MustCompile(`(?i)\b(\d{2}(?:[.,]\d)?)\s*(?:"|''|”|\s*(?:inch(?:a|es)?|inc(?:a|i)?)\b)`)
	res4KRe       = regexp.MustCompile(`(?i)\b(?:4k|uhd|3840\s*[x×]\s*2160)\b`)
	resQHDRe      = regexp.MustCompile(`(?i)\b(?:qhd\+?|wqhd|2k|2560\s*[x×]\s*(?:1440|1600)|2880\s*[x×]\s*1800|3k)\b`)
	resFHDRe      = regexp.MustCompile(`(?i)\b(?:fhd\+?|full\s*hd|1920\s*[x×]\s*(?:1080|1200))\b`)
	resHDRe       = regexp.MustCompile(`(?i)\b(?:hd\+?|1366\s*[x×]\s*768|1600\s*[x×]\s*900)\b`)
	panelIPSRe    = regexp.MustCompile(`(?i)\bips\b`)
	panelOLEDRe   = regexp.MustCompile(`(?i)\b(?:am)?oled\b`)
	panelTouchRe  = regexp.MustCompile(`(?i)\b(?:touch(?:screen)?|ekran\s+na\s+dodir|osjetljiv\s+na\s+dodir)\b`)
)

var validRAMCapacities = map[int]bool{
	2: true, 3: true, 4: true, 6: true, 8: true, 10: true, 12: true, 16: true,
	18: true, 20: true, 24: true, 32: true, 36: true, 40: true, 48: true,
	64: true, 96: true, 128: true, 192: true, 256: true,
}

var validSlashRAM = map[int]bool{
	2: true, 3: true, 4: true, 6: true, 8: true, 12: true, 16: true, 20: true, 24: true, 32: true, 48: true, 64: true,
}

var validSlashSSD = map[int]bool{
	32: true, 64: true, 120: true, 128: true, 240: true, 250: true, 256: true, 480: true, 500: true, 512: true, 1000: true, 1024: true, 2000: true, 2048: true, 4000: true, 4096: true,
}

var validUnitlessSSDGB = map[int]bool{
	32: true, 64: true, 120: true, 128: true, 160: true, 180: true, 240: true, 250: true, 256: true,
	320: true, 480: true, 500: true, 512: true, 960: true, 1000: true, 1024: true, 2000: true, 2048: true, 4000: true, 4096: true,
}

var validReversedStorage = map[int]bool{
	32: true, 64: true, 128: true, 240: true, 250: true, 256: true, 480: true, 500: true, 512: true, 1000: true, 1024: true, 2000: true, 2048: true,
}

var m2FormFactors = map[int]bool{
	2230: true, 2242: true, 2260: true, 2280: true,
}

// ExtractTechSpecs derives normalized hardware specifications from an ad's
// optional hydrated detail attributes and title/short description.
// Detail attributes take precedence when present and valid; title text fills
// in missing fields and guards against common PIK seller typos.
func ExtractTechSpecs(ad Ad, detail *ListingDetail) *TechSpecs {
	var out TechSpecs

	if detail != nil {
		applyTechDetailAttrs(&out, detail)
	}
	if ad.Title != "" {
		applyTechText(&out, ad.Title)
	}
	if detail != nil {
		if detail.ShortDescription != "" {
			applyTechText(&out, StripHTML(detail.ShortDescription))
		}
		if desc := detail.DescriptionText(); desc != "" {
			applyTechText(&out, desc)
		}
	}

	if out.IsEmpty() {
		return nil
	}
	return &out
}

func applyTechDetailAttrs(out *TechSpecs, d *ListingDetail) {
	attrs := d.TriStateAttributes()
	if len(attrs) == 0 {
		return
	}

	// CPU attributes
	for _, key := range []string{"model-procesora", "procesor", "tip-procesora"} {
		if v, ok := attrs[key]; ok {
			if s := stringFromAny(v); s != nil {
				extractCPU(out, *s)
			}
		}
	}

	// RAM capacity
	for _, key := range []string{"ram", "radna-memorija-ram", "ram-memorija", "memorija-ram"} {
		if out.RAMGB != nil {
			break
		}
		if v, ok := attrs[key]; ok {
			if n := parseRAMAttr(v); n != nil {
				out.RAMGB = n
			}
		}
	}

	// RAM type
	for _, key := range []string{"tip-ram-memorije", "vrsta-rama", "tip-memorije"} {
		if out.RAMType != "" {
			break
		}
		if v, ok := attrs[key]; ok {
			if s := stringFromAny(v); s != nil {
				if m := ramTypeRe.FindStringSubmatch(*s); len(m) >= 2 {
					out.RAMType = strings.ToLower(m[1])
				}
			}
		}
	}

	// SSD / internal storage capacity
	for _, key := range []string{"ssd-kapacitet-gb", "ssd-kapacitet", "ssd", "kapacitet-ssd", "interna-memorija", "memorija", "kapacitet-memorije"} {
		if out.SSDGB != nil {
			break
		}
		if v, ok := attrs[key]; ok {
			if n := parseStorageAttr(v); n != nil {
				out.SSDGB = n
				if out.StorageType == "" && strings.Contains(key, "ssd") {
					out.StorageType = "ssd"
				}
			}
		}
	}

	// Display diagonal
	for _, key := range []string{"display-incha", "velicina-ekrana", "velicina-ekrana-inch", "dijagonala-ekrana", "ekran"} {
		if out.DisplayInch != nil {
			break
		}
		if v, ok := attrs[key]; ok {
			minInch := 10.0
			if key == "velicina-ekrana-inch" {
				minInch = 4.0
			}
			if f := parseDisplayAttrMin(v, minInch); f != nil {
				out.DisplayInch = f
			}
		}
	}

	// Resolution & panel
	for _, key := range []string{"rezolucija", "rezolucija-ekrana"} {
		if v, ok := attrs[key]; ok {
			if s := stringFromAny(v); s != nil {
				extractResolutionAndPanel(out, *s)
			}
		}
	}

	// Touchscreen
	for _, key := range []string{"touchscreen", "ekran-na-dodir", "touch"} {
		if v, ok := attrs[key]; ok && isExplicitTrue(v) {
			out.Touch = true
		}
	}
}

func applyTechText(out *TechSpecs, text string) {
	clean := swapClauseRe.ReplaceAllString(text, " ")
	extractCPU(out, clean)
	extractRAMAndStorage(out, clean)
	extractDisplay(out, clean)
	extractResolutionAndPanel(out, clean)
}

func stripGPUVRAM(text string) string {
	s := text
	for _, re := range gpuVRAMPatterns {
		s = re.ReplaceAllString(s, " ")
	}
	return s
}

func extractCPU(out *TechSpecs, text string) {
	// 1. Intel Core with full model number (e.g. i5-1235U, i7 1165G7, i5-8350U)
	if out.CPUModel == "" {
		if m := intelFullRe.FindStringSubmatch(text); len(m) >= 3 {
			tier := "i" + m[1]
			code := strings.ToUpper(strings.Join(strings.Fields(m[2]), ""))
			out.CPUVendor = "intel"
			out.CPUTier = tier
			out.CPUModel = tier + "-" + code
			if gen, ok := intelGenFromCode(code); ok {
				out.CPUGen = &gen
			}
			return
		}
	}

	// 2. AMD Ryzen (e.g. Ryzen 7 5825U, Ryzen 5 PRO 4650U, Ryzen 5)
	if out.CPUModel == "" {
		if m := amdRyzenRe.FindStringSubmatch(text); len(m) >= 4 {
			tierNum := m[1]
			pro := strings.TrimSpace(m[2])
			code := strings.ToUpper(strings.TrimSpace(m[3]))
			out.CPUVendor = "amd"
			out.CPUTier = "ryzen" + tierNum
			if code != "" {
				if pro != "" {
					out.CPUModel = "Ryzen " + tierNum + " PRO " + code
				} else {
					out.CPUModel = "Ryzen " + tierNum + " " + code
				}
				if gen, ok := amdGenFromCode(code); ok {
					out.CPUGen = &gen
				}
			}
			return
		}
		if m := amdShortRe.FindStringSubmatch(text); len(m) >= 3 {
			tierNum := m[1]
			code := strings.ToUpper(m[2])
			out.CPUVendor = "amd"
			out.CPUTier = "ryzen" + tierNum
			out.CPUModel = "Ryzen " + tierNum + " " + code
			if gen, ok := amdGenFromCode(code); ok {
				out.CPUGen = &gen
			}
			return
		}
	}

	// 3. Apple Silicon (M1/M2/M3/M4 [Pro|Max|Ultra]), guarding against M.2 SSDs
	if out.CPUModel == "" && out.CPUVendor == "" {
		cleaned := m2StorageContextRe.ReplaceAllString(text, " ")
		if m := appleSiliconRe.FindStringSubmatch(cleaned); len(m) >= 3 {
			tier := strings.ToLower(m[1])
			suffix := strings.TrimSpace(m[2])
			out.CPUVendor = "apple"
			out.CPUTier = tier
			if suffix != "" {
				out.CPUModel = strings.ToUpper(tier) + " " + titleWord(suffix)
			} else {
				out.CPUModel = strings.ToUpper(tier)
			}
			if gen, err := strconv.Atoi(tier[1:]); err == nil && gen >= 1 && gen <= 4 {
				out.CPUGen = &gen
			}
			return
		}
	}

	// 4. Intel generation shorthand (e.g. "i5 11gen", "i5 12. gen", "11. gen i5")
	if out.CPUGen == nil {
		if m := intelGenAfterRe.FindStringSubmatch(text); len(m) >= 3 {
			if gen, err := strconv.Atoi(m[2]); err == nil && gen >= 1 && gen <= 15 {
				if out.CPUVendor == "" {
					out.CPUVendor = "intel"
				}
				if out.CPUTier == "" {
					out.CPUTier = "i" + m[1]
				}
				out.CPUGen = &gen
				return
			}
		}
		if m := intelGenBeforeRe.FindStringSubmatch(text); len(m) >= 3 {
			if gen, err := strconv.Atoi(m[1]); err == nil && gen >= 1 && gen <= 15 {
				if out.CPUVendor == "" {
					out.CPUVendor = "intel"
				}
				if out.CPUTier == "" {
					out.CPUTier = "i" + m[2]
				}
				out.CPUGen = &gen
				return
			}
		}
	}

	// 5. Bare Intel tier fallback (e.g. "Core i5")
	if out.CPUVendor == "" && out.CPUTier == "" {
		if m := intelBareRe.FindStringSubmatch(text); len(m) >= 2 {
			out.CPUVendor = "intel"
			out.CPUTier = "i" + m[1]
		}
	}
}

func intelGenFromCode(code string) (int, bool) {
	digits := leadingDigitsRe.FindString(code)
	switch len(digits) {
	case 5:
		gen, err := strconv.Atoi(digits[:2])
		if err == nil && gen >= 10 && gen <= 15 {
			return gen, true
		}
	case 4:
		if digits[0] == '1' {
			gen, err := strconv.Atoi(digits[:2])
			if err == nil && gen >= 10 && gen <= 15 {
				return gen, true
			}
		}
		gen := int(digits[0] - '0')
		if gen >= 2 && gen <= 9 {
			return gen, true
		}
	}
	return 0, false
}

func amdGenFromCode(code string) (int, bool) {
	digits := leadingDigitsRe.FindString(code)
	if len(digits) != 4 {
		return 0, false
	}
	gen := int(digits[0] - '0')
	if gen >= 2 && gen <= 9 {
		return gen, true
	}
	return 0, false
}

func stripCPUModels(text string) string {
	s := intelFullRe.ReplaceAllString(text, " ")
	s = amdRyzenRe.ReplaceAllString(s, " ")
	s = amdShortRe.ReplaceAllString(s, " ")
	return s
}

func extractRAMAndStorage(out *TechSpecs, text string) {
	clean := stripCPUModels(stripGPUVRAM(text))

	// RAM type
	if out.RAMType == "" {
		if m := ramTypeRe.FindStringSubmatch(clean); len(m) >= 2 {
			out.RAMType = strings.ToLower(m[1])
		}
	}

	// Storage interface
	if storageNVMeRe.MatchString(clean) {
		out.StorageType = "nvme"
	} else if out.StorageType == "" && storageSSDRe.MatchString(clean) {
		out.StorageType = "ssd"
	} else if out.StorageType == "" && storageHDDRe.MatchString(clean) {
		out.StorageType = "hdd"
	}

	// Explicit RAM (prefer unambiguous "XGB RAM" and "RAM X[GB]" before unitless "X RAM")
	if out.RAMGB == nil {
		if m := ramAfterWithGBRe.FindStringSubmatch(clean); len(m) >= 2 {
			if n, ok := validRAM(m[1]); ok {
				out.RAMGB = &n
			}
		}
	}
	if out.RAMGB == nil {
		if m := ramBeforeRe.FindStringSubmatch(clean); len(m) >= 2 {
			if n, ok := validRAM(m[1]); ok {
				out.RAMGB = &n
			}
		}
	}
	if out.RAMGB == nil {
		if m := ramAfterNoGBRe.FindStringSubmatch(clean); len(m) >= 2 {
			if n, ok := validRAM(m[1]); ok && validRAMCapacities[n] {
				out.RAMGB = &n
			}
		}
	}

	// Explicit SSD (explicit SSD/NVMe/M.2 keyword first so "128GB SSD+1TB" keeps 128GB)
	if out.SSDGB == nil {
		if m := ssdTBBeforeRe.FindStringSubmatch(clean); len(m) >= 2 {
			if tb, err := strconv.Atoi(m[1]); err == nil && tb >= 1 && tb <= 8 {
				gb := tb * 1000
				out.SSDGB = &gb
			}
		}
	}
	if out.SSDGB == nil {
		for _, m := range ssdTBAfterRe.FindAllStringSubmatch(clean, -1) {
			if len(m) < 3 || m[2] == "" || strings.EqualFold(m[2], "hdd") {
				continue
			}
			if tb, err := strconv.Atoi(m[1]); err == nil && tb >= 1 && tb <= 8 {
				gb := tb * 1000
				out.SSDGB = &gb
				break
			}
		}
	}
	if out.SSDGB == nil {
		for _, m := range ssdGBAfterRe.FindAllStringSubmatch(clean, -1) {
			if len(m) < 3 {
				continue
			}
			n, ok := validStorageGB(m[1])
			if !ok {
				continue
			}
			if strings.TrimSpace(m[2]) == "" && !validUnitlessSSDGB[n] {
				continue
			}
			out.SSDGB = &n
			break
		}
	}
	if out.SSDGB == nil {
		for _, m := range ssdGBBeforeRe.FindAllStringSubmatch(clean, -1) {
			if len(m) < 3 {
				continue
			}
			n, ok := validStorageGB(m[1])
			if !ok {
				continue
			}
			// Skip M.2 physical form factors (e.g. "M.2 2280") when no GB unit is present.
			if strings.TrimSpace(m[2]) == "" && (m2FormFactors[n] || !validUnitlessSSDGB[n]) {
				continue
			}
			out.SSDGB = &n
			break
		}
	}

	// Slash shorthand: "16/512", "16/256GB", "8/512", "8//500", "16/1TB"
	if out.RAMGB == nil || out.SSDGB == nil {
		for _, m := range slashGBRe.FindAllStringSubmatch(clean, -1) {
			if len(m) < 3 {
				continue
			}
			ram, err1 := strconv.Atoi(m[1])
			ssd, err2 := strconv.Atoi(m[2])
			validStorage := validSlashSSD[ssd] || (ssd == 16 && ram < ssd && strings.Contains(strings.ToLower(m[0]), "gb"))
			if err1 == nil && err2 == nil && validSlashRAM[ram] && validStorage {
				if out.RAMGB == nil {
					out.RAMGB = &ram
				}
				if out.SSDGB == nil {
					norm := normalizeStorageGB(ssd)
					out.SSDGB = &norm
				}
				break
			}
		}
	}
	if out.RAMGB == nil || out.SSDGB == nil {
		if m := slashTBRe.FindStringSubmatch(clean); len(m) >= 3 {
			ram, err1 := strconv.Atoi(m[1])
			tb, err2 := strconv.Atoi(m[2])
			if err1 == nil && err2 == nil && validSlashRAM[ram] && tb >= 1 && tb <= 8 {
				if out.RAMGB == nil {
					out.RAMGB = &ram
				}
				if out.SSDGB == nil {
					gb := tb * 1000
					out.SSDGB = &gb
				}
			}
		}
	}
	// Reversed storage/RAM shorthand with explicit GB units (e.g. "32GB/4GB" on Chromebooks, "256GB/8GB").
	if out.RAMGB == nil || out.SSDGB == nil {
		for _, m := range slashReversedGBRe.FindAllStringSubmatch(clean, -1) {
			if len(m) < 3 {
				continue
			}
			storage, err1 := strconv.Atoi(m[1])
			ram, err2 := strconv.Atoi(m[2])
			if err1 == nil && err2 == nil && storage >= ram*4 && validReversedStorage[storage] && validSlashRAM[ram] {
				if out.RAMGB == nil {
					out.RAMGB = &ram
				}
				if out.SSDGB == nil {
					norm := normalizeStorageGB(storage)
					out.SSDGB = &norm
				}
				break
			}
		}
	}

	// Bare TB fallback (e.g. "1TB" without explicit SSD/HDD label)
	if out.SSDGB == nil {
		for _, m := range ssdTBAfterRe.FindAllStringSubmatch(clean, -1) {
			if len(m) < 2 {
				continue
			}
			if len(m) >= 3 && strings.EqualFold(m[2], "hdd") {
				continue
			}
			if tb, err := strconv.Atoi(m[1]); err == nil && tb >= 1 && tb <= 8 {
				gb := tb * 1000
				out.SSDGB = &gb
				break
			}
		}
	}

	// Generic "XGB" fallback after VRAM has been stripped
	if out.RAMGB == nil || out.SSDGB == nil {
		for _, m := range genericGBRe.FindAllStringSubmatch(clean, -1) {
			if len(m) < 2 {
				continue
			}
			v, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			if out.RAMGB == nil && validSlashRAM[v] {
				n := v
				out.RAMGB = &n
				continue
			}
			if out.SSDGB == nil && validSlashSSD[v] && v >= 128 {
				norm := normalizeStorageGB(v)
				out.SSDGB = &norm
			}
		}
	}
}

func extractDisplay(out *TechSpecs, text string) {
	if out.DisplayInch != nil {
		return
	}
	for _, m := range displayInchQuoteDecimalRe.FindAllStringSubmatch(text, -1) {
		if len(m) < 3 {
			continue
		}
		f, err := strconv.ParseFloat(m[1]+"."+m[2], 64)
		if err != nil {
			continue
		}
		if f >= 10.0 && f <= 18.5 {
			v := math.Round(f*10) / 10
			out.DisplayInch = &v
			return
		}
	}
	for _, m := range displayInchRe.FindAllStringSubmatch(text, -1) {
		if len(m) < 2 {
			continue
		}
		f, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil {
			continue
		}
		if f >= 10.0 && f <= 18.5 {
			v := math.Round(f*10) / 10
			out.DisplayInch = &v
			return
		}
	}
}

func extractResolutionAndPanel(out *TechSpecs, text string) {
	if out.Resolution == "" {
		resText := igpuHDRe.ReplaceAllString(text, " ")
		switch {
		case res4KRe.MatchString(resText):
			out.Resolution = "4k"
		case resQHDRe.MatchString(resText):
			out.Resolution = "qhd"
		case resFHDRe.MatchString(resText):
			out.Resolution = "fhd"
		case resHDRe.MatchString(resText):
			out.Resolution = "hd"
		}
	}
	if panelIPSRe.MatchString(text) {
		out.IPS = true
	}
	if panelOLEDRe.MatchString(text) {
		out.OLED = true
	}
	touchText := nonScreenTouchRe.ReplaceAllString(text, " ")
	if panelTouchRe.MatchString(touchText) {
		out.Touch = true
	}
}

func validRAM(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 2 || n > 256 {
		return 0, false
	}
	return n, true
}

func validStorageGB(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 32 || n > 8192 {
		return 0, false
	}
	return normalizeStorageGB(n), true
}

func normalizeStorageGB(n int) int {
	switch n {
	case 1024:
		return 1000
	case 2048:
		return 2000
	case 4096:
		return 4000
	default:
		return n
	}
}

func parseRAMAttr(v any) *int {
	if n := intFromAny(v); n != nil && *n >= 2 && *n <= 256 {
		return n
	}
	if s := stringFromAny(v); s != nil {
		if m := genericGBRe.FindStringSubmatch(*s); len(m) >= 2 {
			if n, ok := validRAM(m[1]); ok {
				return &n
			}
		}
	}
	return nil
}

func parseStorageAttr(v any) *int {
	if n := intFromAny(v); n != nil && *n >= 32 && *n <= 8192 {
		norm := normalizeStorageGB(*n)
		return &norm
	}
	if s := stringFromAny(v); s != nil {
		if m := ssdTBAfterRe.FindStringSubmatch(*s); len(m) >= 2 {
			if tb, err := strconv.Atoi(m[1]); err == nil && tb >= 1 && tb <= 8 {
				gb := tb * 1000
				return &gb
			}
		}
		if m := genericGBRe.FindStringSubmatch(*s); len(m) >= 2 {
			if n, ok := validStorageGB(m[1]); ok {
				return &n
			}
		}
	}
	return nil
}

func parseDisplayAttr(v any) *float64 {
	return parseDisplayAttrMin(v, 10.0)
}

func parseDisplayAttrMin(v any, minInch float64) *float64 {
	if f := floatFromAny(v); f != nil && *f >= minInch && *f <= 18.5 {
		val := math.Round(*f*10) / 10
		return &val
	}
	if s := stringFromAny(v); s != nil {
		cleaned := strings.TrimSpace(strings.TrimRight(*s, `"'”`))
		cleaned = strings.ReplaceAll(cleaned, ",", ".")
		if f, err := strconv.ParseFloat(cleaned, 64); err == nil && f >= minInch && f <= 18.5 {
			val := math.Round(f*10) / 10
			return &val
		}
	}
	return nil
}

func titleWord(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func splitTechFilterValues(s string) []string {
	raw := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '|'
	})
	var out []string
	for _, r := range raw {
		if t := strings.TrimSpace(r); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func normaliseTechToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer(" ", "", "-", "", "_", "").Replace(s)
}

// MatchCPUFilter reports whether tech matches any comma/pipe-separated CPU
// specifier (vendor, tier, or model substring, e.g. "i5", "i7", "ryzen5", "m1", "i5-1235u").
func MatchCPUFilter(tech *TechSpecs, filter string) bool {
	if strings.TrimSpace(filter) == "" {
		return true
	}
	if tech == nil {
		return false
	}
	normModel := normaliseTechToken(tech.CPUModel)
	for _, want := range splitTechFilterValues(filter) {
		nw := normaliseTechToken(want)
		if nw == "" {
			continue
		}
		if nw == tech.CPUVendor || nw == tech.CPUTier {
			return true
		}
		if normModel != "" && strings.Contains(normModel, nw) {
			return true
		}
	}
	return false
}

// MatchMinCPUGen reports whether tech satisfies a minimum CPU generation.
// For Intel Core, minGen compares directly (e.g. 8 -> 8th gen+, 10 -> 10th gen+).
// For AMD Ryzen, minGen >= 1000 compares against series*1000 (e.g. 4000 -> Ryzen 4000+),
// minGen in [7, 99] maps Intel-equivalent generations (8 -> Ryzen 2000+, 9 -> Ryzen 3000+,
// 10 -> Ryzen 4000+, 11 -> Ryzen 5000+), and minGen < 7 compares directly against the Ryzen
// series digit (e.g. 5 -> Ryzen 5000+).
// For Apple Silicon, minGen in [7, 99] maps M1->11, M2->12, M3->13, M4->14; minGen < 7 compares directly.
func MatchMinCPUGen(tech *TechSpecs, minGen int) bool {
	if tech == nil || tech.CPUGen == nil {
		return false
	}
	gen := *tech.CPUGen
	switch tech.CPUVendor {
	case "amd":
		if minGen >= 1000 {
			return gen*1000 >= minGen
		}
		if minGen >= 7 {
			return gen+6 >= minGen
		}
		return gen >= minGen
	case "apple":
		if minGen >= 7 {
			return gen+10 >= minGen
		}
		return gen >= minGen
	default:
		if minGen >= 1000 {
			return false
		}
		return gen >= minGen
	}
}

// MatchRAMType reports whether tech matches any comma/pipe-separated RAM type
// specifier (e.g. "ddr4", "ddr5", "lpddr5").
func MatchRAMType(tech *TechSpecs, filter string) bool {
	if strings.TrimSpace(filter) == "" {
		return true
	}
	if tech == nil || tech.RAMType == "" {
		return false
	}
	for _, want := range splitTechFilterValues(filter) {
		if normaliseTechToken(want) == tech.RAMType {
			return true
		}
	}
	return false
}
