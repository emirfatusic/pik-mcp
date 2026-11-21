# 03 — Derived Tech & Electronics Parsing

**Priority:** P1 — Buyer Analytics & Comparison  
**Status:** Proposed  
**Primary Surfaces:** Core (`internal/core/domain`, `internal/core/service`), CLI (`pik search`, `pik deals`), MCP (`search_listings`, `find_deals`)

---

## 1. Problem Statement & Motivation

`pik-mcp` already derives rich, normalized fields for **vehicles** (`Year`, `KM`, `Fuel`, `PowerKW`, `Transmission` in `internal/core/domain/ad.go`) and **real estate** (`AreaM2`, `PricePerM2`, `AreaMismatch` in `internal/core/domain/realestate.go`).

In **Computers & Electronics** categories — especially **Laptops (`39`)**, Desktop PCs, and Mobile Phones — OLX.ba sellers frequently:
- leave structured attributes (`ram`, `ssd-kapacitet-gb`, `model-procesora`, `rezolucija`) completely blank, or
- enter incorrect attributes (e.g., putting `broj-fizickih-jezgri: 12` for an i5-1235U or `hdd-hard-disk-gb: 256` for an NVMe SSD), while writing the true specs in the title (`i5-1135G7 / 16GB DDR4 / 512GB NVMe / 14" FHD IPS`).

Because of this, server-side `--attr ram:"16 GB"` or `--attr ssd-kapacitet-gb>=512` silently drops a large share of relevant listings. Adding a deterministic **derived tech spec extractor** solves this cleanly at card-level without requiring expensive `--details` hydration of 1,000+ ads.

---

## 2. Scope & Non-Goals

### In Scope
- Category detection helper `IsTechCategory(categoryID int)` covering Laptops (`39`), Desktop PCs, Components, Tablets, and Phones (starting with Laptops `39` as the primary target).
- Pure-Go regex/token parser `ExtractTechSpecs(ad Ad, detail *ListingDetail) *TechSpecs` extracting:
  - **CPU:** vendor (`intel`, `amd`, `apple`), tier (`i3`, `i5`, `i7`, `i9`, `ryzen 3/5/7/9`, `m1/m2/m3/m4`), model (`i5-1235U`, `Ryzen 7 5825U`), and generation (`8`..`14` for Intel Core, `3000`..`8000` for Ryzen).
  - **RAM:** capacity in GB (`8`, `16`, `24`, `32`, `64`) and memory type (`DDR3`, `DDR4`, `DDR5`, `LPDDR4X`, `LPDDR5`) when mentioned.
  - **Storage:** SSD capacity in GB (`128`, `256`, `512`, `1000`, `2000`) and interface (`NVMe`, `SSD`, `HDD`).
  - **Display:** diagonal in inches (`13.3`, `14`, `15.6`, `17.3`) and resolution tier (`HD`, `FHD`, `QHD`, `4K`) + panel/touch flags (`IPS`, `OLED`, `Touch`).
- New client-side filter flags on `pik search` and `pik deals`:
  - `--min-ram`, `--max-ram` (GB)
  - `--min-ssd` (GB)
  - `--cpu` (e.g. `i5`, `i7`, `ryzen5`, `ryzen7`, `m1`)
  - `--min-cpu-gen` (e.g. `10` for Intel >= 10th gen or Ryzen >= 4000)
  - `--ram-type` (`ddr4`, `ddr5`)
- Optional `tech` block on `SearchItem` in schema v1 JSON (omitted when nil / non-tech categories, fully backward-compatible).

### Non-Goals
- Maintaining a hardcoded global database of every laptop motherboard's RAM-slot count inside the binary (that changes constantly and is better handled by an external spec lookup or AI agent via MCP).
- Replacing OLX's validated `--attr` server filters (both coexist; derived filters complement `--attr` when sellers omit attributes).

---

## 3. Architecture & Parsing Design

### 3.1 Domain Struct (`internal/core/domain/tech.go`)

```go
package domain

type TechSpecs struct {
	CPUVendor   string   `json:"cpu_vendor,omitempty"`   // "intel" | "amd" | "apple"
	CPUTier     string   `json:"cpu_tier,omitempty"`     // "i3" | "i5" | "i7" | "i9" | "ryzen3" | "ryzen5" | "ryzen7" | "ryzen9" | "m1" | ...
	CPUModel    string   `json:"cpu_model,omitempty"`    // e.g. "i5-1235U", "5825U"
	CPUGen      *int     `json:"cpu_gen,omitempty"`      // Intel 1..14; AMD series 2..8 (e.g. 5 for 5825U)
	RAMGB       *int     `json:"ram_gb,omitempty"`       // e.g. 16
	RAMType     string   `json:"ram_type,omitempty"`     // "ddr3" | "ddr4" | "ddr5" | "lpddr4x" | "lpddr5"
	SSDGB       *int     `json:"ssd_gb,omitempty"`       // e.g. 512 (1TB -> 1000 or 1024 normalized to 1000)
	DisplayInch *float64 `json:"display_inch,omitempty"` // e.g. 14, 15.6
	Resolution  string   `json:"resolution,omitempty"`   // "hd" | "fhd" | "qhd" | "4k"
	IPS         bool     `json:"ips,omitempty"`
	Touch       bool     `json:"touch,omitempty"`
}
```

