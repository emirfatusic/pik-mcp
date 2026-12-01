# Task 18: Windows Watch Service Driver & PowerShell Completions

- **Status:** `todo`
- **Area:** Platform & Operational Gaps
- **Parent:** [Missing Features](../missing-features.md#4-platform--operational-gaps)

## Goal
Close the Windows CLI gaps by adding a native Windows background watch service driver and PowerShell shell completion support.

## Scope
1. **Windows watch service (`internal/adapter/in/cli/watch_service_windows.go`):**
   - Replace the `"unsupported (manual)"` fallback on Windows (`internal/adapter/in/cli/watch_service.go`) with a user-level Task Scheduler (`schtasks`) or Startup-folder driver supporting `install` (with `--dry-run`), `status`, `logs`, and `remove`.
   - Keep `watch_service_other.go` for non-Linux/macOS/Windows platforms.
2. **PowerShell completions (`internal/adapter/in/cli/completion.go`):**
   - Add `powershell` (`pwsh`) to `pik completion <shell>` wiring into the existing `pik __complete` dynamic completion helper.
3. **Documentation (`README.md`, `docs/cli-reference.md`):**
   - Document Windows service usage and PowerShell completion setup.

## Acceptance Criteria
- [ ] `pik completion powershell` outputs a valid PowerShell `Register-ArgumentCompleter` script backed by `pik __complete`.
- [ ] `pik watch service install --dry-run` on Windows renders the scheduled task definition without mutating the system.
- [ ] Unit tests cover PowerShell script generation and Windows driver command/XML generation (runnable on Linux/macOS via build-tag-free unit helpers).
