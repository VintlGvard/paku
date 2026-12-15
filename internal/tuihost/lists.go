package tuihost

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/pacman"
	"github.com/VintlGvard/paku/internal/service"
)

func (r *Runner) resetListSelection(rt *tui.Runtime, activeTab, panelTitle, viewportText, statusMsg, badge, badgeFG string) {
	rt.CancelTaskNamed(r.activeMode)
	r.activate(rt, activeTab)
	r.all = nil
	r.visible = nil
	_ = rt.Patch("table_panel", map[string]any{"title": panelTitle})
	r.clearResults(rt, viewportText)
	setBusy(rt, activeTab != "search")
	setStatus(rt, statusMsg, badge, badgeFG)
}

func (r *Runner) clearResults(rt *tui.Runtime, viewportText string) {
	r.resetDetails(rt)
	rt.CancelTaskNamed("info")
	r.current = service.PackageRow{}
	rt.CancelTaskNamed("pkgbuild")
	rt.CancelTaskNamed("files")
	r.pkgURL = ""
	r.selectedPkg = ""
	r.selectedStatus = pacman.Available
	if r.restore == "" {
		_ = rt.Patch(r.tableID(), map[string]any{"rows": []any{}, "hidden": false})
	} else {
		_ = rt.Patch(r.tableID(), map[string]any{"hidden": true})
	}
	r.updateActionButtons(rt)
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": viewportText, "show_line_numbers": false})
}

func (r *Runner) loadUpdatesMode(rt *tui.Runtime) error { return r.checkUpdates(rt, false) }
func (r *Runner) checkUpdates(rt *tui.Runtime, fresh bool) error {
	if fresh && !r.cfg.TestMode {
		if _, err := exec.LookPath("checkupdates"); err != nil {
			setStatus(rt, "Install pacman-contrib for checkupdates", "UNAVAILABLE", cYellow)
			_ = rt.Patch("table_panel", map[string]any{"title": " Updates · checkupdates unavailable "})
			return nil
		}
	}
	r.resetListSelection(rt, "updates", " Pending Updates ", "Checking for updates...\nPlease wait...", "Checking for updates...", "CHECKING", cYellow)
	if r.cfg.TestMode {
		mockUpdates := []service.PackageRow{
			{Repo: "extra", Name: "neovim", Installed: "0.10.2-1", Ver: "0.10.3-1", Status: pacman.Update, Stats: "-"},
			{Repo: "aur", Name: "visual-studio-code-bin", Installed: "1.95.1-1", Ver: "1.95.2-1", Status: pacman.Update, Stats: "+1450 48.2"},
			{Repo: "aur", Name: "hyprland-git", Installed: "0.45.0.r20-1", Ver: "0.45.0.r25-1", Status: pacman.Update, Stats: "+820 22.5"},
			{Repo: "aur", Name: "waybar-hyprland-git", Installed: "0.10.4.r15-1", Ver: "0.10.5-1", Status: pacman.Update, Stats: "+410 12.1"},
		}
		r.onUpdatesDone(rt, map[string]any{"rows": rowsToAny(mockUpdates)})
		return nil
	}
	_, err := rt.StartTaskNamed("updates", "updates_done", func(ctx context.Context) (map[string]any, error) {
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		query := r.mgr.ListUpdates
		if fresh {
			query = r.mgr.FreshUpdates
		}
		rows, repoOnly, err := query(ctx)
		if err != nil {
			return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
		}
		return map[string]any{"rows": rowsToAny(rows), "repoOnly": repoOnly, "fresh": fresh}, nil
	})
	return err
}

