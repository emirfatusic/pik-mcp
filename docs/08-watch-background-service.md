# 08 — Managed Background Watch Service (`pik watch service`)

**Priority:** P3 — UX, Background Services & Distribution  
**Status:** Proposed  
**Primary Surfaces:** CLI (`pik watch service install|status|logs|remove`), OS Integration (`systemd` on Linux, `launchd` on macOS)

---

## 1. Problem Statement & Motivation

`pik watch run --all --interval 15m --webhook ... --desktop` (`internal/adapter/in/cli/watch.go`) already supports continuous polling and alert sinks, but it runs in the **foreground**. If the user closes their terminal, reboots, or logs out, monitoring stops until they manually restart the command.

Providing a first-class **`pik watch service`** helper eliminates manual boilerplate (writing systemd unit files or macOS launchd plists, resolving absolute binary paths, setting `PATH` / `OLX_CONFIG_DIR`, and checking logs).

---

## 2. Scope & Non-Goals

### In Scope
- Subcommands under `pik watch service`:
  - `pik watch service install [--interval 15m] [--webhook URL] [--desktop] [--exec CMD] [--profile NAME]`
  - `pik watch service status` — shows installed state, running PID/active status, next/last run, and unit file path.
  - `pik watch service logs [--follow] [--lines 50]` — tails service logs (`journalctl --user -u olx-watch` on Linux, log file on macOS).
  - `pik watch service remove` (alias `uninstall`) — stops, disables, and deletes the user unit/plist.
- **Linux (`systemd` user service):**
  - Generates `~/.config/systemd/user/olx-watch.service` (or `olx-watch.timer` + oneshot service — see §3.1) and runs `systemctl --user daemon-reload && systemctl --user enable --now ...`.
- **macOS (`launchd` LaunchAgent):**
  - Generates `~/Library/LaunchAgents/ba.olx.cli.watch.plist` with `StartInterval` and runs `launchctl bootstrap gui/<uid> ...`.
- **Windows / unsupported OS:**
  - Prints a clear generated command / Task Scheduler snippet (`schtasks`) instead of failing opaquely.
- `--dry-run` / `--print` flag to output the generated unit/plist to stdout without modifying the system.

### Non-Goals
- Root / system-wide daemons (`/etc/systemd/system`) — everything runs strictly in **user scope** with zero `sudo` required.
- Building a custom cross-platform process supervisor in Go (native OS init systems already handle reboot persistence, logging, and crash restarts).

---

## 3. Architecture & OS Unit Design

### 3.1 Timer vs Long-Running Service Trade-off

| Approach | Pros | Cons |
| :--- | :--- | :--- |
| **`pik watch run --all --interval 15m`** (long-running `Type=simple` service) | Single unit file; in-memory rate limiter + warm cache; instant `Restart=on-failure` | Keeps a small (~15 MB RSS) Go process resident |
| **`systemd.timer` + `pik watch run --all` (`Type=oneshot`)** | Zero idle RAM; `Persistent=true` catches missed runs after laptop sleep; clean per-run exit codes | Requires two unit files (`.service` + `.timer`) on Linux |

**Recommendation:** Use **`systemd.timer` (`Persistent=true`, `RandomizedDelaySec=60`) + `Type=oneshot`** on Linux, and **`launchd` `StartInterval`** on macOS! Both invoke `pik watch run --all ...` cleanly, survive laptop suspend/resume gracefully, and consume zero memory between runs.

### 3.2 Generated Linux Units

`~/.config/systemd/user/olx-watch.service`:
```ini
[Unit]
Description=OLX.ba CLI Watch Runner
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/bin/pik watch run --all --webhook https://ntfy.sh/my-olx-alerts --desktop
Environment=OLX_CONFIG_DIR=/home/user/.config/olx-ba
StandardOutput=journal
StandardError=journal
```

`~/.config/systemd/user/olx-watch.timer`:
```ini
[Unit]
Description=Run OLX.ba CLI watches periodically

[Timer]
OnBootSec=2m
OnUnitActiveSec=15m
RandomizedDelaySec=60s
Persistent=true

[Install]
WantedBy=timers.target
```

### 3.3 Generated macOS LaunchAgent

`~/Library/LaunchAgents/ba.olx.cli.watch.plist`:
- `Label`: `ba.olx.cli.watch`
- `ProgramArguments`: `["/opt/homebrew/bin/pik", "watch", "run", "--all", ...]`
- `StartInterval`: `900` (seconds from `--interval`)
- `RunAtLoad`: `true`
- `StandardOutPath` / `StandardErrorPath`: `~/Library/Logs/olx-watch.log`

---

## 4. Surface Specifications

```bash
# Preview generated systemd/launchd files without installing
pik watch service install --interval 15m --webhook https://ntfy.sh/olx-alerts --print

# Install and enable user service
pik watch service install --interval 15m --webhook https://ntfy.sh/olx-alerts --desktop

# Check status and tail logs
pik watch service status
pik watch service logs --follow

# Remove cleanly
pik watch service remove
```

---

## 5. Edge Cases & Security

- **Webhook secret handling:** If `--webhook` contains a secret token in the URL or headers, set unit/plist file permissions to `0600` (not world-readable `0644`).
- **Binary path resolution:** Resolve the current executable via `os.Executable()` + `filepath.EvalSymlinks` and warn if running from `/tmp` or `./bin/pik` inside a dev repo (suggesting installing `pik` to a stable path first).
- **Desktop notifications from systemd:** On Linux, `notify-send` requires `DBUS_SESSION_BUS_ADDRESS` and `DISPLAY`/`WAYLAND_DISPLAY`; systemd user units inherit the graphical session environment when `systemd-run`/`systemctl --user` is active, and `install` should check/warn if `notify-send` is not found in `PATH`.
- **Headless Linux servers:** Remind the user about `loginctl enable-linger $USER` if they want watches to keep running after SSH logout.

---

## 6. Implementation Plan

| Step | File | Change |
| :--- | :--- | :--- |
| 1 | `internal/adapter/in/cli/watch_service.go` | Implement `WatchServiceCmd` (`install`, `status`, `logs`, `remove`) and OS-specific unit/plist template renderers. |
| 2 | `internal/adapter/in/cli/watch_service_linux.go`, `watch_service_darwin.go`, `watch_service_other.go` | Build-tagged `systemctl --user` / `launchctl` / fallback drivers. |
| 3 | `internal/adapter/in/cli/watch.go`, `completion.go` | Mount `Service WatchServiceCmd` under `WatchCmd` + completions. |

---

## 7. Testing & Verification

- Unit tests (`internal/adapter/in/cli/watch_service_test.go`):
  - Unit/plist template rendering with proper quoting for `--exec` commands containing spaces/quotes.
  - Validation of `--interval` minimum bound (reject `< 1m` to avoid abusing OLX rate limits).
  - File permission verification (`0600`) and `--print` dry-run making zero filesystem writes.
  - Mocked command runner verifying exact `systemctl --user` / `launchctl` invocations.
