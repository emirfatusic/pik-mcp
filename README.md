# pik-mcp

Search OLX.ba listings from a Bubble Tea TUI, a plain CLI, or an MCP server
for AI agents.

## CLI

The plain subcommands are the scripting surface; `pik <keyword>` is shorthand
for `pik search <keyword>`. Every command accepts `--json`; machine output is
schema v1, uses stable field names, and never contains locale-formatted
numbers. Human diagnostics, filter reports and progress go to stderr, so
stdout stays clean.

```bash
# Canton, budget, fuel: decision columns in one table.
pik search -c 18 --canton 3 --price-to 9780 --fuel benzin

# Validated attribute filters (discover the real codes first).
pik attributes 18
pik search -c 18 --attr gorivo:benzin --attr godiste:2008-2013
pik search -c 39 --attr "display-incha:14,14.1" --attr "ssd-kapacitet-gb>=256"

# OR keywords (pipe, uppercase OR, or repeatable --or).
pik search "1235U | 5650U" -c 39 --fields id,title,price,attributes.ram

# Find and rank listings similar to a reference listing ID or URL.
pik similar https://olx.ba/artikal/79571154 --limit 20

# Full dataset: all pages, detail hydration, resumable JSONL export.
pik search -c 18 --canton 3 --all --details --out cars.jsonl

# Detail by ID, OLX.ba URL, stdin or an ids file; --resume skips rows already in --out.
pik show 80511083
pik show https://olx.ba/artikal/79571154
cat ids.txt | olx show --ids-file - --jsonl --out details.jsonl --resume

# Names instead of IDs, distance, sorting.
pik search --canton "Tuzlanski kanton" --city Tuzla --near Tuzla --radius 80 --sort-by distance

# Duplicates, facets, counts and prices.
pik search -c 18 --canton 3 --price-to 9780 --facets brand,fuel,year --count
pik search -c 18 --canton 3 --budget-eur 5000 --currency EUR --show-discounts
pik search -c 18 --canton 3 --dedupe=off --show-duplicates

# Explain exactly what was sent and which filters ran server/client.
pik search -c 18 --canton 3 --price-to 9780 --explain

# Real estate: unit pricing (KM/m²), strict city check, explicit price only, cross-seller dedupe.
pik search -c 23 --city Tuzla --has-price --strict-city --exclude-noise --dedupe-cross-seller --sort-by price_per_m2 --fields id,price,area_m2,price_per_m2,title
pik deals -c 23 --city Tuzla --strict-city --attr kvadrata>=55 --per-unit m2 --min-discount 20

# Saved searches: new, price-changed and removed listings.
pik watch add tuzla-cars --search "-c 18 --canton 3 --price-to 9780 --fuel benzin"
pik watch run tuzla-cars --json
pik watch run tuzla-cars --notify
pik watch list
```

Search defaults to available listings; `--include-sold` includes sold and
reserved rows with a SOLD flag, and `--only-sold` keeps only those. Attribute
codes and values are validated: an unknown code or value exits non-zero and
lists the accepted options instead of being ignored. Derived filters include
`--min-year/--max-year`, `--min-km/--max-km`, `--min-power/--max-power`,
`--fuel`, `--transmission`, `--seller-type`, `--min-photos`,
`--desc-contains/--desc-excludes`, `--exclude-title`, `--require`, `--has-price`,
`--strict-city`, and `--dedupe-cross-seller`. Real-estate searches treat active
listings where OLX sets `available: false` and `status: "active"` as active, and
derive `area_m2` and `price_per_m2` for filtering, sorting (`--sort-by price_per_m2`),
and `pik deals --per-unit m2` benchmarking.

HTTP access is paced (2 req/s, concurrency 2, hard cap 4), retries 429 with
backoff and `Retry-After`, and caches responses for 15 minutes. Use
`--no-cache`, `--offline`, `--cache DIR`, `--cache-ttl 1h`, `--rps`,
`--concurrency`, `--timeout` and `-v` to tune or inspect it.

