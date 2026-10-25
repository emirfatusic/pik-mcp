# `pik` CLI — features required to stop using the OLX API directly

**Status:** feature request / gap analysis
**Date:** 2026-10-25
**Author:** coding-assistant session (car search, Tuzlanski kanton)
**Scope:** `pik` binary in this folder (`search`, `categories`, `locations`, `cities`, `brands`, `models`, `mcp`, `tui`)

---

## 1. Why this document exists

During a single real task — *find a first car under 5,000 EUR for a 2.00 m driver in Tuzla, city use* — the CLI covered discovery but not evaluation. Every decision-grade fact (year, mileage, fuel, engine, registration, availability, seller, price drop, distance, equipment) had to be pulled from `https://api.olx.ba/listings/{id}` with ad-hoc scripts.

This document lists what the CLI must expose so that the same task is possible with the binary alone.

### 1.1 Evidence from the session

| What I needed | What the CLI gave me | What I had to do instead |
|---|---|---|
| All cars in canton, under budget | `pik search -c 18 --canton 3 --price-to 9780`, 40/page, `page 1/35 — 1376 results` | Looped 35 pages against `/api/search` |
| Year, km, fuel, engine, power | Nothing — output is `NAME STATE PRICE LINK` | ≈440 detail calls to `/api/listings/{id}` (202 candidates + 175 model-specific + spot checks) |
| Filter petrol only | `--attr "Gorivo:Benzin"` returned 1,205 results (with a 2,500+ KM floor added), but no fuel column exists to verify what the filter matched | Fetched details and filtered locally |
| Exclude sold/reserved | Nothing — search rows do not print `available`/`status` | Checked `available` per listing |
| Price history (`7,999 → 5,500`) | Only the current price | Read `regular_price` / `listing_discount_price` from detail JSON |
| City and distance | `city_id` is not even in the table | Hard-coded city IDs → names → distances |
| Brand/model IDs for scripting | Human-formatted `[1588] Golf Plus` text | Parsed with regex |
| Equipment (ABS, ESP, climate) | Nothing | Detail attributes — where `false` means *"not specified"*, not *"absent"* |
| Duplicate ads (same car, two ads) | Both listed as separate results | Eyeballed title/km/city/description |
| Images | Not shown | Built image URLs from the API |
| Bulk fetch | One page at a time | Parallel fetch → **HTTP 429 on 1,316 of 1,376**; ~75 s cooldown; re-ran at 1 req/s |

Observations that matter for the design:

- The search payload already contains `id`, `city_id`, `available`, `status`, `date`, `image`, `images`, `price`, `state`, `listing_type` — the CLI simply does not print them.
- Two ads for the same Roomster (`79637486`, `80246546`) and for the same Altea XL (`72114308`, `78213647`) are live simultaneously; both were returned without any hint.
- The API rate-limits aggressively. 20 concurrent workers produced 60 successes and 1,316 `429 Too Many Requests`. The CLI has no retry/backoff/pacing, so any user script must invent it.
- MCP (verified with `initialize` + `tools/list`) exposes **6 tools**: `list_categories`, `list_locations`, `list_cities`, `list_brands`, `list_models`, `search_listings`. `search_listings` returns one page of ad cards (title, price, state, date, images, link) — **no attributes, no `available`, no bulk, no detail**.

---

## 2. Design principles

1. **One command, decision-grade output.** A search row must contain everything needed to decide whether to open the ad: id, year, km, fuel, engine, power, transmission, price, city (+distance), availability, registration, seller type, photo count.
2. **Machine-first.** Every command supports `--json` with a versioned, stable schema; tables are a rendering of that schema, not a separate code path.
3. **Safe defaults.** Hide `available=false` in search; flag duplicates; show `null` vs `false` honestly; never silently truncate data that affects a purchase decision.
4. **Polite by default.** Built-in pacing, `429` backoff, `Retry-After`, and a cache so repeated analysis does not re-hit the API.
5. **Composable.** `--fields`, `--out`, `--ids-file`, stdin/stdout so the CLI replaces both `curl` and `jq` in this workflow.

---

## 3. P0 — required

### 3.1 `pik show <id>` — listing detail

The single biggest gap. New subcommand (alias `listing`, `get`).

```bash
pik show 79717665
pik show 79717665 --json
pik show --ids-file ids.txt --json --out details.ndjson
pik show 79717665 --no-images
```

Human output sections:

