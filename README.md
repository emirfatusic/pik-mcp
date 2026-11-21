# pik-mcp

Search, track, compare, and manage [OLX.ba](https://olx.ba) listings from a plain scripting **CLI**, an interactive Bubble Tea **TUI**, or an **MCP server** for AI agents.

## Features

- **Plain scripting CLI (`pik <command>`):** Unauthenticated search, discovery, side-by-side comparison, deal hunting, derived car/real-estate/tech filters, saved watches with price history & background service, and full seller management (CRUD, bulk ops, CSV/JSON catalog sync, quota-aware auto-refresh).
- **Interactive TUI (`pik` / `pik tui`):** Three-tab terminal interface (**Search**, **Account**, **MCP**) with live pickers, terminal image preview gallery & lightbox, watch overlay, full listing creation/editing wizard, and image upload/management.
- **MCP Server (`pik mcp`):** 28 read/discovery/watch/account tools enabled by default + 14 seller write tools behind explicit opt-in (`--enable-writes`), over `stdio` or streamable HTTP with OAuth 2.0 PKCE, Cloudflare tunnels, and JSONL audit logging.
- **Machine-first output:** Every command supports `--json` (schema v1, stable field names, unformatted numbers), `--jsonl`, CSV/TSV export (`--out`), and `--fields` projection. Diagnostics go to `stderr` so `stdout` stays clean.

---

## Installation

### Homebrew (macOS / Linux)

```bash
brew install mustafaGlobal/tap/olx
```

### Scoop (Windows)

```powershell
scoop bucket add mustafaGlobal https://github.com/mustafaGlobal/scoop-bucket
scoop install olx
```

### AUR (Arch Linux)

```bash
yay -S pik-mcp-bin
```

### Go

```bash
go install github.com/mustafaGlobal/pik-mcp/cmd/pik@latest
```

### Prebuilt binaries & self-update

Download static archives (`tar.gz` / `.zip` + `checksums.txt`) from [GitHub Releases](https://github.com/mustafaGlobal/pik-mcp/releases).

```bash
pik version            # Print version, commit, and build date (--json supported)
pik --version
pik update --check     # Check for newer releases without modifying the binary
pik update             # Download, verify SHA-256 against checksums.txt, and atomically swap
```

> Homebrew, Scoop, and AUR installs automatically include shell completions; `pik update` detects package-manager installs and prints the appropriate upgrade command instead of self-replacing.

### Shell completions (manual installs)

```bash
source <(pik completion bash)
source <(pik completion zsh)
pik completion fish | source
```

---

## CLI

`pik <keyword>` is shorthand for `pik search <keyword>`. See [docs/cli-reference.md](docs/cli-reference.md) for the full command and flag reference.

### Search, comparison, discovery, and analytics (no login required)

```bash
# Cars: canton, budget, fuel, and validated category attributes
pik search -c 18 --canton 3 --price-to 9780 --fuel benzin
pik attributes 18
pik search -c 18 --attr gorivo:benzin --attr godiste:2008-2013

# Tech & electronics: derived RAM, SSD, CPU, and generation filters
pik search "ThinkPad" -c 39 --min-ram 16 --min-ssd 512 --min-cpu-gen 10 --fields id,title,price,ram_gb,ssd_gb

# Real estate: unit pricing (KM/m²), strict city check, cross-seller dedupe, deal hunting
pik search -c 23 --city Tuzla --has-price --strict-city --exclude-noise --dedupe-cross-seller --sort-by price_per_m2
pik deals -c 23 --city Tuzla --strict-city --attr kvadrata>=55 --per-unit m2 --min-discount 20

# Side-by-side comparison (2–10 listings), detail hydration, similar ads, seller storefront
pik compare 80511083 80511901 --only-diff --near Tuzla
pik show 80511083
pik similar https://olx.ba/artikal/79571154 --limit 20
pik seller <username> --all-pages

# Category & location discovery
pik categories --suggest "audi"
pik categories --find "automobili"
pik cities --id 120
pik locations --countries
```

### Saved searches, price history & background service

```bash
# Save searches and track new, price-changed, and removed listings
pik watch add tuzla-cars --search "-c 18 --canton 3 --price-to 9780 --fuel benzin" --min-discount 15
pik watch run tuzla-cars --json
pik watch run --all --interval 15m --webhook https://ntfy.sh/my-olx-alerts --desktop
pik watch history 80511083
pik watch history tuzla-cars --since 30d
pik watch prune --older-than 90d

# Install as a user-level background daemon (systemd on Linux, launchd on macOS)
pik watch service install --interval 15m --webhook https://ntfy.sh/my-olx-alerts
pik watch service status
pik watch service logs --follow
pik watch service remove
```

### Authentication & seller management (optional)

Public search, analytics, and taxonomy commands work unauthenticated. Seller commands authenticate lazily via `OLX_TOKEN`, `~/.config/olx-ba/auth.json` (`0600`, written by `pik login`; named profiles via `--profile <name>` / `OLX_PROFILE`), or `OLX_USERNAME` + `OLX_PASSWORD`.

```bash
# Sign-in, profiles, profile info, inventory, and quotas
pik login
pik login --profile shop
pik auth status
pik auth profiles
pik me
pik my-listings --state active        # active | finished | inactive | expired | hidden
pik limits

# Listing CRUD, pricing assistant & lifecycle
pik listings create --interactive
pik listings create --title "ThinkPad T14" -c 39 --price 1250 --state used --city-id 120
pik listings price-suggest 80511083
pik listings update 80511083 --price 1190
pik listings publish 80511083
pik listings refresh 80511083
pik listings hide 80511083
pik listings finish 80511083
pik listings delete 80511083 --yes

# Bulk operations, catalog sync & quota-aware auto-refresh
pik listings refresh --all --dry-run
pik listings sync --file catalog.csv --dry-run
pik listings auto-refresh --once --min-age 24h --reserve-free 1 --dry-run

# Images, discounts, and paid sponsorships
pik listings image upload 80511083 ./photo1.jpg https://example.com/photo2.png
pik listings image main 80511083 <image-id>
pik listings image delete 80511083 <image-id> --yes
pik listings discount set 80511083 --price 1090 --days 7
pik listings sponsor price 80511083 --type 1 --days 7 --refresh-every 6
pik listings sponsor buy 80511083 --type 1 --days 7 --yes
```

> **HTTP & caching:** Requests are paced (2 req/s, concurrency 2, hard cap 4), retry HTTP 429 with backoff/`Retry-After`, and cache responses for 15 minutes. Tune with `--no-cache`, `--offline`, `--cache DIR`, `--cache-ttl`, `--rps`, `--concurrency`, `--timeout`, `-v`, or `OLX_BASE_URL`.

---

## TUI

Run `pik` with no arguments (or `pik tui`, optionally with `--profile <name>`) to launch the interactive terminal UI. Switch tabs with `tab` / `shift+tab` and open context-sensitive help with `?`.

- **Search:** Live filter form (keyword, price, category/brand/model, canton/city, condition, listing type, sort) with fuzzy pickers (`/`), interactive category-attribute editor, scrollable results list, hydrated detail view (`enter`, `m` market price hint, `o` open in browser), **terminal image preview gallery & lightbox** (`p` toggle preview, `P` fullscreen lightbox, `[`/`]` cycle photos; supports Kitty, iTerm2, Sixel, and ANSI half-blocks), and **Watches** overlay (`ctrl+w` save, `ctrl+o`/`w` view unseen matches & price-history badges).
- **Account:** Sign in/out, view `/me` profile, OLX credits, and posting/refresh quotas, browse inventory across `1:active`, `2:finished`, `3:inactive`, `4:expired`, and `5:hidden`, launch the **full listing creation (`n`) and editing (`E`) wizard**, manage images (`i` — upload `u`, delete `d`, promote main `m`), quick-edit price (`e`), set/end discounts (`c`/`%`), bump (`b`), hide/unhide (`v`), publish (`a`), finish (`x`), or delete (`d`).
- **MCP:** Configure and start/stop the HTTP/OAuth/Cloudflare-tunnel MCP server with live log streaming. Settings persist to `~/.config/olx-ba/tui.json`.

---

## MCP Server

Expose OLX.ba to Claude Desktop, Cursor, ChatGPT, and other MCP clients. See [docs/mcp-server.md](docs/mcp-server.md) for client configuration snippets, OAuth setup, and the complete tool catalog.

```bash
# Local stdio transport (default — 28 read/discovery/watch/account tools)
pik mcp

# Enable 14 seller write/mutation tools (opt-in)
pik mcp --enable-writes

# Remote streamable HTTP with Cloudflare tunnel + OAuth 2.0 PKCE
pik mcp --http :8080 --tunnel --oauth
```

- **Default tools (28):** Search & analytics (`search_listings`, `get_listing`, `compare_listings`, `find_deals`, `find_similar`, `suggest_listing_price`), discovery & taxonomy (12 tools), saved watches & price history (`watch_list`, `watch_add`, `watch_run`, `watch_remove`, `watch_history`), and authenticated account reads (5 tools).
- **Write tools (14, opt-in via `--enable-writes` or `OLX_MCP_ENABLE_WRITES=1`):** Listing CRUD, lifecycle, images, discounts, and sponsorships. All mutations are gated by OAuth `read write` scope (when using OAuth) and logged to `~/.config/olx-ba/audit.jsonl` (`0600`).

---

## Documentation

- [CLI Reference](docs/cli-reference.md) — Detailed command usage, derived filters, bulk operations, catalog sync format, auto-refresh scheduler, and watch background service.
- [MCP Server Guide](docs/mcp-server.md) — Claude Desktop / Cursor configuration, remote OAuth 2.0 PKCE + tunnel setup, static token mode, elicitation, audit logging, and full tool list.

## License

[MIT](LICENSE)