Add `Tech *TechSpecs` (with `json:"-"` on `Ad`, `json:"tech,omitempty"` on `SearchItem`) mirroring `AreaM2` / `PricePerM2`.

### 3.2 Extraction Precedence & Disambiguation Rules

Following the same principle as `ExtractAreaM2` in `internal/core/domain/realestate.go`:
1. **Detail attributes first** (when hydrated), **fallback to title** (and `ShortDescription`), with sanity checks to catch common OLX seller typos.
2. **Disambiguating RAM vs Storage vs VRAM:**
   - Explicit labels win: `16GB RAM`, `RAM 16GB`, `16GB DDR4` → RAM; `512GB SSD`, `256 NVMe`, `1TB M.2` → SSD; `GTX 1650 4GB`, `P620 4GB`, `MX150 2GB` → VRAM (excluded from RAM!).
   - Slash shorthand (`16/512`, `16/256GB`, `8/512`): first number in `{4,6,8,12,16,20,24,32,48,64}` = RAM GB; second number in `{128,240,250,256,480,500,512,1000,1024,2000}` = SSD GB.
   - Guard against model numbers: `3510`, `5420`, `840 G8`, `255 G10` must never be parsed as storage or CPU gen.
3. **Intel & AMD CPU patterns:**
   - Intel: `(?i)\bi([3579])[-\s]?(\d{4,5}[a-z]{0,2}\d?)\b` → extracts tier + model + generation (first 1–2 digits: `8350U` → gen `8`, `1135G7` → gen `11`, `1235U` → gen `12`). Also handles Bosnian shorthand `i5 11gen`, `i5 12. gen`.
   - AMD: `(?i)\bryzen\s*([3579])(?:\s*pro)?[-\s]?(\d{4}[a-z]{0,2})?\b` → extracts tier + model + series (`5825U` → series `5`, `7530U` → series `7`).
   - Apple Silicon: `(?i)\b(m[1-4])(?:\s*(pro|max|ultra))?\b`.

---

## 4. Surface Specifications

### 4.1 CLI (`internal/adapter/in/cli/search.go`, `deals.go`)

```bash
# Find 11th+ gen Intel or Ryzen laptops with >=16GB DDR4 and >=512GB SSD under 600 KM
pik search -c 39 --price-to 600 --min-ram 16 --min-ssd 512 --ram-type ddr4 --min-cpu-gen 11 --exclude-noise

# Project derived tech fields directly
pik search -c 39 --price-to 600 --fields id,price,tech.cpu_model,tech.ram_gb,tech.ssd_gb,city,title
```

- Decision columns in human table mode: when category is `39` (Laptops), automatically show `CPU`, `RAM`, `SSD` columns instead of vehicle columns (`YEAR`, `KM`, `FUEL`).
- Add matching fields to `domain.WatchQuery` so saved watches can persist `--min-ram`, `--min-ssd`, `--cpu`, `--ram-type`.

### 4.2 MCP (`internal/adapter/in/mcp/server.go`)

Add optional inputs to `searchArgs` and `dealsArgs`:
- `min_ram_gb`, `max_ram_gb`, `min_ssd_gb`, `cpu`, `min_cpu_gen`, `ram_type`.

---

## 5. Edge Cases & Accuracy Risks

- **False positives on VRAM:** `"Quadro P620 4GB"` or `"MX150 2GB"` must not overwrite RAM when RAM is missing; strip GPU + VRAM tokens before generic GB matching.
- **Ambiguous bare numbers:** `"Lenovo L14 16 256"` vs `"HP 15.6"`: require either slash notation (`16/256`), `GB` suffix, or keyword (`RAM`/`SSD`/`NVMe`) so screen size (`15.6`) or model numbers (`14`, `15`, `250`) are never misclassified.
- **Seller typos:** Example seen in live OLX data: `"15GB RAM"` (typo for 16GB) or `"115.6\""` (typo for 15.6"). Constrain `DisplayInch` to `[10.0, 18.5]` and `RAMGB` to `[2, 256]`.

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/core/domain/tech.go` | Implement `TechSpecs`, `IsTechCategory`, `ExtractTechSpecs`. |
| 2 | `internal/core/domain/ad.go`, `schema.go` | Add `Tech *TechSpecs` to `Ad` and `SearchItem`; populate in `Enrich`. |
| 3 | `internal/core/domain/filter.go`, `service/filters.go` | Add `MinRAMGB`, `MaxRAMGB`, `MinSSDGB`, `CPU`, `MinCPUGen`, `RAMType` filters. |
| 4 | `internal/adapter/in/cli/search.go`, `deals.go`, `format.go` | Expose CLI flags and laptop-aware table columns. |
| 5 | `internal/adapter/in/mcp/server.go` | Expose matching parameters in `search_listings` and `find_deals`. |

---

## 7. Testing & Verification

- Comprehensive table-driven unit test suite (`internal/core/domain/tech_test.go`) seeded with **50+ real OLX.ba laptop titles** (including Bosnian formatting, slash notation, VRAM traps, typos, Ryzen PRO, Apple M-series, ThinkPad/Latitude/EliteBook model numbers).
- Regression tests ensuring vehicle and real-estate enrichment and table formatting remain untouched.