```
Citroën C3 Picasso 1.4 70 kW · 2012 · 105,000 km
6,999 KM (€3,578) · Zenica (Zeničko-dobojski) · 140 km from Tuzla

Vehicle      fuel benzin · 1.4 · 70 kW (95 hp) · manual · 5 doors · monovolumen
Papers       registered to 03/2027 · customs cleared: n/a · plates: —
Equipment     AC —  tempomat ✓  ABS —  ESP —  (— = seller did not declare)
Price        6,999 KM · no discount history
Seller       private · mokeze93 · member since … · response …
Description  Drugi vlasnik. Kupljeno od prvog sa 54.000 km…
Images       16 · [open first]
```

Must include: all attributes with **tri-state** values; `regular_price` / discount; `created_at` / `updated_at`; `views`; city with `lat`/`lon` and `canton_id`; seller `type` (`shop`/`user`) and username; images; `available`; `status`; `listing_type`; description (HTML stripped, line breaks preserved); `brand` / `model` IDs and names.

### 3.2 `--json` on every command

`search`, `show`, `categories`, `locations`, `cities`, `brands`, `models`, `attributes` (new), `watch` (new).

- One JSON document per command; `--jsonl`/`--ndjson` for streams.
- Stable keys, stable types, `schema_version`.
- No ANSI, no truncation, no locale number formatting (`6999`, not `6.999 KM`).
- `--fields id,title,price,year,km,city --json` projection.
- Document the schema (see §7) and treat changes as versioned.

This alone removes the regex-parsing of taxonomy output and the need to parse URLs for IDs.

### 3.3 Search rows must carry the decision fields

Default table columns (order configurable):

`ID · TITLE · YEAR · KM · FUEL · CC · KW · PRICE · CITY · DIST · REG · AVAIL · SELLER · DATE`

- `--wide` / `--no-truncate` (today titles are cut mid-word, e.g. `… Registrovan 04…`).
- `--no-link` for narrow terminals; `--url` prints only links.
- `--fields` for custom tables and JSON.
- If a field is unavailable without a detail call, print `?` and say so in `--help`, or hydrate on demand (`--details`, §4.1).

### 3.4 Availability is a first-class field

```bash
pik search ... --available          # only available=true (default)
pik search ... --include-sold      # include available=false, flagged "SOLD/RESERVED"
pik search ... --only-sold         # QC/debug
```

- Never return sold cars silently. In this session, `available=false` listings were still returned by `search`.
- Print `available` and `status` in the default table when `--include-sold` is used.
- Same rule for MCP: `available_only` default true.

### 3.5 Attribute discovery and validated filters

New command:

```bash
pik attributes 18
pik attributes 18 --json
```

Output a descriptor list:

```json
[
  {"code":"godiste","name":"Godište","type":"number","min":1950,"max":2026,"filterable":true},
  {"code":"gorivo","name":"Gorivo","type":"enum","values":["Benzin","Dizel","Plin","Hibrid","Elektro"],"filterable":true},
  {"code":"kilometraza","name":"Kilometraža","type":"number","unit":"km","filterable":true},
  {"code":"kubikaza","name":"Kubikaža","type":"number","unit":"l","filterable":true},
  {"code":"snaga","name":"Snaga motora (KW)","type":"number","unit":"kW","filterable":true},
  {"code":"registrovan","name":"Registrovan","type":"bool","filterable":false}
]
```

Filter grammar must be explicit, tolerant of case/Bosnian diacritics, and **echoed back**:

```bash
pik search -c 18 --canton 3 --attr gorivo:benzin --attr godiste:2008-2013 --attr kilometraza:0-250000
# stderr: filters: gorivo=benzin (enum) godiste=2008..2013 kilometraza=0..250000 (server: gorivo,godiste)
```

Requirements:

- Unknown code or value → hard error listing valid codes/values (never silently ignore).
- Mark each applied filter as `server` or `client`; when the API cannot filter it, fall back to client-side filtering over the fetched pages and say so.
- `--explain` / `--print-query` prints the exact resolved HTTP request. During this session the working parameter names (`canton`, `models` plural, not `canton_id`/`model_id`) had to be reverse-engineered from the binary.
- Accept both `--attr "Gorivo:Benzin"` (legacy) and `--attr gorivo:benzin`; normalize.
- Descriptors must expose the API's real `attr_code` alongside the display name; the codes in the example above are indicative (the underlying site uses values such as `kilometra-a`), so discovery — not hard-coding — is the point.

### 3.6 All pages + export

```bash
pik search -c 18 --canton 3 --price-to 9780 --all --out tuzla.jsonl
pik search ... --all --max-pages 10
pik search ... --out cars.csv --format csv
```