`--out` infers JSON, JSONL, CSV or TSV from the extension; `--format`
overrides it. `--fields id,title,price.amount` projects both human and JSON
output. `--open` opens the first result and `--copy-link` copies its URL.

## TUI

`pik` with no arguments (or `pik tui`) opens the interactive TUI.

```
olx
```

Two tabs, switched with `tab` / `shift+tab`:

- **Search** — filter form (keyword, price range, category/brand/model,
  canton/city, condition, listing type, sort) with live picker lists
  (`/` to filter, `enter` to pick), an interactive category-attribute editor
  with enum values, boolean equipment and numeric ranges, a scrollable results
  list, and a scrollable hydrated detail view with price, vehicle facts,
  papers, seller, description, equipment and every attribute group (`enter`
  opens, `esc` goes back, `r` retries a failed load). `ctrl+s` searches from
  anywhere in the form; `o` opens an ad in the browser. `?` shows all
  keybindings.
- **MCP** — configure the MCP server (transport, listen address, static
  token, OAuth, cloudflared tunnel), persist settings with `ctrl+s`, and
  start/stop the server from inside the TUI while its logs stream to a
  console. Settings are saved to `~/.config/olx-ba/tui.json`.

The stdio transport cannot run inside the TUI (it would take over the
terminal) — use the HTTP transport in the MCP tab, or run `pik mcp` in a
separate terminal.

The plain subcommands (`pik search`, `pik categories`, …) remain for
scripting; `pik <keyword>` is shorthand for `pik search <keyword>`.

## MCP server

Serve over stdio (default):

```
pik mcp
```

Tools: `list_categories`, `list_locations`, `list_cities`, `list_brands`,
`list_models`, `search_listings`, `find_deals`, `find_similar`, `get_listing`,
`list_attributes`.
`search_listings` returns the same schema-v1 `SearchDocument` as
`pik search --json`, with `available_only` (default true), `has_price`,
`strict_city`, `exclude_noise`, `dedupe_cross_seller`, validated `attributes` in
`CODE:VALUE` form (`gorivo:benzin;godiste:2008-2013`), bounded `all_pages`,
`dedupe` and year/km/`price_per_m2` sorting. `find_deals` benchmarks listings
against market medians (KM/m² on real estate), `find_similar` locates comparable
listings, `get_listing` returns the `show --json` detail document, and
`list_attributes` returns filter descriptors.

Serve streamable HTTP, e.g. for remote web clients:

```
pik mcp --http :8080
```

### OAuth (recommended for remote clients)

`--oauth` enables OAuth 2.0 (authorization code + PKCE) with dynamic client
registration — MCP clients that support remote servers (ChatGPT desktop,
Claude, Cursor, …) connect by pasting the server URL, then authorize in the
browser. No headers or tokens to configure on the client side.

```
pik mcp --http :8080 --tunnel --oauth
```

The printed token gates the consent page: whoever approves must enter it once
in the browser. A new token is generated on every run unless you pass
`--token`. Clients and tokens persist in the XDG config dir
(`~/.config/olx-ba/`), so re-authorizing is only needed when the URL changes.

The tunnel URL is ephemeral — it changes on every restart, and each new URL
requires re-authorizing connected clients. For a stable URL use a named
Cloudflare tunnel on your own domain.

Discovery: `<server-url>/.well-known/oauth-authorization-server`

### Static token (alternative)

Without `--oauth`, `--http` requests can be gated by a static token:

```
pik mcp --http :8080 --tunnel --token my-secret
```

`--tunnel` prints an ephemeral `*.trycloudflare.com` URL and, unless you pass
`--token`, generates a random one. Configure the MCP client with the token as
`Authorization: Bearer <token>` (or the `X-MCP-Token` header).

A token is only enforced when `--http` is used. Without `--oauth`/`--token`,
the endpoint is unauthenticated — do not expose it publicly.
