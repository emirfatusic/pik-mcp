# 09 — Package Manager Distribution & Self-Update (`pik version` / `pik update`)

**Priority:** P3 — UX, Background Services & Distribution  
**Status:** Proposed  
**Primary Surfaces:** Build/CI (`.github/workflows/ci.yml`, `.goreleaser.yaml`), CLI (`pik version`, `pik update`), Package Managers (Homebrew, AUR, Scoop)

---

## 1. Problem Statement & Motivation

`.github/workflows/ci.yml` already cross-compiles static `CGO_ENABLED=0` binaries and publishes GitHub Release archives (`olx_${version}_${os}_${arch}.tar.gz` / `.zip` + `checksums.txt`) for Linux (`amd64`/`arm64`), macOS (`amd64`/`arm64`), and Windows (`amd64`) on `v*` tags.

However, three distribution gaps remain:
1. **No embedded build version:** `cmd/pik/main.go` and `ci.yml` do not inject `version`, `commit`, or `date` via `-ldflags`, and there is no `pik version` / `pik --version` flag.
2. **Manual installation & upgrades:** Users must manually download archives from GitHub Releases or compile with `go install`.
3. **No package manager taps/manifests:** No Homebrew formula (macOS/Linux), AUR `PKGBUILD` (Arch Linux), or Scoop manifest (Windows).

---

## 2. Scope & Non-Goals

### In Scope
- **Embedded version metadata (`internal/version/version.go`):**
  - `Version` (default `"dev"`), `Commit`, `Date` injected via `-ldflags` in `Makefile` and `.github/workflows/ci.yml` (with fallback to `runtime/debug.ReadBuildInfo()` for `go install ...@vX.Y.Z`).
  - `pik version` (with `--json`) and global `--version` flag.
- **Package manager automation via GoReleaser (or lightweight CI steps):**
  - **Homebrew Tap** (`mustafaGlobal/homebrew-tap` → `brew install mustafaGlobal/tap/olx`).
  - **Scoop Bucket** (`mustafaGlobal/scoop-bucket` → `scoop install olx`).
  - **AUR (`pik-mcp-bin`)** — auto-generated `PKGBUILD` / `.SRCINFO` from `checksums.txt`.
  - **Shell completions bundled in release archives** (`completions/pik.bash`, `_olx`, `olx.fish`) so Homebrew/AUR install tab-completion automatically.
- **Optional self-update (`pik update [--check]`):**
  - Queries GitHub Releases API (`GET /repos/mustafaGlobal/pik-mcp/releases/latest`), compares semver against embedded `Version`, verifies SHA-256 against `checksums.txt`, and atomically replaces the running binary (skipping self-replace with a helpful hint when installed via Homebrew/AUR/Scoop).

### Non-Goals
- Automatic background auto-updating without user consent (updating must always be explicitly invoked by the user via `pik update`).
- Paid macOS Apple Developer notarization in v1 (Homebrew bottles / source formula or `xattr` docs suffice initially; notarization can be added later if needed).

---

## 3. Architecture & Release Pipeline Design

### 3.1 Version Package (`internal/version/version.go`)

```go
package version

import "runtime/debug"

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

func Info() (ver, commit, date string) {
	if Version == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			return bi.Main.Version, Commit, Date
		}
	}
	return Version, Commit, Date
}
```

Build flags in `Makefile` and `.github/workflows/ci.yml`:
```bash
-ldflags="-s -w -X github.com/mustafaGlobal/pik-mcp/internal/version.Version=${version} -X github.com/mustafaGlobal/pik-mcp/internal/version.Commit=${GITHUB_SHA::7} -X github.com/mustafaGlobal/pik-mcp/internal/version.Date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
```

### 3.2 Release Archives & Package Managers