- `--all` streams pages until exhausted, with progress on stderr (never stdout).
- `--limit N` and `--max-pages N` bounds.
- `--out FILE` with format inferred from extension (`.json`, `.jsonl`, `.csv`, `.tsv`) or `--format`.
- Export must be byte-identical to `--json`/`--jsonl` (single schema).
- Print machine-readable pagination metadata (`total`, `pages`, `fetched`) on demand (`--stats`).

---

## 4. P1 — strongly recommended

### 4.1 Bulk hydration

```bash
pik search -c 18 --canton 3 --all --details --json --out cars.jsonl
pik show --ids-file ids.txt --json --out details.jsonl --resume
```

- Fetch detail for every search row and merge under the same item, keeping `search` and `detail` sub-objects to avoid key collisions.
- Concurrency and rate: `--concurrency 2 --rps 1` defaults; hard cap 4.
- Resumable: `--resume` skips IDs already present in `--out`.
- Never lose partial results: append JSONL per item.

### 4.2 Rate limiting, backoff, cache

- On `429`: exponential backoff with jitter, honour `Retry-After`, retry up to N times, then fail the item (not the whole run).
- Default ~2 req/s, concurrency 2. The observed safe floor was ~1 req/s after a burst penalty; ~75 s cooldown.
- `--cache DIR --cache-ttl 15m` for search pages and details; `--no-cache`; `--offline` to work only from cache.
- Log retries to stderr with the reason; `-v` shows status codes.

### 4.3 Names instead of IDs, and geography

```bash
pik search --canton "Tuzlanski kanton" --city Tuzla
pik search --canton all
pik search --cantons 3,4,9 --near "Tuzla" --radius 100
```

- Resolve canton/city/brand/model by name or slug (fuzzy, diacritic-insensitive); keep numeric flags working.
- `--near <city|lat,lon>` + `--radius KM` filters by great-circle distance and adds `distance_km` to rows.
- Include `lat`/`lon`/`canton_id` in JSON for cities and listings.
- `--sort-by distance` when `--near` is set.

This removes the hard-coded city-ID table and manual distance math used in this session.

### 4.4 Sorting and ranges that matter

- `--sort-by year|km|price|created|renewed|distance` + `--sort-order`.
- `--min-year`, `--max-year`, `--max-km`, `--min-km`, `--min-power`, `--max-power`, `--fuel benzin|dizel|plin|...`, `--transmission manual|automatic`.
- `--newer-than 7d` / `--updated-since 2026-10-01` for monitoring.
- Client-side fallback + `--explain` label when the server ignores a filter.

### 4.5 Duplicate detection

```bash
pik search ... --dedupe            # default: group
pik search ... --dedupe=off
```

- Heuristic: same `brand+model+year+km` or same `seller+title+price+image-set` → mark `duplicate_of`.
- Keep the cheapest/most complete ad; optionally `--show-duplicates`.
- Concrete case: `79637486` vs `80246546` (same Roomster, 6,800 vs 8,000) and `72114308` vs `78213647` (same Altea XL) must collapse.

### 4.6 Facets and counts

```bash
pik search -c 18 --canton 3 --price-to 9780 --facets brand,fuel,year --count
```

- Print counts per bucket; use API `aggregations` where present, otherwise aggregate client-side.
- `--count` prints only the total (no table), suitable for scripts.

### 4.7 Price history and currency

- Columns/JSON: `regular_price`, `has_discount`, `listing_discount_price`, `listing_discount_ends_at`.
- `--show-discounts` adds `old → new (−N%)` and age of ad.
- `--currency EUR|KM` (fixed 1 EUR = 1.95583 KM) with `--budget-eur 5000` sugar; never mix units silently — always label.

### 4.8 Honest tri-state attributes

The API returns `false` for undeclared booleans (a 2012 C3 Picasso listing reported `ABS=false`, `Airbag=false`). That is **not** “absent”; it is “not specified”.

- JSON: `true | false | null`.
- Table: `✓ / ✗ / —` with a legend, and `--equipment-specified` to hide `null`.
- `--require abs,esp,ac` filters only on explicit `true`.

### 4.9 Seller, photos, description filters

- `--seller-type shop|private`; show `username` and member age / medals summary.
- `--min-photos N`, `--has-description`.
- `--desc-contains "servisna"` / `--desc-excludes "neispravan"` (case/diacritic-insensitive).
- `--exclude-title "bez zamjena"` etc. Negative filters are essential: this market is full of “neispravan”, “pokvaren”, “bez papira”.

---

## 5. P2 — nice to have

### 5.1 Watch / saved searches

