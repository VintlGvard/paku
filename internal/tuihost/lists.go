package tuihost

import (
	"context"
	"fmt"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/service"
)

func (r *Runner) resetListSelection(rt *tui.Runtime, activeTab, panelTitle, viewportText, statusMsg, badge, badgeFG string) {
	rt.CancelTaskNamed(r.activeMode)
	r.resetFilter(rt)
	r.all = nil
	r.visible = nil
	updateTabStyles(rt, activeTab)
	r.activeMode = activeTab
	_ = rt.Patch("table_panel", map[string]any{"title": panelTitle})
	r.clearResults(rt, viewportText)
	setBusy(rt, activeTab != "search")
	setStatus(rt, statusMsg, badge, badgeFG)
}

func (r *Runner) clearResults(rt *tui.Runtime, viewportText string) {
	rt.CancelTaskNamed("info")
	r.current = service.PackageRow{}
	rt.CancelTaskNamed("pkgbuild")
	rt.CancelTaskNamed("files")
	r.pkgURL = ""
	r.selectedPkg = ""
	r.selectedStatus = "-"
	_ = rt.Patch("pkg_table", map[string]any{"rows": []any{}})
	r.updateActionButtons(rt)
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": viewportText, "show_line_numbers": false})
}

func (r *Runner) loadUpdatesMode(rt *tui.Runtime) error {
	r.resetListSelection(rt, "updates", " Pending Updates ", "Checking for updates...\nPlease wait...", "Checking for updates...", "CHECKING", cYellow)
	if r.cfg.TestMode {
		mockUpdates := []service.PackageRow{
			{Repo: "extra", Name: "neovim", Installed: "0.10.2-1", Ver: "0.10.3-1", Status: "pending", Stats: "-"},
			{Repo: "aur", Name: "visual-studio-code-bin", Installed: "1.95.1-1", Ver: "1.95.2-1", Status: "pending", Stats: "+1450 48.2"},
			{Repo: "aur", Name: "hyprland-git", Installed: "0.45.0.r20-1", Ver: "0.45.0.r25-1", Status: "pending", Stats: "+820 22.5"},
			{Repo: "aur", Name: "waybar-hyprland-git", Installed: "0.10.4.r15-1", Ver: "0.10.5-1", Status: "pending", Stats: "+410 12.1"},
		}
		r.onUpdatesDone(rt, map[string]any{"rows": rowsToAny(mockUpdates)})
		return nil
	}
	_, err := rt.StartTaskNamed("updates", "updates_done", func(ctx context.Context) (map[string]any, error) {
		rows, repoOnly, err := r.mgr.ListUpdates(ctx)
		if err != nil {
			return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
		}
		return map[string]any{"rows": rowsToAny(rows), "repoOnly": repoOnly}, nil
	})
	return err
}

func (r *Runner) loadInstalledMode(rt *tui.Runtime) error {
	r.resetListSelection(rt, "installed", " Installed Packages (pacman -Q) ", "Loading installed packages...\nPlease wait...", "Loading installed packages...", "LOADING", cGreen)
	if r.cfg.TestMode {
		mockInstalled := []service.PackageRow{
			{Repo: "extra", Name: "neovim", Ver: "0.10.2-1", Status: "installed", Stats: "-"},
			{Repo: "extra", Name: "ripgrep", Ver: "14.1.0-1", Status: "installed", Stats: "-"},
			{Repo: "extra", Name: "alacritty", Ver: "0.13.2-1", Status: "installed", Stats: "-"},
			{Repo: "aur", Name: "yay", Ver: "12.4.2-1", Status: "installed", Stats: "+3200 89.0"},
		}
		for i := range mockInstalled {
			mockInstalled[i].Reason = "explicit"
		}
		mockInstalled[2].Reason = "dependency"
		mockInstalled[3].Repo = "foreign"
		r.onInstalledDone(rt, map[string]any{"rows": rowsToAny(mockInstalled)})
		return nil
	}
	_, err := rt.StartTaskNamed("installed", "installed_done", func(ctx context.Context) (map[string]any, error) {
		rows, err := r.mgr.ListInstalled(ctx)
		if err != nil {
			return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
		}
		return map[string]any{"rows": rowsToAny(rows), "count": len(rows)}, nil
	})
	return err
}

func (r *Runner) loadOrphansMode(rt *tui.Runtime) error {
	r.resetListSelection(rt, "orphans", " Orphan Dependencies (pacman -Qtd) ", "Checking orphan packages...\nPlease wait...", "Checking orphan packages...", "ORPHANS", cRed)
	if r.cfg.TestMode {
		mockOrphans := []service.PackageRow{
			{Repo: "orphan", Name: "libunwind", Ver: "1.8.1-1", Status: "unneeded", Stats: "-"},
		}
		r.onOrphansDone(rt, map[string]any{"rows": rowsToAny(mockOrphans)})
		return nil
	}
	_, err := rt.StartTaskNamed("orphans", "orphans_done", func(ctx context.Context) (map[string]any, error) {
		rows, err := r.mgr.ListOrphans(ctx)
		if err != nil {
			return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
		}
		return map[string]any{"rows": rowsToAny(rows), "count": len(rows)}, nil
	})
	return err
}

