# Task 20: Social-Login (Google/Facebook) Guided Auth Flow

- **Status:** `todo`
- **Area:** Platform & Operational Gaps
- **Parent:** [Missing Features](../missing-features.md#4-platform--operational-gaps)

## Goal
Improve sign-in UX for PIK/OLX.ba accounts created via Google or Facebook (which lack a PIK password and currently require manually extracting and pasting a bearer token).

## Scope
1. **Investigate supported OLX.ba auth flows:**
   - Check whether OLX.ba exposes a mobile/web OAuth redirect or token-exchange endpoint usable from `pik login` and the MCP OAuth consent page.
2. **CLI (`internal/adapter/in/cli/auth.go`):**
   - Add `pik login --token` (interactive/stdin token entry with immediate `GET /me` verification) and, if feasible, a browser-assisted login flow (`pik login --browser`) with clear step-by-step instructions.
3. **MCP OAuth consent page (`internal/adapter/in/mcp/oauth.go`):**
   - Enhance the bearer-token tab on the OAuth consent page with concise guided instructions (and automatic browser/OAuth redirect if OLX.ba supports it) plus clearer validation feedback when an expired or malformed token is submitted.

## Acceptance Criteria
- [ ] `pik login --token` validates the token against `GET /me`, saves it to `auth.json` / named profile (`0600`), and never echoes the token.
- [ ] Consent page provides clear, actionable error messages for invalid/expired tokens and preserves strict PIK-session enforcement.
- [ ] Unit tests cover token validation, profile storage, and consent page error states.
