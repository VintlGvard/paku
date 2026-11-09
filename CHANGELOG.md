# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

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
