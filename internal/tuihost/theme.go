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
	appVersion = "v1.1.0"

	defaultInspectorText = "Select a package in table to inspect info or PKGBUILD.\n\n" +
		"Shortcuts:\n" +
		"  Space:   Mark package for batch operations\n" +
		"  i / F2:  Install selected / marked\n" +
		"  r / F3:  Remove selected / marked\n" +
		"  u / F4:  Full system upgrade\n" +
		"  Arrows:  Full 2D navigation"

	helpCheatsheetText = `=== PAKU HOTKEYS ===

Navigation & Views:
  1 / F1:       Switch to Search View
  2:            Switch to Updates View (yay -Qu)
  3:            Switch to Installed View (pacman -Q)
  4:            Switch to Orphans View (pacman -Qtdq)
  Ctrl+F / /:   Focus Search Input
  Escape:       Unfocus search / Close active modal

Package Actions:
  Enter:        Inspect selected package (Info)
  Space:        Toggle package mark (multi-select)
  F2:           Install selected or all marked packages
  F3:           Remove selected or all marked packages
  F4 / Ctrl+U:  Full system upgrade (yay -Syu)
  F5:           View Package Info
  F6 / Ctrl+P:  View PKGBUILD with syntax/line numbers
  F7 / Ctrl+W:  Open upstream website in default browser
  F8:           Clean package cache (yay -Sc)
  F9:           Remove orphan dependencies (yay -Yc)

General:
  ?:            Toggle this Help Cheatsheet
  Ctrl+Q / Ctrl+C: Quit PAKU`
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
		{Title: "Repo", Width: 10},
		{Title: "Package Name", Width: 24},
		{Title: "Version", Width: 18},
		{Title: "Status", Width: 12},
		{Title: "Votes/Pop", Width: 12, Align: "right"},
	}
}