func (r *Runner) loadInstalledMode(rt *tui.Runtime) error {
	r.resetListSelection(rt, "installed", " Installed Packages (pacman -Qi) ", "Loading installed packages...\nPlease wait...", "Loading installed packages...", "LOADING", cGreen)
	if r.cfg.TestMode {
		mockInstalled := []service.PackageRow{
			{Repo: "extra", Name: "neovim", Ver: "0.10.2-1", Status: pacman.Installed, Stats: "-"},
			{Repo: "extra", Name: "ripgrep", Ver: "14.1.0-1", Status: pacman.Installed, Stats: "-"},
			{Repo: "extra", Name: "alacritty", Ver: "0.13.2-1", Status: pacman.Installed, Stats: "-"},
			{Repo: "aur", Name: "yay", Ver: "12.4.2-1", Status: pacman.Installed, Stats: "+3200 89.0"},
		}
		for i := range mockInstalled {
			mockInstalled[i].Size = "42.10 MiB"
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
	r.resetListSelection(rt, "orphans", " Orphan Dependencies (pacman -Qtdi) ", "Checking orphan packages...\nPlease wait...", "Checking orphan packages...", "ORPHANS", cRed)
	if r.cfg.TestMode {
		mockOrphans := []service.PackageRow{
			{Repo: "orphan", Name: "libunwind", Size: "512.00 KiB", Ver: "1.8.1-1", Status: pacman.Orphan, Stats: "-"},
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
		{Repo: "extra", Name: "neovim", Ver: "0.10.2-1", Status: pacman.Installed, Stats: "-"},
		{Repo: "extra", Name: "ripgrep", Ver: "14.1.0-1", Status: pacman.Installed, Stats: "-"},
		{Repo: "aur", Name: "visual-studio-code-bin", Ver: "1.95.1-1", Status: pacman.Available, Stats: "+1450 48.2"},
		{Repo: "aur", Name: "hyprland-git", Ver: "0.45.0.r20-1", Status: pacman.Available, Stats: "+820 22.5"},
		{Repo: "aur", Name: "waybar-hyprland-git", Ver: "0.10.4.r15-1", Status: pacman.Available, Stats: "+410 12.1"},
		{Repo: "extra", Name: "alacritty", Ver: "0.13.2-1", Status: pacman.Installed, Stats: "-"},
		{Repo: "extra", Name: "fastfetch", Ver: "2.28.0-1", Status: pacman.Available, Stats: "-"},
		{Repo: "aur", Name: "yay", Ver: "12.4.2-1", Status: pacman.Installed, Stats: "+3200 89.0"},
		{Repo: "extra", Name: "starship", Ver: "1.21.1-1", Status: pacman.Installed, Stats: "-"},
		{Repo: "aur", Name: "spotify", Ver: "1.2.48-1", Status: pacman.Available, Stats: "+950 15.3"},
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

func (r *Runner) focusLoadedList(rt *tui.Runtime) {
	if isAllModalsHidden(rt) && !(rt.Focus() == "filter_box" && r.filter != "") {
		_ = rt.SetFocus(r.tableID())
	}
}

func (r *Runner) onUpdatesDone(rt *tui.Runtime, payload any) {
	if r.activeMode != "updates" {
		return
	}
	setBusy(rt, false)
	if errMsg := payloadString(payload, "error", ""); errMsg != "" {
		r.restore = ""
		r.clearResults(rt, errMsg)
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "Could not check updates: " + errMsg + "\nSelect Updates to retry."})
		_ = rt.Patch("table_panel", map[string]any{"title": " Update check failed · 2 to retry "})
		setStatus(rt, "Update check failed", "ERROR", cRed)
		return
	}
	rows, ok := payloadSlice(payload, "rows")
	if !ok {
		setStatus(rt, "Failed to load updates", "ERROR", cRed)
		return
	}
	repoOnly := payloadBool(payload, "repoOnly", false)
	if payloadBool(payload, "fresh", false) {
		_ = rt.Patch("table_panel", map[string]any{"title": " Updates · checkupdates + AUR "})
	}
	if repoOnly {
		_ = rt.Patch("table_panel", map[string]any{"title": " Repo Updates · AUR unavailable "})
	}
	r.acceptRows(rt, rows)
	if limit := r.mgr.AURRateLimit(); repoOnly && limit != nil {
		setStatus(rt, fmt.Sprintf("%d repo updates · %s", len(rows), limit), "PARTIAL", cYellow)
		if len(rows) == 0 {
			_ = rt.Patch("inspector_viewport", map[string]any{"text": "No repository updates.\n" + limit.Error()})
		} else {
			r.focusLoadedList(rt)
		}
		return
	}
	if len(rows) > 0 {
		setStatus(rt, fmt.Sprintf("%d updates pending", len(rows)), "UPDATES", cYellow)
		r.focusLoadedList(rt)
		return
	}
	r.selectedPkg = ""
	r.selectedStatus = pacman.Available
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
		r.restore = ""
		r.clearResults(rt, errMsg)
		setStatus(rt, "Failed to load installed: "+errMsg, "ERROR", cRed)
		return
	}
	rows, ok := payloadSlice(payload, "rows")
	if !ok {
		return
	}
	r.acceptRows(rt, rows)
	if len(rows) > 0 {
		r.focusLoadedList(rt)
	}
	if len(rows) == 0 {
		r.selectedPkg = ""
		r.selectedStatus = pacman.Available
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
		r.restore = ""
		r.clearResults(rt, errMsg)
		setStatus(rt, "Failed to load orphans: "+errMsg, "ERROR", cRed)
		return
	}
	rows, ok := payloadSlice(payload, "rows")
	if !ok {
		return
	}
	r.acceptRows(rt, rows)
	if len(rows) > 0 {
		r.focusLoadedList(rt)
		setStatus(rt, fmt.Sprintf("%d orphan packages found", len(rows)), "ORPHANS", cRed)
		return
	}
	r.selectedPkg = ""
	r.selectedStatus = pacman.Available
	r.updateActionButtons(rt)
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "No orphan packages found on system.", "show_line_numbers": false})
	setStatus(rt, "No orphan packages", "ORPHANS", cGreen)
}