func demoRows() []service.PackageRow {
	return []service.PackageRow{
		{Repo: "extra", Name: "neovim", Ver: "0.10.2-1", Status: "installed", Stats: "-"},
		{Repo: "extra", Name: "ripgrep", Ver: "14.1.0-1", Status: "installed", Stats: "-"},
		{Repo: "aur", Name: "visual-studio-code-bin", Ver: "1.95.1-1", Status: "-", Stats: "+1450 48.2"},
		{Repo: "aur", Name: "hyprland-git", Ver: "0.45.0.r20-1", Status: "-", Stats: "+820 22.5"},
		{Repo: "aur", Name: "waybar-hyprland-git", Ver: "0.10.4.r15-1", Status: "-", Stats: "+410 12.1"},
		{Repo: "extra", Name: "alacritty", Ver: "0.13.2-1", Status: "installed", Stats: "-"},
		{Repo: "extra", Name: "fastfetch", Ver: "2.28.0-1", Status: "-", Stats: "-"},
		{Repo: "aur", Name: "yay", Ver: "12.4.2-1", Status: "installed", Stats: "+3200 89.0"},
		{Repo: "extra", Name: "starship", Ver: "1.21.1-1", Status: "installed", Stats: "-"},
		{Repo: "aur", Name: "spotify", Ver: "1.2.48-1", Status: "-", Stats: "+950 15.3"},
	}
}
func (r *Runner) loadTestRows(rt *tui.Runtime) error {
	rows := demoRows()
	_ = rt.Patch("table_panel", map[string]any{"title": " Packages (Test Simulation Mode) "})
	setBusy(rt, false)
	r.acceptRows(rt, rowsToAny(rows))
	setStatus(rt, "Demo · no system changes", "TEST", cYellow)

	return nil
}

func (r *Runner) onUpdatesDone(rt *tui.Runtime, payload any) {
	if r.activeMode != "updates" {
		return
	}
	setBusy(rt, false)
	if errMsg := payloadString(payload, "error", ""); errMsg != "" {
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "Could not check updates: " + errMsg + "\nSelect Updates to retry."})
		setStatus(rt, "Update check failed", "ERROR", cRed)
		return
	}
	rows, ok := payloadSlice(payload, "rows")
	if !ok {
		setStatus(rt, "Failed to load updates", "ERROR", cRed)
		return
	}
	repoOnly := payloadBool(payload, "repoOnly", false)
	if repoOnly {
		_ = rt.Patch("table_panel", map[string]any{"title": " Repo Updates · AUR unavailable "})
	}
	r.acceptRows(rt, rows)
	if len(rows) > 0 {
		setStatus(rt, fmt.Sprintf("%d updates pending", len(rows)), "UPDATES", cYellow)
		if isAllModalsHidden(rt) {
			_ = rt.SetFocus("pkg_table")
		}
		return
	}
	r.selectedPkg = ""
	r.selectedStatus = "-"
	r.updateActionButtons(rt)
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	if repoOnly {
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "No repository updates.\nAUR check unavailable.\nSelect Updates to retry."})
		setStatus(rt, "AUR unavailable", "PARTIAL", cYellow)
		return
	}
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "No updates found in current databases.", "show_line_numbers": false})
	setStatus(rt, "No updates found in current databases", "CHECKED", cGreen)
}

func (r *Runner) onInstalledDone(rt *tui.Runtime, payload any) {
	if r.activeMode != "installed" {
		return
	}
	setBusy(rt, false)
	if errMsg := payloadString(payload, "error", ""); errMsg != "" {
		setStatus(rt, "Failed to load installed: "+errMsg, "ERROR", cRed)
		return
	}
	rows, ok := payloadSlice(payload, "rows")
	if !ok {
		return
	}
	r.acceptRows(rt, rows)
	if len(rows) > 0 && isAllModalsHidden(rt) {
		_ = rt.SetFocus("pkg_table")
	}
	if len(rows) == 0 {
		r.selectedPkg = ""
		r.selectedStatus = "-"
		r.updateActionButtons(rt)
	}
	setStatus(rt, fmt.Sprintf("Total installed: %d", len(rows)), "INSTALLED", cGreen)
}

func (r *Runner) onOrphansDone(rt *tui.Runtime, payload any) {
	if r.activeMode != "orphans" {
		return
	}
	setBusy(rt, false)
	if errMsg := payloadString(payload, "error", ""); errMsg != "" {
		setStatus(rt, "Failed to load orphans: "+errMsg, "ERROR", cRed)
		return
	}
	rows, ok := payloadSlice(payload, "rows")
	if !ok {
		return
	}
	r.acceptRows(rt, rows)
	if len(rows) > 0 {
		if isAllModalsHidden(rt) {
			_ = rt.SetFocus("pkg_table")
		}
		setStatus(rt, fmt.Sprintf("%d orphan packages found", len(rows)), "ORPHANS", cRed)
		return
	}
	r.selectedPkg = ""
	r.selectedStatus = "-"
	r.updateActionButtons(rt)
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "No orphan packages found on system.", "show_line_numbers": false})
	setStatus(rt, "No orphan packages", "ORPHANS", cGreen)
}
