package tuihost

import (
	"fmt"

	"github.com/VintlGvard/LugoTUI/tui"
)

// Keep a widget per tab so LugoTUI owns each cursor and scroll offset.
type tabState struct {
	name, filter, scope string
}

func (r *Runner) tableID() string {
	if r.activeMode == "search" {
		return "pkg_table"
	}
	return r.activeMode + "_table"
}

func (r *Runner) activate(rt *tui.Runtime, mode string) {
	old := r.tableID()
	name := r.selectedPkg
	if name == "" {
		name = r.restore
	}
	r.tabs[r.activeMode] = tabState{name, r.filter, r.scope}
	r.activeMode = mode
	newID := r.tableID()
	if old != newID {
		_ = rt.Patch(old, map[string]any{"hidden": true})
		_ = rt.Patch(newID, map[string]any{"hidden": false})
		for _, id := range []string{"search_box", "filter_box"} {
			_ = rt.Patch(id, map[string]any{"nav_down": newID})
		}
		for _, id := range []string{"btn_install", "btn_upgrade_pkg", "btn_remove", "btn_info", "inspector_viewport"} {
			_ = rt.Patch(id, map[string]any{"nav_left": newID})
		}
	}
	r.pin = false
	saved := r.tabs[mode]
	r.restore = saved.name
	r.filter, r.scope = saved.filter, saved.scope
	_ = rt.Set("local_filter", r.filter)
	r.showInput(rt)
	r.detailOpen = false
	r.layoutPanels(rt)
	updateTabStyles(rt, mode)
}

func (r *Runner) showInput(rt *tui.Runtime) {
	local := r.activeMode != "search" || r.filter != ""
	placeholder := "Filter this list…"
	if r.activeMode != "search" {
		placeholder = "Filter " + r.activeMode + "…"
	}
	_ = rt.Patch("filter_box", map[string]any{"hidden": !local, "placeholder": placeholder})
	_ = rt.Patch("search_box", map[string]any{"hidden": local})
	input := "search_box"
	if local {
		input = "filter_box"
	}
	_ = rt.Patch(r.tableID(), map[string]any{"nav_up": input})
	for _, id := range []string{"tab_search", "tab_updates", "tab_installed", "tab_orphans", "btn_help_toggle"} {
		_ = rt.Patch(id, map[string]any{"nav_down": input})
	}
}

func (r *Runner) layoutPanels(rt *tui.Runtime) {
	w, h := rt.ViewportSize()
	narrow := w > 0 && w < 90
	_ = rt.Patch("table_panel", map[string]any{"hidden": narrow && r.detailOpen})
	_ = rt.Patch("inspector_panel", map[string]any{"hidden": narrow && !r.detailOpen})
	gap := 1
	if h > 0 && h < 24 {
		gap = 0
	}
	_ = rt.Patch("root", map[string]any{"gap": gap, "padding": gap})
	_ = rt.Patch("help_bar", map[string]any{"hidden": narrow})
	width := "70%"
	if narrow {
		width = "96%"
	}
	left := "15%"
	if narrow {
		left = "2%"
	}
	_ = rt.Patch("confirm_modal", map[string]any{"width": width, "left": left, "top": "5%", "height": "90%"})
	if narrow && !r.detailOpen && rt.Focus() == "inspector_viewport" {
		_ = rt.SetFocus(r.tableID())
	}
}

func (r *Runner) openInspector(rt *tui.Runtime) {
	if r.selectedPkg == "" {
		return
	}
	r.detailOpen = true
	r.layoutPanels(rt)
	_ = rt.SetFocus("inspector_viewport")
}

func (r *Runner) listFocus(rt *tui.Runtime) {
	r.detailOpen = false
	r.layoutPanels(rt)
	_ = rt.SetFocus(r.tableID())
}

func (r *Runner) filterHint(rt *tui.Runtime) {
	hint := "/ Filter · f Scope"
	if r.activeMode == "updates" {
		hint = "/ Filter · c Check"
	}
	if r.activeMode == "orphans" {
		hint = "/ Filter · e Keep"
	}
	if r.filter != "" || r.scope != "" {
		scope := r.scope
		if scope == "" {
			scope = "all"
		}
		hint = fmt.Sprintf("%s · %d/%d", scope, r.matchCount, len(r.all))
	}
	_ = rt.Patch("filter_hint", map[string]any{"text": hint})
}

func (r *Runner) resize(rt *tui.Runtime) {
	r.layoutPanels(rt)
	if len(r.all) > 0 {
		r.renderRows(rt)
	}
}
