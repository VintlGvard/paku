# PAKU

**Find, inspect and manage Arch Linux packages in the terminal.** Search the repositories and AUR together, inspect a PKGBUILD, then answer the package manager's own prompts without leaving the interface.

Built with Go and [LugoTUI](https://github.com/VintlGvard/LugoTUI). Package transactions use `yay`. Run PAKU as your normal user.

## Getting started

Install `pacman` (including `vercmp`), `yay`, Go 1.27.1 or later and Make. From this checkout run

```sh
make install                  # ~/.local/bin/paku
paku --demo                   # simulate transactions without changing packages
paku                          # open the browser
paku neovim                   # search for a package
paku --owns /usr/bin/bash     # look up the owner and search for it
paku --updates                # also --installed and --orphans
```

Add `~/.local/bin` to PATH if needed. For Linux x86-64, download `paku-linux-amd64` and `SHA256SUMS` from [GitHub Releases](https://github.com/VintlGvard/paku/releases/latest). Run `sha256sum -c SHA256SUMS` in the download directory before installing with `install -Dm755 paku-linux-amd64 ~/.local/bin/paku`.

## CLI

PAKU handles `--tui`, `--demo`, `--test`, `--check`, `--socket PATH`, the entry points above, `--paku-version` and `--paku-help`. Other leading flags go directly to yay with their original arguments, terminal streams and exit code.

```sh
paku -Syu
paku -S --needed ripgrep
paku -R example
paku --tui -- test            # literal query
```

## Navigation

| Key | Action |
|---|---|
| Ctrl+F | Global search across repositories and AUR |
| [ / ] in table | Previous / next catalog page |
| Enter | Submit search immediately or inspect a table row |
| ↑ ↓ / j k | Browse results |
| 1–4 in table or Alt+1–4 | Search, Updates, Installed, Orphans |
| / in table | Filter the current list locally |
| f | Cycle source or installation filters in Search and Installed |
| Esc | Clear a filter, leave the input or dismiss a dialog |
| Ctrl+P in search | Recall a submitted query from this session |
| Ctrl+R | Clear cached data and reload the current view |
| ? | Show help |
| Ctrl+Q / Ctrl+C | Quit while idle |

With an empty search, PAKU lists repository and AUR packages alphabetically, 200 per page. The first configured repository wins when names overlap. Press Enter to browse, then `[` or `]` to change pages. `/` filters the whole catalog. Clear the query to return to the catalog.

In Updates, Installed and Orphans, the input filters only that tab. Press `/` from the table to focus it, Enter to browse matches, or Esc to clear. Ctrl+F switches to global search. Filtering does not limit a full system upgrade (F4) or orphan cleanup (F9).

Search waits 500 ms for one character (repositories only), 350 ms for two and 250 ms for longer queries. Enter skips the delay. Exact names rank first, followed by prefixes, hyphenated components, other name matches and description matches. Repository results can appear while AUR is pending. A warning identifies incomplete results. Very large responses show a preview with a total count. Refine the query to see omitted matches.

On first use PAKU downloads the [AUR metadata archive](https://aur.archlinux.org/packages-meta-v1.json.gz) (about 11 MB) and stores it in `$XDG_CACHE_HOME/paku/aur-v1.cache` (normally `~/.cache/paku/aur-v1.cache`). Searches and AUR previews use this local index. Press F5 for full details via yay. After four hours PAKU checks for changes on demand using the server's ETag. If refresh fails, the previous index stays available with a warning. Without a usable index, the catalog lists repositories and typed queries fall back to AUR RPC after 900 ms of inactivity or immediately on Enter.

After an AUR RPC rate limit (HTTP 429), PAKU pauses RPC searches and read-only yay queries in the current session for the server's `Retry-After` interval or five minutes by default. Indexed searches and local filters still work. Ctrl+R clears query results but respects the pause and the archive refresh interval.

Each tab remembers its filter, selected package and scroll position during the session. Below 90 columns, Enter opens the inspector in place of the list and Esc returns.

Installed includes dependencies and shows installed sizes when available. Orphans estimates the combined installed size of visible rows when all sizes are known. Actual space reclaimed can differ, and F9 still targets all orphans. `foreign` means missing from the configured sync databases and does not establish AUR origin. Updates uses `yay -Qu` with a `pacman -Qu` fallback. Press c in Updates for a fresh repository check with optional `checkupdates` from `pacman-contrib` and an AUR check with yay. The repository check uses a separate database. An unknown source stays unknown. If version comparison is unavailable, differing versions are labelled `different`.

## Inspect and act

| Key in table | Action |
|---|---|
| Space / Ctrl+D | Toggle a mark / clear all marks |
| F2 / i | Install or upgrade eligible targets with `yay -S --needed` |
| F3 / r | Remove selected packages with `yay -R` |
| Ctrl+X | Also remove unused dependencies with `yay -Rs` |
| F4 / u | Full system upgrade with `yay -Syu`, regardless of marks |
| F5 / F6 / F7 | Info, PKGBUILD, open upstream URL with xdg-open |
| l | Show installed files |
| e | Keep the highlighted dependency as explicitly installed |
| y / Alt+y | Copy name / install command |
| Alt+w / Alt+c | Copy upstream URL / inspector content |
| F8 / F9 | Clean cache / clean all orphans via yay |

In the inspector, press v to toggle raw metadata. Use [ and ] to select a dependency, d to inspect it and Backspace to return. In a PKGBUILD, press /, type a term and press Enter. Use n and Alt+n to move between matching lines.

Marks persist across tabs and take precedence over the cursor for batch installation and removal. Review the command and skipped packages before starting. Successful commands clear the submitted targets. Failure keeps the selection for review. Clipboard support depends on the system clipboard tools.

PAKU leaves transaction questions to yay and pacman. Read their dependency and removal summaries before answering. The console masks typed responses. Press Esc twice within four seconds to request an interrupt. If the process remains stuck after five seconds, pressing F12 twice forces it to stop. This can leave a transaction incomplete. Wait for the process to finish before closing the console. Successful output remains available until dismissed.

## Development

```sh
make build
make test                      # race detector
make check-ui                  # validate the widget tree
go vet ./...
go test -run '^$' -bench . -benchmem ./internal/...
```

The test suite includes simulated terminal screens and temporary package manager scripts. Live read-only checks require pacman and populated sync databases. Version integration checks require vercmp. Use `--socket PATH` for LugoTUI IPC.

[MIT license](LICENSE)