```bash
pik watch add tuzla-cars --search "-c 18 --canton 3 --price-to 9780 --fuel benzin"
pik watch run tuzla-cars --json          # new items since last run
pik watch list
```

- Store query + last-seen IDs; emit only new/price-changed/removed items.
- `--notify` hook (stdout line per event) so shell/cron can act.

### 5.2 MCP parity

Add to the existing 6 tools:

- `get_listing(id)` — same fields as `pik show --json`.
- `list_attributes(category_id)` — descriptor list (§3.5).
- `search_listings`: add `available_only` (default true), `include_attributes` (year/fuel/km/power in ad cards), `all_pages` (bounded), `dedupe`, `sort_by=year|km`, and the same attr filter grammar.
- `watch_diff` (optional).

Keep MCP schemas identical to the CLI JSON schema; one source of truth.

### 5.3 Explain / debug

```bash
pik search ... --explain
# GET https://api.olx.ba/api/search?category_id=18&canton=3&price_to=9780&per_page=40&page=1
# filters: gorivo=benzin (server)
# rate: 2 rps, cache: hit
```

Also `-v/--verbose` and `--timeout`.

### 5.4 Output ergonomics

- `--no-color`, `NO_COLOR`, stable column widths, `--wide`.
- `--open` (open selected ad in browser), `--copy-link`.
- `--sort` stability and `--limit` applied after sorting/filtering.
- CSV with RFC 4180 quoting and a header row.

---

## 6. Proposed command surface (summary)

```text
pik search [keyword] [flags]
  --json|--jsonl                 machine output (stable schema)
  --fields LIST                  projection
  --all | --max-pages N | --limit N
  --details                      hydrate each row with listing detail
  --out FILE [--format json|csv|tsv|jsonl]
  --available | --include-sold
  --attr CODE:VALUE[,...]        validated, echoed; --explain shows server/client
  --fuel, --transmission, --min-year, --max-year, --max-km
  --canton NAME|ID|all, --city NAME|ID
  --near CITY|lat,lon --radius KM
  --sort-by year|km|price|created|distance [--sort-order asc|desc]
  --dedupe[=off]
  --facets brand,fuel,year --count
  --currency KM|EUR --budget-eur N
  --cache DIR --cache-ttl 15m --no-cache --offline
  --concurrency 2 --rps 1
  --explain -v

pik show <id> [--json] [--ids-file FILE] [--resume] [--out FILE]
pik attributes <category_id> [--json]
pik watch add|run|list|rm ...
```

---

## 7. JSON schema (v1, sketch)

### 7.1 Search item

```json
{
  "schema_version": 1,
  "id": 79717665,
  "url": "https://olx.ba/artikal/79717665",
  "title": "Citroen C3 Picasso, 2012 god., 105.000 km, drugi vlasnik",
  "price": {"amount": 6999, "currency": "KM", "amount_eur": 3578.5,
            "regular": null, "discounted": null, "discount_ends_at": null},
  "year": 2012,
  "km": 105000,
  "fuel": "benzin",
  "engine_cc": 1400,
  "power_kw": 70,
  "transmission": "manual",
  "body": "monovolumen",
  "doors": "4/5",
  "registered_until": "2027-03",
  "customs_cleared": null,
  "city": {"id": 79, "name": "Zenica", "canton_id": 4, "lat": 44.203, "lon": 17.907},
  "distance_km": 140,
  "available": true,
  "status": "active",
  "listing_type": "sell",
  "seller": {"type": "private", "username": "mokeze93"},
  "images": ["https://…"],
  "created_at": "2026-09-10T…",
  "updated_at": "2026-10-21T…",
  "duplicate_of": null,
  "detail": null
}
```

### 7.2 Detail (merged into `detail`, or standalone from `show`)

```json
{
  "schema_version": 1,
  "id": 79717665,
  "description": "…",
  "views": 883,
  "attributes": {"godiste": 2012, "gorivo": "Benzin", "kilometraza": 105000,
                 "kubikaza": 1.4, "snaga_kw": 70, "registrovan": true,
                 "abs": null, "airbag": null, "klima": null},
  "price_history": {"regular": null, "discounted": null, "ends_at": null},
  "seller": {"type": "private", "username": "mokeze93", "medals": []},
  "city": {"id": 79, "name": "Zenica", "canton_id": 4, "lat": 44.203, "lon": 17.907},
  "images": ["https://…"],
  "created_at": "…", "updated_at": "…",
  "available": true, "status": "active"
}
```

### 7.3 Attribute descriptor

See §3.5.

---

