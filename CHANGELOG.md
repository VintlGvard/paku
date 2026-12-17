# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.3.0] - 2026-12-17

### Added
- Browse a paginated catalog of repository and AUR packages. Filter all pages or search within Updates, Installed and Orphans.
- Cache the AUR metadata archive for offline searches and previews. Keep the last valid archive on refresh failure and respect rate limits across RPC and read-only yay queries.
- Browse dependencies, toggle raw package metadata and search inside PKGBUILDs.
- Show installed sizes and estimate the size of visible orphans. Offer a fresh check via checkupdates.
- Inspect local files and keep selected dependencies as explicitly installed.
- Add direct tab entry points, multi-word queries, file ownership lookup and application-specific help and version flags.

### Changed
- Restore each tab's selection, scroll and filters. Use one pane on narrow terminals.
- Display measured progress when available and require explicit confirmation to force a stop after an interrupt.
- Use typed package statuses and exercise read-only pacman and yay operations in Arch CI.
- Rank package names, show descriptions and AUR metadata immediately, and identify partial search results.
- Filter lists locally, refresh cached data, recall queries and copy package information.
- Include dependencies and foreign packages in Installed. Show version direction with vercmp and split update versions into separate columns.
- Review marked targets and skipped packages. F3 now removes only targets, Ctrl+X includes unused dependencies.
- Keep package manager prompts interactive. Closing a running console is blocked. Interrupts require confirmation and completed output stays visible.

### Fixed
- Keep confirmation prompts visible after long transaction logs and exclude package size summaries from download progress.
- Preserve the selected AUR package while repository results arrive.

## [1.2.0] - 2026-12-15

### Added
- Live search starts after 500 ms for one character, 350 ms for two, and 250 ms for longer queries. Enter searches immediately.
- A Linux x86-64 binary and SHA-256 checksum are available on GitHub Releases.

### Changed
- Updated LugoTUI to `v0.5.0` and compacted tabs, action buttons, and keyboard hints for narrow terminals.
- Searches that exceed the table size limit show up to 1,000 matches and the total count.
- Reduced allocations when parsing package lists and command output. Reused repository results during AUR searches.
- The cache now evicts the oldest entry at capacity and skips searches with more than 1,000 matches.

### Fixed
- Restored search from other tabs and prevented late errors from clearing newer results.
- Kept package details and actions aligned with the highlighted row when results change.
- Show repository updates from `pacman -Qu` when `yay` fails and indicate when AUR results are unavailable.
- Fixed tab switching and package previews in demo mode.
- Prevented late inspector replies from replacing the active PKGBUILD or restoring a cleared selection.
- Kept command diagnostics out of package lists and stopped caching AUR RPC errors as empty results.

## [1.1.0] - 2026-11-14

### Changed
- Migrated the entire TUI from embedded Lua (`ui/app.lua`) to 100% pure Go using LugoTUI `v0.2.2` View Builder DSL (`internal/tuihost/view.go`, `theme.go`, `progress.go`, `exec.go`, `host.go`).
- Replaced per-chunk Unix socket dialing with direct `Program.Send` action streaming and pure-Go progress tracking.
- Updated `README.md` for pure-Go architecture and bumped `appVersion` to `v1.1.0`.

### Fixed
- Guarded against parallel command executions (`executeConfirmedAction` / `openConfirmDirect`), fixed non-PTY fallback command construction, and closed parent `sudo` pipe descriptors immediately after process start.
- Added process-group cancellation (`Setpgid` / `Cancel`) for `pacman`/`yay` subtasks and removed redundant `pacman -Qu` invocations after clean `yay -Qu` runs.
- Preserved UTF-8 rune boundaries across PTY `streamPipe` reads and 64 KiB log tail trimming (`trimLogTail`).
- Fixed `LC_ALL=C` environment replacement (`EnvWithLocaleC`), `--` separator ordering in `normalizeExecArgs`, and `--` argument guards in `pacman`/`yay` invocations.
- Processed PTY progress tracker chunks line-by-line so download percentages, `MiB/s` lines, and phase transitions are handled accurately within multi-line chunks.
- Ignored stale `search_done` payloads after query edits or clears, kept modal focus during background `updates` reloads, and prevented caching canceled/partial search or inspector lookups.
- Validated upstream URLs strictly to `http`/`https`, surfaced `xdg-open` errors, and capped AUR RPC response decoding at 4 MiB.

### Removed
- Removed legacy Lua UI assets (`ui/app.lua`, `ui/embed.go`).

## [1.0.1] - 2026-11-09

### Fixed
- Fixed `PackageInfo` fallback logic (`yay -Si` -> `pacman -Si` -> `pacman -Qi`) to properly retrieve details for uninstalled repository packages when `yay` is absent.
- Resolved race condition and duplicate concurrent `pacman -Q` subprocess executions during search via double-checked mutex locking in `Manager.getInstalledMap`.

### Security
- Removed plaintext sudo password storage in `Runner.lastSudoPass`. Sudo session state and keepalive now rely strictly on native kernel/sudo credential timestamps (`sudo -n true`).

### Changed
- Bumped UI version tag in `ui/app.lua` to `v1.0.1`.

## [1.0.0] - 2026-11-06

### Added
- Initial release of PAKU (Arch & AUR TUI manager powered by LugoTUI).
- Concurrent search across official repositories and AUR RPC v5.
- Embedded pseudo-terminal (PTY) runner for package transactions.
- Interactive package inspector and raw PKGBUILD viewer.
