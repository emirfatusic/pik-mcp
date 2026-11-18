# pik-mcp

Search and manage OLX.ba listings from a Bubble Tea TUI, a plain CLI, or an MCP server for AI agents.

## CLI

The plain subcommands are the scripting surface; `pik <keyword>` is shorthand for `pik search <keyword>`. Every command accepts `--json`; machine output is schema v1, uses stable field names, and never contains locale-formatted numbers. Human diagnostics, filter reports, and progress go to stderr so stdout stays clean.

### Search, discovery, and analytics (no login required)

```bash
# Canton, budget, fuel: decision columns in one table.
pik search -c 18 --canton 3 --price-to 9780 --fuel benzin

# Category discovery without pulling the full tree.
pik categories --suggest "audi"
pik categories --find "automobili"
pik categories --info 18
pik categories --parent 1 --max-depth 2
pik cities --id 120
pik locations --countries

# Validated attribute filters (discover the real codes first).
pik attributes 18
pik search -c 18 --attr gorivo:benzin --attr godiste:2008-2013
pik search -c 39 --attr "display-incha:14,14.1" --attr "ssd-kapacitet-gb>=256"

# OR keywords (pipe, uppercase OR, or repeatable --or).
pik search "1235U | 5650U" -c 39 --fields id,title,price,attributes.ram

# Browse active listings of a seller or shop, or find comparable ads.
pik seller <username> --all-pages
pik similar https://olx.ba/artikal/79571154 --limit 20

# Full dataset: all pages, detail hydration, resumable JSONL export.
pik search -c 18 --canton 3 --all --details --out cars.jsonl

# Detail by ID, OLX.ba URL, stdin, or an ids file; --resume skips rows already in --out.
pik show 80511083
pik show https://olx.ba/artikal/79571154
cat ids.txt | olx show --ids-file - --jsonl --out details.jsonl --resume

# Names instead of IDs, distance, sorting.
pik search --canton "Tuzlanski kanton" --city Tuzla --near Tuzla --radius 80 --sort-by distance

# Duplicates, facets, counts, and prices.
pik search -c 18 --canton 3 --price-to 9780 --facets brand,fuel,year --count
pik search -c 18 --canton 3 --budget-eur 5000 --currency EUR --show-discounts
pik search -c 18 --canton 3 --dedupe=off --show-duplicates

# Explain exactly what was sent and which filters ran server/client.
pik search -c 18 --canton 3 --price-to 9780 --explain

# Real estate: unit pricing (KM/m²), strict city check, explicit price only, cross-seller dedupe.
pik search -c 23 --city Tuzla --has-price --strict-city --exclude-noise --dedupe-cross-seller --sort-by price_per_m2 --fields id,price,area_m2,price_per_m2,title
pik deals -c 23 --city Tuzla --strict-city --attr kvadrata>=55 --per-unit m2 --min-discount 20

# Saved searches: new, price-changed, and removed listings (with optional deal benchmarking & alert sinks).
pik watch add tuzla-cars --search "-c 18 --canton 3 --price-to 9780 --fuel benzin" --min-discount 15
pik watch run tuzla-cars --json
pik watch run --all --interval 15m --webhook https://ntfy.sh/my-olx-alerts --desktop
pik watch run tuzla-cars --exec 'echo "$OLX_EVENT_KIND: $OLX_LISTING_TITLE ($OLX_LISTING_PRICE KM)"'
pik watch list
# Shell completions (bash, zsh, fish; dynamic flags, --state, --sort-by, --format, --profile, and watch names).
source <(pik completion bash)
source <(pik completion zsh)
pik completion fish | source
```

Search defaults to available listings; `--include-sold` includes sold and reserved rows with a SOLD flag, and `--only-sold` keeps only those. Attribute codes and values are validated: an unknown code or value exits non-zero and lists the accepted options instead of being ignored. Derived filters include `--min-year/--max-year`, `--min-km/--max-km`, `--min-power/--max-power`, `--fuel`, `--transmission`, `--seller-type`, `--min-photos`, `--desc-contains/--desc-excludes`, `--exclude-title`, `--require`, `--has-price`, `--strict-city`, and `--dedupe-cross-seller`. Real-estate searches treat active listings where OLX sets `available: false` and `status: "active"` as active, and derive `area_m2` and `price_per_m2` for filtering, sorting (`--sort-by price_per_m2`), and `pik deals --per-unit m2` benchmarking.

