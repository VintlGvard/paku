# PAKU

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Arch Linux](https://img.shields.io/badge/Arch%20Linux-pacman%20%7C%20AUR-1793d1.svg?logo=arch-linux&logoColor=white)](https://archlinux.org)
[![Powered by: LugoTUI](https://img.shields.io/badge/UI%20Engine-LugoTUI%20v0.5.0-89b4fa.svg)](https://github.com/VintlGvard/LugoTUI)

**A terminal package manager for Arch Linux, built with Go and [LugoTUI](https://github.com/VintlGvard/LugoTUI).**

Search repositories and the AUR, inspect packages, and manage updates from one terminal. PAKU forwards package manager flags to `yay`.

---

## Why PAKU?

* ⚡ **Live Search:** One character searches repositories. From two characters onward, PAKU also queries the AUR in parallel. Repository matches appear while the AUR request is pending.
* 🧠 **Smart Debounced Inspection:** Rapid table scrolling and mouse wheel navigation automatically debounces package lookups with zero network or I/O spam.
* 🪟 **Live Package Inspector:** Instant preview of package details, dependencies, licenses, and raw `PKGBUILD` with syntax line numbers.
* 🔄 **Transparent CLI Proxy:** Drop-in alias for `yay` and `pacman` (`paku -Syu`, `paku -S ripgrep`, `paku -Rns ...`). Non-interactive commands pass straight through.
* 🛡️ **Interactive Pseudo-Terminal (PTY):** Follow installation and removal progress and respond to prompts in the terminal.
* 📦 **Zero CGO, 100% Pure Go:** Statically compiled pure-Go application using LugoTUI's Go View Builder DSL (`CGO_ENABLED=0`).
* 🎯 **Dynamic Actions & Batch Operations:** Context-aware buttons (Install / Remove / Upgrade), multi-selection (`Space`), and instant modal confirmations.

---

## Quickstart

### Installation

On Arch Linux, PAKU uses `pacman` for repository queries and `yay` for package operations, PKGBUILD previews, and CLI forwarding.

For Linux x86-64, download `paku-linux-amd64` and `SHA256SUMS` from [GitHub Releases](https://github.com/VintlGvard/paku/releases/latest). In the download directory, run:

```sh
sha256sum -c SHA256SUMS && install -Dm755 paku-linux-amd64 ~/.local/bin/paku
```

To build from source, use **Go 1.27.1+** and `make`:

```sh
# Clone and install to ~/.local/bin/paku
git clone https://github.com/VintlGvard/paku.git
cd paku
make install
```

Ensure `~/.local/bin` is in your `$PATH`.

### Basic Usage

```sh
paku                 # Launch interactive TUI
paku ripgrep         # Launch TUI with preloaded search query

# Transparent CLI proxying (passes directly to yay):
paku -Syu            # Full system upgrade
paku -S neovim       # Install a package
paku -Rns alacritty  # Remove package with unneeded dependencies
```

---

## Architecture: Pure Go + LugoTUI DSL

PAKU strictly separates backend systems programming from declarative UI construction in pure Go:

```
paku/
├── cmd/
│   └── paku/
│       └── main.go           # CLI dispatcher (transparent pass-through vs TUI mode)
├── internal/
│   ├── aur/                  # Direct Arch User Repository RPC v5 client (net/http, JSON)
│   ├── pacman/               # Parsers and command executors (pacman -Ss, -Qu, -Qen, -Qtdq)
│   ├── cache/                # Thread-safe in-memory TTL store (RWMutex with auto-pruning)
│   ├── service/              # Concurrent orchestration, version diffing, and caching
│   └── tuihost/              # Pure-Go LugoTUI View Builder DSL (view.go, theme.go), PTY runner (exec.go), progress tracker, and handlers
├── Makefile
└── go.mod
```

1. **Pure-Go Declarative View:** `internal/tuihost/view.go` and `theme.go` construct the widget tree (Flexbox panels, data tables, modals, Catppuccin Mocha palette, and keymaps) using LugoTUI's Go View Builder DSL.
2. **Concurrent I/O & PTY Runtime:** `internal/tuihost/host.go`, `exec.go`, and `progress.go` run background tasks (`rt.StartTaskDebounced`, `rt.StartTaskNamed`), talk to `pacman`/`yay` over PTYs, and stream live output via `Program.Send`.
3. **Agent IPC Socket:** Supports headless verification (`--check`) and external JSON Lines socket integration (`--socket`).

---

## Keybindings

### Navigation & Search

| Key | Action |
|---|---|
| `/` or `Ctrl+F` | Focus search bar |
| Start typing | Search after a pause: 500 ms for one character, 350 ms for two, 250 ms for longer queries |
| `Enter` | Search immediately and focus results, or inspect the selected package |
| `Up` / `Down` / `j` / `k` | Navigate package list (triggers debounced card preview) |
| `Mouse Wheel` | Scroll package list with instant live details preview |
| `1` | Switch to **Search** tab |
| `2` | Check for updates with `yay -Qu`. If unavailable, show repository updates from `pacman -Qu` |
| `3` | Switch to **Installed** tab (`pacman -Qen` / `-Qem`) |
| `4` | Switch to **Orphans** tab (`pacman -Qtdq`) |

### Package Actions

| Key | Action |
|---|---|
| `Space` | Toggle mark (`[x]`) for batch operations |
| `i` / `F2` | Install selected or marked packages (`yay -S`) |
| `r` / `F3` | Remove selected or marked packages (`yay -Rns`) |
| `u` / `F4` | Upgrade package or trigger system update (`yay -Syu`) |
| `p` / `F6` | Toggle between Package Info and `PKGBUILD` viewer |
| `F7` / `Ctrl+W` | Open upstream project URL in browser (`xdg-open`) |
| `F8` | Clean package cache (`yay -Sc`) |
| `F9` | Remove orphan dependencies (`yay -Yc`) |
| `Ctrl+Q` | Quit PAKU |

---

## Development

```sh
make build      # Compile standalone binary (./paku)
make test       # Run complete test suite with race detector
make check-ui   # Headless UI layout and syntax validation
make install    # Install binary into ~/.local/bin/paku
```

---

## License

Distributed under the **[MIT License](LICENSE)**.
