# Task 06: Listing Cloning & One-Step Relisting

- **Status:** `todo`
- **Area:** OLX.ba Platform Features
- **Parent:** [Missing Features](../missing-features.md#1-olxba--pikba-platform-features)

## Goal
Add a workflow to duplicate an existing listing into a new draft (optionally overriding title/price/attributes and copying images) and a one-step relist helper for expired or finished listings.

## Scope
1. **Core service (`internal/core/service/`):**
   - Implement `CloneListing(ctx, sourceID, overrides)` that fetches `Listing(sourceID)`, maps its fields/attributes to `domain.ListingWriteInput`, creates a draft via `CreateListing`, and optionally re-uploads images.
   - Implement `RelistListing(ctx, id, opts)` using the appropriate API endpoint or clone-and-publish fallback with paid-category fee checks.
2. **CLI (`internal/adapter/in/cli/listings.go`):**
   - Add `pik listings clone <id>` (with `--title`, `--price`, `--copy-images`, `--publish`, `--dry-run`, `--yes`) and `pik listings relist <id>`.
3. **MCP (`internal/adapter/in/mcp/seller.go`):**
   - Add `clone_listing` and `relist_listing` under `--enable-writes`, enforcing `confirm=true` when `listing_fee > 0` or publishing.

## Acceptance Criteria
- [ ] `--dry-run` / preview shows the mapped `ListingWriteInput` and estimated category fee without mutating PIK.
- [ ] Paid categories require explicit confirmation (`--yes` in CLI, `confirm=true` in MCP) and log to `audit.jsonl`.
- [ ] Unit tests cover attribute mapping, overrides, image copy, and paid-category guards.