HTTP access is paced (2 req/s, concurrency 2, hard cap 4), retries 429 with backoff and `Retry-After`, and caches responses for 15 minutes. Use `--no-cache`, `--offline`, `--cache DIR`, `--cache-ttl 1h`, `--rps`, `--concurrency`, `--timeout`, `-v`, or `OLX_BASE_URL` to tune or inspect it.

`--out` infers JSON, JSONL, CSV, or TSV from the extension; `--format` overrides it. `--fields id,title,price.amount` projects both human and JSON output. `--open` opens the first result and `--copy-link` copies its URL.

### Authentication & seller management (optional)

Public search, analytics, and taxonomy commands work unauthenticated. Seller account and write commands authenticate lazily via `OLX_TOKEN`, `~/.config/olx-ba/auth.json` (`0600`, written by `pik login`; named profiles `--profile <name>` / `OLX_PROFILE=<name>` stored in `~/.config/olx-ba/profiles/<name>.json` with `0600` permissions), or `OLX_USERNAME` + `OLX_PASSWORD`.

```bash
# Interactive sign-in (never accepts --password on the CLI), status check, profiles, and sign-out.
pik login
pik login --profile shop
pik auth status
pik auth profiles
pik logout --profile shop

# Profile, OLX credit balance, inventory across states, and quotas.
pik me
pik my-listings --state active        # active | finished | inactive | expired | hidden
pik limits

# Listing CRUD, pricing assistant & lifecycle (note: first update on a DRAFT listing auto-publishes on OLX.ba).
pik listings create --interactive
pik listings create --title "ThinkPad T14" -c 39 --price 1250 --state used --city-id 120
pik listings price-suggest 80511083
pik listings price-suggest --title "Golf 7 2.0 TDI" -c 18 --attr godiste:2016 --price 21000
pik listings update 80511083 --price 1190
pik listings publish 80511083
pik listings refresh 80511083
pik listings hide 80511083
pik listings unhide 80511083
pik listings finish 80511083
pik listings delete 80511083 --yes

# Images, discounts, and paid sponsorships.
pik listings image upload 80511083 ./photo1.jpg https://example.com/photo2.png
pik listings image main 80511083 <image-id>
pik listings image delete 80511083 <image-id> --yes
pik listings discount set 80511083 --price 1090 --days 7
pik listings discount finish 80511083
pik listings sponsor price 80511083 --type 1 --days 7 --refresh-every 6
pik listings sponsor buy 80511083 --type 1 --days 7 --yes
```

## TUI

`pik` with no arguments (or `pik tui`) opens the interactive TUI:

```bash
olx
```

Three tabs, switched with `tab` / `shift+tab` (`?` opens context-sensitive help):

- **Search** — filter form (keyword, price range, category/brand/model, canton/city, condition, listing type, sort) with live picker lists (`/` to filter, `enter` to pick), an interactive category-attribute editor with enum values, boolean equipment and numeric ranges, a scrollable results list, a scrollable hydrated detail view (`enter` opens, `m` fetches an inline market price hint, `esc` goes back, `r` retries a failed load), and **Watches** (`ctrl+w` saves the current search form as a named watch; `ctrl+o` / `w` opens the Watch overlay showing unseen matches & price drops, live checks with `r`/`R`, mark seen with `c`, and delete with `d`). `ctrl+s` searches from anywhere in the form; `o` opens an ad in the browser.
- **Account** — sign in/out (`auth.json` with `0600` permissions; raw passwords are never saved), view live `/me` profile, OLX credit balance, and posting/refresh quotas, and browse your own listings across `1:active`, `2:finished`, `3:inactive`, `4:expired`, and `5:hidden` (`↓` into listings, `1`–`5` or `←`/`→` switch state, `n`/`p` paginate, `enter` opens detail with automatic inline market price hint [`m` to refresh], `o` opens in browser, `e` quick price edit with DRAFT auto-publish warning, `c`/`%` set or end 3/7/30-day discount, `i` view/promote main image, `b` bump/refresh, `v` hide/unhide, `a` publish inactive, `x` finish/mark sold, `d` delete with confirmation).
- **MCP** — configure the MCP server (transport, listen address, static token, OAuth, cloudflared tunnel, and `Writes` / `--enable-writes`), persist settings with `ctrl+s`, and start/stop the server from inside the TUI while its logs stream to a console. Settings are saved to `~/.config/olx-ba/tui.json`.