## 8. Acceptance criteria (drawn from the real task)

| # | Given | Then |
|---|---|---|
| AC1 | `pik search -c 18 --canton 3 --price-to 9780 --attr fuel:benzin --details --json` | One command returns rows with year/km/fuel/cc/kW/city/reg/available/distance; the result count matches the same query without `--details`; filtering is verifiable from the fuel column; no manual API calls |
| AC2 | `pik show --ids-file` with 1,376 IDs | Completes with zero unhandled `429`s (backoff works); `--resume` continues after interruption |
| AC3 | `--attr gorivo:benzin` | Count is verifiable from output (fuel column present) and the filter is echoed; unknown value exits non-zero and lists valid values |
| AC4 | A search page that contains `available=false` items | Default output excludes them; `--include-sold` includes them with a `SOLD` flag |
| AC5 | Search results contain `79637486` and `80246546` | `--dedupe` groups them, marks the cheaper/more complete as canonical, `--show-duplicates` reveals the pair |
| AC6 | Listing `71455066` reports `ABS=false`, `Airbag=false` | JSON emits `null`, table prints `—`; `--require abs` does not match it |
| AC7 | `pik brands 18 --json` / `pik models 18 89 --json` | IDs and names are machine-readable; no regex parsing |
| AC8 | `--near Tuzla --radius 80` | Rows are filtered to cities within 80 km and carry `distance_km`, sortable |
| AC9 | `--budget-eur 5000` | Converts at 1.95583, applies 9,779 KM, and labels currency in output |
| AC10 | `--explain` | Prints the exact resolved URL/params and marks each filter server/client |
| AC11 | Same query against MCP `search_listings` | Returns attributes and `available` without a second call; schema matches the CLI |

---

## 9. Priority matrix

| Priority | Item | Why | Size |
|---|---|---|---|
| P0 | `show` / detail command | Blocks evaluation entirely | M |
| P0 | `--json` everywhere | Blocks scripting and MCP parity | S–M |
| P0 | Decision columns in search output | Removes most detail fetches | S |
| P0 | `--available` / sold handling | Prevents wasted trips | S |
| P0 | Attribute discovery + validated `--attr` | Filtering is unverifiable today | M |
| P0 | `--all` + `--out` | No more page loops | S |
| P1 | `--details` bulk hydration + resume | One command → full dataset | M |
| P1 | Rate limit/backoff/cache | Observed 429 storm | M |
| P1 | Name resolution + `--near/--radius` | Removes manual ID/distance work | M |
| P1 | Year/km/power filters + sorting | Core buying criteria | S |
| P1 | Dedupe | Duplicate ads are common | S–M |
| P1 | Tri-state attributes | Current `false` is misleading | S |
| P1 | Price history + EUR | Budgets are stated in EUR | S |
| P2 | Facets/counts | Analysis | S |
| P2 | Watch/diff | Monitoring | M |
| P2 | MCP detail/attributes | Agent parity | M |
| P2 | `--explain`, seller/photo/description filters | Debug + precision | S |

---

## 10. Non-goals

- Posting, editing, or messaging on OLX.
- Bypassing rate limits or authentication.
- Price prediction / valuation models.
- Scraping beyond the public API used by the binary.
- GUI/TUI redesign (the TUI is out of scope for this request).

---

## Appendix A — API surface observed (for implementers)

- Search: `GET https://olx.ba/api/search`
  - verified params: `category_id`, `models` (CSV of model IDs), `canton`, `price_from`, `price_to`, `per_page` (max 100), `page`
  - **not** `model_id` / `canton_id` (both ignored by the API; MCP maps its `model_id`/`canton_id` arguments to the working names)
  - response: `data[]`, `meta{total,last_page,current_page,per_page}`, `aggregations`
  - item fields already present: `id`, `title`, `price`, `display_price`, `original_price`, `discounted_price_float`, `city_id`, `brand_id`, `state`, `available`, `status`, `listing_type`, `date`, `image`, `images`
- Detail: `GET https://olx.ba/api/listings/{id}`
  - returns `attributes[{name,value,attr_code}]`, `additional.description`, `cities[{name,lat,lon,canton_id}]`, `user{type,username,medals}`, `price`, `regular_price`, `listing_discount_price`, `listing_discount_ends_at`, `views`, `status`, `available`, `images`, `created_at`, `date`
  - equipment booleans are `false` when unspecified (tri-state required)
- Rate limit: `429 Too Many Requests` after a 20-concurrent burst (60 successes, 1,316 failures); recovered after ~75 s; 1 req/s sequential was stable.
