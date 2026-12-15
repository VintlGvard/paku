package tuihost

import (
	"github.com/VintlGvard/LugoTUI/tui"
)

const (
	cBg       = "#1e1e2e"
	cSurface  = "#181825"
	cSurface1 = "#313244"
	cSurface2 = "#45475a"
	cFg       = "#cdd6f4"
	cMuted    = "#6c7086"
	cPrimary  = "#89b4fa"
	cCyan     = "#89dceb"
	cGreen    = "#a6e3a1"
	cYellow   = "#f9e2af"
	cRed      = "#f38ba8"
)

const (
	appVersion = "v1.3.0"

	defaultInspectorText = "Select a package to preview\nits details here.\n\n" +
		"↑ ↓    Browse packages\n" +
		"Space  Mark for batch\n" +
		"F6     View PKGBUILD"

	helpCheatsheetText = `=== PAKU HOTKEYS ===

Navigation & Views:
  Start typing to search automatically.
  Enter:        Search now and focus results
  [ / ]:        Previous / next repository page
  1 / F1:       Switch to Search View
  2:            Check for updates
  3:            Switch to Installed View (pacman -Qi)
  4:            Switch to Orphans View (pacman -Qtdi)
  Ctrl+F:       Global search
  /:            Filter this tab, Esc clears
  f:            Cycle Search / Installed filters
  c in Updates: Fresh check via checkupdates + yay
  Ctrl+R:       Refresh data
  Ctrl+P:       Recall submitted query in search box
  Escape:       Unfocus search / Close active modal

Package Actions:
  Enter in list: Inspect selected package (Info)
  Space:        Toggle package mark (multi-select)
  F2:           Install selected or all marked packages
  F3:           Remove selected or marked packages (-R)
  Ctrl+X:       Also remove unused dependencies (-Rs)
  Ctrl+D:       Clear all marks
  e:            Keep dependency as explicitly installed
  l:            List files of installed package
  y / Alt+y:    Copy name / install command
  Alt+w / Alt+c: Copy URL / inspector text
  F4 / Ctrl+U:  Full system upgrade (yay -Syu)
  F5:           View Package Info
  F6 / Ctrl+P:  View PKGBUILD with syntax/line numbers
  F7 / Ctrl+W:  Open upstream website in default browser
  F8:           Clean package cache (yay -Sc)
  F9:           Remove orphan dependencies (yay -Yc)

Inspector:
  Enter / F5:   Focus package details
  v:            Toggle raw metadata
  [ / ]:        Choose a dependency
  d:            Inspect chosen dependency
  Backspace:    Return to parent package
  / in PKGBUILD: Find text, Enter to submit
  n / Alt+n:    Next / previous matching line
  Esc:          Back to parent or package list

General:
  ?:            Toggle this Help Cheatsheet
  Ctrl+Q / Ctrl+C: Quit when idle
  Esc twice: Interrupt a running transaction
  F12 twice: Force stop only after 5s following interrupt
  Esc after completion: Close console`
)

func pakuTheme() tui.Theme {
	return tui.Theme{
		Foreground:      cFg,
		Background:      cBg,
		FocusForeground: cCyan,
	}
}

func span(text, fg string, bold bool) map[string]any {
	m := map[string]any{
		"text": text,
		"fg":   fg,
	}
	if bold {
		m["bold"] = true
	}
	return m
}

func tableColumns() []tui.TableColumn {
	return []tui.TableColumn{
		{Title: "Repo", Width: 8},
		{Title: "Package Name", Width: 24},
		{Title: "Version", Width: 18},
		{Title: "Status", Width: 12},
		{Title: "Votes/Pop", Width: 12, Align: "right"},
	}
}