The stdio transport cannot run inside the TUI (it would take over the terminal) — use the HTTP transport in the MCP tab, or run `pik mcp` in a separate terminal.

## MCP server

Serve over stdio (default):

```bash
pik mcp
```

Default tools (26 tools enabled by default):
- **Search & analytics:** `search_listings`, `get_listing`, `find_deals`, `find_similar`, `suggest_listing_price`
- **Discovery & taxonomy:** `list_categories`, `suggest_category`, `find_category`, `get_category`, `list_attributes`, `list_locations`, `list_countries`, `list_cities`, `get_city`, `list_brands`, `list_models`, `list_user_listings`
- **Saved watches:** `watch_list`, `watch_add`, `watch_run`, `watch_remove`
- **Account reads (authenticated):** `get_me`, `list_my_listings`, `get_listing_limits`, `get_refresh_limits`, `get_sponsor_price`

Seller write/mutation tools (14 additional tools) are **disabled by default** and require explicit opt-in via `--enable-writes` or `OLX_MCP_ENABLE_WRITES=1`:
- `create_listing`, `update_listing`, `publish_listing`, `finish_listing`, `hide_listing`, `unhide_listing`, `refresh_listing`, `delete_listing`, `upload_listing_images`, `delete_listing_image`, `set_main_listing_image`, `sponsor_listing`, `set_discount`, `finish_discount`

`search_listings` returns the same schema-v1 `SearchDocument` as `pik search --json`, with `available_only` (default true), `has_price`, `strict_city`, `exclude_noise`, `dedupe_cross_seller`, validated `attributes` in `CODE:VALUE` form (`gorivo:benzin;godiste:2008-2013`), bounded `all_pages`, `dedupe`, `fields` projection, compact/full shaping, and year/km/`price_per_m2` sorting.

Authenticated MCP tools resolve `OLX_TOKEN`, `auth.json` (re-read lazily if you run `pik login` in another terminal without restarting MCP), `OLX_USERNAME` + `OLX_PASSWORD`, or interactive MCP `elicitation/create` (disable with `OLX_NO_ELICIT=1`, timeout via `OLX_ELICIT_TIMEOUT_MS`).

Serve streamable HTTP, e.g. for remote web clients:

```bash
pik mcp --http :8080
```

### OAuth (recommended for remote clients)

`--oauth` enables OAuth 2.0 (authorization code + PKCE) with dynamic client registration — MCP clients that support remote servers (ChatGPT desktop, Claude, Cursor, …) connect by pasting the server URL, then authorize in the browser. No headers or tokens to configure on the client side.

```bash
pik mcp --http :8080 --tunnel --oauth
```

The printed token gates the consent page: whoever approves must enter it once in the browser and choose either `read` (read-only) or `read write` (includes seller write/mutation tools when `--enable-writes` is active). A new token is generated on every run unless you pass `--token`. Clients and tokens persist in the XDG config dir (`~/.config/olx-ba/`), so re-authorizing is only needed when the URL changes. Every write, destructive, or paid MCP tool call (including scope denials, unconfirmed blocks, and `sponsor_listing` dry-run totals) is appended to `~/.config/olx-ba/audit.jsonl` (`0600`).

The tunnel URL is ephemeral — it changes on every restart, and each new URL requires re-authorizing connected clients. For a stable URL use a named Cloudflare tunnel on your own domain.

Discovery: `<server-url>/.well-known/oauth-authorization-server`

### Static token (alternative)

Without `--oauth`, `--http` requests can be gated by a static token:

```bash
pik mcp --http :8080 --tunnel --token my-secret
```

`--tunnel` prints an ephemeral `*.trycloudflare.com` URL and, unless you pass `--token`, generates a random one. Configure the MCP client with the token as `Authorization: Bearer <token>` (or the `X-MCP-Token` header).

A token is only enforced when `--http` is used. When `--http` listens on a non-loopback address (for example `:8080` or `0.0.0.0:8080`, which accept connections from other machines) and no `--token` is given, a random token is generated and printed, just as with `--tunnel`. To run unauthenticated for a local client, bind to loopback explicitly, e.g. `pik mcp --http 127.0.0.1:8080`.