Option A (Recommended): Adopt **GoReleaser** (`.goreleaser.yaml`) in the `release` job of `.github/workflows/ci.yml`:
- Builds `linux/{amd64,arm64}`, `darwin/{amd64,arm64}`, `windows/{amd64,arm64}`.
- Runs a `before` hook to generate `completions/{olx.bash,olx.zsh,olx.fish}` from `pik completion <shell>` and packages them into every archive.
- Automatically updates:
  - `homebrew_casks` / `brews` in `mustafaGlobal/homebrew-tap`,
  - `scoops` in `mustafaGlobal/scoop-bucket`,
  - `aurs` (`pik-mcp-bin`) when an `AUR_SSH_KEY` secret is configured.
- Keeps the exact existing archive naming (`olx_${version}_${os}_${arch}.tar.gz` / `.zip`) and `checksums.txt`.

### 3.3 `pik update` Verification & Atomic Swap (`internal/adapter/in/cli/update.go`)

1. Detect package-manager ownership by inspecting `os.Executable()` path:
   - Contains `/Cellar/` or `/homebrew/` → print `Installed via Homebrew; run: brew upgrade olx`.
   - Located in `/usr/bin/pik` → print `Installed via system package manager; upgrade with pacman/yay`.
   - Contains `\scoop\apps\` → print `Installed via Scoop; run: scoop update olx`.
2. Fetch `https://api.github.com/repos/mustafaGlobal/pik-mcp/releases/latest` (respecting `GITHUB_TOKEN` if set to avoid rate limits).
3. Compare semver (`vX.Y.Z`). If up-to-date or `--check` is passed, print status and exit `0`.
4. Download matching archive + `checksums.txt` to a temp dir in the same filesystem as the target binary.
5. **Mandatory SHA-256 verification:** Compute `sha256.Sum256` of the downloaded archive and verify an exact match in `checksums.txt`; abort on mismatch.
6. Extract `pik` binary, `chmod 0755`, and atomically swap (`os.Rename` on Unix; rename-old-to-`.old` + rename-new on Windows).

---

## 4. Surface Specifications

```bash
# Print version, commit, and build date
pik version
pik --version
pik version --json

# Check if a newer release is available without modifying the binary
pik update --check

# Download, verify SHA-256, and replace the current binary
pik update
```

---

## 5. Edge Cases & Security

- **Checksum verification is non-negotiable:** Never execute or install a downloaded binary without matching `checksums.txt` SHA-256.
- **No silent network calls:** `pik search` / `pik tui` must **never** phone home to GitHub on startup (respects `--offline` and privacy). Update checks happen only when the user explicitly runs `pik update`.
- **Read-only install directories:** If the target directory (e.g. `/usr/local/bin`) is not writable by the current user, fail early before downloading with a clear error (`permission denied writing to /usr/local/bin/pik`).

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/version/version.go` | Add `Version`, `Commit`, `Date` and `Info()`. |
| 2 | `internal/adapter/in/cli/version.go`, `cli.go` | Add `pik version` command and `--version` flag. |
| 3 | `internal/adapter/in/cli/update.go` | Implement `pik update [--check]` with package-manager detection, SHA-256 verification, and atomic binary swap. |
| 4 | `.goreleaser.yaml`, `.github/workflows/ci.yml`, `Makefile` | Inject `-ldflags`, bundle shell completions, and publish Homebrew/Scoop/AUR manifests on `v*` tags. |

---

## 7. Testing & Verification

- Unit tests (`internal/adapter/in/cli/update_test.go`):
  - Semver comparison (`v1.2.0` vs `v1.10.0`, `dev` build handling).
  - Checksum verification pass & mismatch rejection against `httptest.Server`.
  - Package-manager path detection (`/opt/homebrew/Cellar/...`, `/usr/bin/pik`, `C:\Users\...\scoop\apps\...`).
  - Atomic replace in `t.TempDir()` verifying old binary is replaced and permissions remain executable.
- CI dry-run: `goreleaser release --snapshot --clean` in a PR workflow check to catch packaging regressions before tagging.
