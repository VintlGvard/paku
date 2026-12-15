package tuihost

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/service"
	"github.com/gdamore/tcell/v2"
)

type Config struct {
	SocketPath   string
	InitialQuery string
	CheckOnly    bool
	TestMode     bool
}

type Runner struct {
	mgr             *service.Manager
	cfg             Config
	mu              sync.Mutex
	program         *tui.Program
	activeCmd       *exec.Cmd
	activeStdin     io.WriteCloser
	activeCancel    context.CancelFunc
	activeRunning   bool
	testInputChan   chan string
	countdownCancel context.CancelFunc
	execRunning     atomic.Bool

	marked         map[string]bool
	pendingCmd     []string
	execLog        string
	tracker        execProgressTracker
	showPassword   bool
	inspectMode    string
	activeMode     string
	selectedPkg    string
	selectedStatus string
	pkgURL         string
	forceInspect   bool
}

func NewRunner(cfg Config) *Runner {
	return &Runner{
		mgr:         service.NewManager(),
		cfg:         cfg,
		marked:      make(map[string]bool),
		inspectMode: "info",
		activeMode:  "search",
	}
}

func (r *Runner) Run() error {
	if !r.cfg.CheckOnly && !r.cfg.TestMode {
		keepaliveCtx, keepaliveCancel := context.WithCancel(context.Background())
		defer keepaliveCancel()
		go func() {
			ticker := time.NewTicker(45 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-keepaliveCtx.Done():
					return
				case <-ticker.C:
					_ = exec.CommandContext(keepaliveCtx, "sudo", "-n", "-v").Run()
				}
			}
		}()
	}

	opts := []tui.Option{
		tui.WithView(buildRootView()),
		tui.WithInitialData(map[string]any{
			"search_query":    "",
			"sudo_password":   "",
			"exec_input_text": "",
		}),
		tui.WithHandlers(r.actions()),
		tui.WithOnEvent(r.handleEvent),
		tui.WithInputFilter(r.filterInput),
		tui.WithTheme(pakuTheme()),
		tui.WithReservedKeys(tui.ReservedKeys{Quit: []string{"Ctrl-Q", "Ctrl-C"}}),
		tui.WithOnReady(r.onReady),
	}
	if r.cfg.SocketPath != "" {
		opts = append(opts, tui.WithSocket(r.cfg.SocketPath))
	}
	if r.cfg.CheckOnly {
		opts = append(opts, tui.WithCheck())
	}

	p := tui.NewProgram(opts...)
	r.mu.Lock()
	r.program = p
	r.mu.Unlock()

	err := p.Run()
	r.stopAutoCloseCountdown()
	r.cancelActiveExec()
	return err
}

func (r *Runner) filterInput(ev tcell.Event) tcell.Event {
	key, ok := ev.(*tcell.EventKey)
	if !ok {
		return ev
	}
	// Intercept Escape while a package transaction is active so LugoTUI's built-in modal-hide does not detach the console.
	if key.Key() == tcell.KeyEscape && r.execRunning.Load() {
		return tcell.NewEventKey(tcell.KeyF10, 0, tcell.ModNone)
	}
	return ev
}

func (r *Runner) onReady(rt *tui.Runtime) {
	_ = rt.SetFocus("search_box")
	if r.cfg.TestMode {
		_ = r.loadTestRows(rt)
		return
	}
	if r.cfg.InitialQuery != "" {
		q := strings.TrimSpace(r.cfg.InitialQuery)
		r.cfg.InitialQuery = ""
		if q != "" {
			_ = rt.Set("search_query", q)
			r.startSearchTask(rt, q, 0)
		}
	}
}

func (r *Runner) handleEvent(rt *tui.Runtime, event tui.HostEvent) error {
	if event.Action == "focus" {
		if id, ok := event.Payload.(string); ok && id != "" {
			_ = rt.SetFocus(id)
		}
	}
	return nil
}

func (r *Runner) actions() map[string]tui.ActionHandler {
	return map[string]tui.ActionHandler{
		"mode_search": func(rt *tui.Runtime, _ any) error {
			r.switchToSearch(rt)
			return nil
		},
		"mode_updates": func(rt *tui.Runtime, _ any) error {
			return r.loadUpdatesMode(rt)
		},
		"mode_installed": func(rt *tui.Runtime, _ any) error {
			return r.loadInstalledMode(rt)
		},
		"mode_orphans": func(rt *tui.Runtime, _ any) error {
			return r.loadOrphansMode(rt)
		},
		"toggle_help": func(rt *tui.Runtime, _ any) error {
			r.toggleHelp(rt)
			return nil
		},
		"on_search_change": func(rt *tui.Runtime, payload any) error {
			r.onSearchInput(rt, payload, false)
			return nil
		},
		"on_search_submit": func(rt *tui.Runtime, payload any) error {
			r.onSearchInput(rt, payload, true)
			return nil
		},
		"on_pkg_select": func(rt *tui.Runtime, payload any) error {
			r.onPkgEvent(rt, payload, 0)
			return nil
		},
		"on_pkg_change": func(rt *tui.Runtime, payload any) error {
			r.onPkgEvent(rt, payload, 350*time.Millisecond)
			return nil
		},
		"toggle_mark": func(rt *tui.Runtime, _ any) error {
			r.toggleMark(rt)
			return nil
		},
		"show_info": func(rt *tui.Runtime, _ any) error {
			r.showInfo(rt)
			return nil
		},
		"toggle_pkgbuild": func(rt *tui.Runtime, _ any) error {
			r.togglePKGBUILD(rt)
			return nil
		},
		"open_website": func(rt *tui.Runtime, _ any) error {
			r.openWebsite(rt)
			return nil
		},
		"open_confirm_install": func(rt *tui.Runtime, _ any) error {
			r.openConfirmInstall(rt)
			return nil
		},
		"open_confirm_upgrade_pkg": func(rt *tui.Runtime, _ any) error {
			r.openConfirmTargets(rt, "Upgrade", []string{"yay", "-S", "--"})
			return nil
		},
		"open_confirm_remove": func(rt *tui.Runtime, _ any) error {
			r.openConfirmRemove(rt)
			return nil
		},
		"open_confirm_upgrade": func(rt *tui.Runtime, _ any) error {
			r.openConfirmDirect(rt, "Full System Upgrade (yay -Syu)", "Upgrading all official repo and AUR packages", []string{"yay", "-Syu"})
			return nil
		},
		"open_confirm_clean_cache": func(rt *tui.Runtime, _ any) error {
			r.openConfirmDirect(rt, "Clean Package Cache (yay -Sc)", "Removing uninstalled cached packages", []string{"yay", "-Sc"})
			return nil
		},
		"open_confirm_clean_orphans": func(rt *tui.Runtime, _ any) error {
			r.openConfirmDirect(rt, "Remove Orphan Dependencies (yay -Yc)", "Removing unneeded dependency packages", []string{"yay", "-Yc"})
			return nil
		},
		"toggle_password_visibility": func(rt *tui.Runtime, _ any) error {
			r.togglePasswordVisibility(rt)
			return nil
		},
		"close_confirm_modal": func(rt *tui.Runtime, _ any) error {
			_ = rt.Patch("confirm_modal", map[string]any{"hidden": true})
			rt.Emit("focus", "pkg_table")
			return nil
		},
		"execute_confirmed_action": func(rt *tui.Runtime, payload any) error {
			r.executeConfirmedAction(rt, payload)
			return nil
		},
		"cancel_exec": func(rt *tui.Runtime, _ any) error {
			r.cancelActiveExec()
			_ = rt.Patch("exec_status_text", map[string]any{"text": "Cancelling operation...", "fg": cYellow})
			return nil
		},
		"close_output_modal": func(rt *tui.Runtime, _ any) error {
			r.closeOutputModal(rt)
			return nil
		},
		"submit_exec_input": func(rt *tui.Runtime, payload any) error {
			r.submitExecInput(rt, payload)
			return nil
		},
		"send_prompt_yes": func(rt *tui.Runtime, _ any) error {
			r.writeExecStdin("y\n")
			_ = rt.SetFocus("exec_input")
			return nil
		},
		"send_prompt_no": func(rt *tui.Runtime, _ any) error {
			r.writeExecStdin("n\n")
			_ = rt.SetFocus("exec_input")
			return nil
		},
		"send_prompt_enter": func(rt *tui.Runtime, _ any) error {
			r.writeExecStdin("\n")
			_ = rt.SetFocus("exec_input")
			return nil
		},
		"focus_search": func(rt *tui.Runtime, _ any) error {
			_ = rt.SetFocus("search_box")
			return nil
		},
		"handle_escape": func(rt *tui.Runtime, _ any) error {
			_ = rt.SetFocus("pkg_table")
			return nil
		},
		"search_done": func(rt *tui.Runtime, payload any) error {
			r.onSearchDone(rt, payload)
			return nil
		},
		"updates_done": func(rt *tui.Runtime, payload any) error {
			r.onUpdatesDone(rt, payload)
			return nil
		},
		"installed_done": func(rt *tui.Runtime, payload any) error {
			r.onInstalledDone(rt, payload)
			return nil
		},
		"orphans_done": func(rt *tui.Runtime, payload any) error {
			r.onOrphansDone(rt, payload)
			return nil
		},
		"info_done": func(rt *tui.Runtime, payload any) error {
			r.onInfoDone(rt, payload)
			return nil
		},
		"pkgbuild_done": func(rt *tui.Runtime, payload any) error {
			r.onPKGBUILDDone(rt, payload)
			return nil
		},
		"on_sudo_status": func(rt *tui.Runtime, payload any) error {
			r.onSudoStatus(rt, payload)
			return nil
		},
		"on_exec_start": func(rt *tui.Runtime, payload any) error {
			r.onExecStart(rt, payload)
			return nil
		},
		"on_exec_chunk": func(rt *tui.Runtime, payload any) error {
			r.onExecChunk(rt, payload)
			return nil
		},
		"on_exec_progress": func(rt *tui.Runtime, payload any) error {
			r.onExecProgress(rt, payload)
			return nil
		},
		"on_exec_done": func(rt *tui.Runtime, payload any) error {
			r.onExecDone(rt, payload)
			return nil
		},
		"on_exec_countdown": func(rt *tui.Runtime, payload any) error {
			r.onExecCountdown(rt, payload)
			return nil
		},
		"auto_close_modal": func(rt *tui.Runtime, _ any) error {
			if !r.execRunning.Load() && !isNodeHidden(rt, "output_modal") {
				r.closeOutputModal(rt)
			}
			return nil
		},
	}
}

func isNodeHidden(rt *tui.Runtime, id string) bool {
	n := rt.Node(id)
	if n == nil {
		return true
	}
	h, _ := n.Props["hidden"].(bool)
	return h
}

func isAllModalsHidden(rt *tui.Runtime) bool {
	return isNodeHidden(rt, "confirm_modal") && isNodeHidden(rt, "output_modal") && isNodeHidden(rt, "help_modal")
}

func setBusy(rt *tui.Runtime, busy bool) {
	_ = rt.Patch("busy_spinner", map[string]any{"hidden": !busy})
}

func setStatus(rt *tui.Runtime, msg, badge, badgeFG string) {
	if msg == "" {
		msg = "Ready"
	}
	_ = rt.Patch("status_msg", map[string]any{"text": msg})
	if badge != "" {
		if badgeFG == "" {
			badgeFG = cGreen
		}
		_ = rt.Patch("status_badge", map[string]any{"text": badge, "fg": badgeFG})
	}
}

func updateTabStyles(rt *tui.Runtime, activeTab string) {
	tabs := []string{"search", "updates", "installed", "orphans"}
	for _, tab := range tabs {
		if tab == activeTab {
			_ = rt.Patch("tab_"+tab, map[string]any{"bg": cPrimary, "fg": cSurface, "bold": true})
		} else {
			_ = rt.Patch("tab_"+tab, map[string]any{"bg": cSurface1, "fg": cFg, "bold": false})
		}
	}
}

func updateActionButtons(rt *tui.Runtime, status string) {
	switch status {
	case "installed":
		_ = rt.Patch("btn_install", map[string]any{"hidden": true})
		_ = rt.Patch("btn_upgrade_pkg", map[string]any{"hidden": true})
		_ = rt.Patch("btn_remove", map[string]any{"hidden": false})
		_ = rt.Patch("pkg_table", map[string]any{"nav_right": "btn_remove"})
	case "pending", "update":
		_ = rt.Patch("btn_install", map[string]any{"hidden": true})
		_ = rt.Patch("btn_upgrade_pkg", map[string]any{"hidden": false})
		_ = rt.Patch("btn_remove", map[string]any{"hidden": false})
		_ = rt.Patch("pkg_table", map[string]any{"nav_right": "btn_upgrade_pkg"})
	case "unneeded", "orphan":
		_ = rt.Patch("btn_install", map[string]any{"hidden": true})
		_ = rt.Patch("btn_upgrade_pkg", map[string]any{"hidden": true})
		_ = rt.Patch("btn_remove", map[string]any{"hidden": false})
		_ = rt.Patch("pkg_table", map[string]any{"nav_right": "btn_remove"})
	default:
		_ = rt.Patch("btn_install", map[string]any{"hidden": false})
		_ = rt.Patch("btn_upgrade_pkg", map[string]any{"hidden": true})
		_ = rt.Patch("btn_remove", map[string]any{"hidden": true})
		_ = rt.Patch("pkg_table", map[string]any{"nav_right": "btn_install"})
	}
}

func (r *Runner) updateMarkedStatus(rt *tui.Runtime) {
	count := len(r.marked)
	if count > 0 {
		_ = rt.Patch("marked_badge", map[string]any{
			"text":   fmt.Sprintf(" %d marked ", count),
			"hidden": false,
			"bg":     cYellow,
			"fg":     cSurface,
			"bold":   true,
		})
	} else {
		_ = rt.Patch("marked_badge", map[string]any{
			"text":   "",
			"hidden": true,
		})
	}
}

func (r *Runner) switchToSearch(rt *tui.Runtime) {
	updateTabStyles(rt, "search")
	r.activeMode = "search"
	_ = rt.Patch("table_panel", map[string]any{"title": " Packages (Search) "})
	_ = rt.SetFocus("search_box")
	setStatus(rt, "Search mode active. Type query...", "SEARCH", cPrimary)
}

func (r *Runner) resetListSelection(rt *tui.Runtime, activeTab, panelTitle, viewportText, statusMsg, badge, badgeFG string) {
	rt.CancelTaskNamed("search")
	updateTabStyles(rt, activeTab)
	r.activeMode = activeTab
	r.selectedPkg = ""
	r.selectedStatus = "-"
	_ = rt.Patch("table_panel", map[string]any{"title": panelTitle})
	_ = rt.Patch("pkg_table", map[string]any{"rows": []any{}})
	updateActionButtons(rt, "-")
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": viewportText, "show_line_numbers": false})
	setBusy(rt, true)
	setStatus(rt, statusMsg, badge, badgeFG)
}

func (r *Runner) loadUpdatesMode(rt *tui.Runtime) error {
	r.resetListSelection(rt, "updates", " Pending Updates ", "Checking for updates...\nPlease wait...", "Checking for updates...", "CHECKING", cYellow)
	if r.cfg.TestMode {
		mockUpdates := []service.PackageRow{
			{Repo: "extra", Name: "neovim", Ver: "0.10.2-1 -> 0.10.3-1", Status: "pending", Stats: "-"},
			{Repo: "aur", Name: "visual-studio-code-bin", Ver: "1.95.1-1 -> 1.95.2-1", Status: "pending", Stats: "+1450 48.2"},
			{Repo: "aur", Name: "hyprland-git", Ver: "0.45.0.r20-1 -> 0.45.0.r25-1", Status: "pending", Stats: "+820 22.5"},
			{Repo: "aur", Name: "waybar-hyprland-git", Ver: "0.10.4.r15-1 -> 0.10.5-1", Status: "pending", Stats: "+410 12.1"},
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
		r.onInstalledDone(rt, map[string]any{"rows": rowsToAny(mockInstalled)})
		return nil
	}
	_, err := rt.StartTask("installed_done", func(ctx context.Context) (map[string]any, error) {
		rows, err := r.mgr.ListInstalled(ctx)
		if err != nil {
			return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
		}
		return map[string]any{"rows": rowsToAny(rows), "count": len(rows)}, nil
	})
	return err
}

func (r *Runner) loadOrphansMode(rt *tui.Runtime) error {
	r.resetListSelection(rt, "orphans", " Orphan Dependencies (pacman -Qtdq) ", "Checking orphan packages...\nPlease wait...", "Checking orphan packages...", "ORPHANS", cRed)
	if r.cfg.TestMode {
		mockOrphans := []service.PackageRow{
			{Repo: "orphan", Name: "libunwind", Ver: "1.8.1-1", Status: "unneeded", Stats: "-"},
		}
		r.onOrphansDone(rt, map[string]any{"rows": rowsToAny(mockOrphans)})
		return nil
	}
	_, err := rt.StartTask("orphans_done", func(ctx context.Context) (map[string]any, error) {
		rows, err := r.mgr.ListOrphans(ctx)
		if err != nil {
			return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
		}
		return map[string]any{"rows": rowsToAny(rows), "count": len(rows)}, nil
	})
	return err
}

func (r *Runner) loadTestRows(rt *tui.Runtime) error {
	rows := []service.PackageRow{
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
	_ = rt.Patch("table_panel", map[string]any{"title": " Packages (Test Simulation Mode) "})
	_ = rt.Patch("pkg_table", map[string]any{"rows": rowsToAny(rows)})
	setStatus(rt, "PAKU Test Mode. F2 to simulate install with progress bar", "TEST", cYellow)
	r.syncSelectedPkg(rt, rowsToAny(rows))
	return nil
}

func (r *Runner) onSearchInput(rt *tui.Runtime, payload any, submit bool) {
	q := strings.TrimSpace(payloadString(payload, "value", rt.String("search_query")))
	if submit && q == "" {
		return
	}
	if q == "" {
		rt.CancelTaskNamed("info")
		rt.CancelTaskNamed("pkgbuild")
		r.pkgURL = ""
		r.resetListSelection(rt, "search", " Packages (Search) ", defaultInspectorText, "Ready", "READY", cGreen)
		setBusy(rt, false)
		return
	}
	if r.activeMode != "search" {
		r.switchToSearch(rt)
	}
	if submit {
		r.startSearchTask(rt, q, 0)
		_ = rt.SetFocus("pkg_table")
		return
	}
	delay := 250 * time.Millisecond
	switch utf8.RuneCountInString(q) {
	case 1:
		delay = 500 * time.Millisecond
	case 2:
		delay = 350 * time.Millisecond
	}
	r.startSearchTask(rt, q, delay)
}

func (r *Runner) startSearchTask(rt *tui.Runtime, query string, delay time.Duration) {
	setBusy(rt, true)
	setStatus(rt, "Searching: "+query, "SEARCHING", cCyan)
	_, err := rt.StartTaskDebounced("search", delay, "search_done", func(ctx context.Context) (map[string]any, error) {
		rows, err := r.mgr.Search(ctx, query, func(repoRows []service.PackageRow) {
			if ctx.Err() != nil {
				return
			}
			r.sendAction("search_done", searchResults(query, repoRows, true))
		})
		if err != nil {
			return map[string]any{"rows": []any{}, "count": 0, "query": query, "error": err.Error()}, nil
		}
		return searchResults(query, rows, false), nil
	})
	if err != nil {
		r.onSearchDone(rt, map[string]any{"query": query, "error": err.Error()})
	}
}

func searchResults(query string, rows []service.PackageRow, partial bool) map[string]any {
	const tableBudgetBytes = 1000 * 1024
	const previewLimit = 1000
	total := len(rows)
	size := 0
	for i, row := range rows {
		size += len(`["","","","",""],`) + len(row.Repo) + len(row.Name) + len(row.Ver) + len(row.Status) + len(row.Stats)
		if size > tableBudgetBytes {
			rows = rows[:min(previewLimit, i)]
			break
		}
	}
	return map[string]any{"rows": rowsToAny(rows), "count": total, "query": query, "partial": partial}
}

func (r *Runner) onPkgEvent(rt *tui.Runtime, payload any, delay time.Duration) {
	m, _ := payload.(map[string]any)
	if m == nil {
		return
	}
	_, name, _, status, ok := extractRow(m["value"])
	if !ok {
		return
	}
	r.inspectPkg(rt, name, status, delay)
}

func (r *Runner) inspectPkg(rt *tui.Runtime, pkgName, status string, delay time.Duration) {
	if pkgName == "" {
		return
	}
	if status == "" {
		status = "-"
	}
	r.selectedPkg = pkgName
	r.selectedStatus = status
	r.inspectMode = "info"
	updateActionButtons(rt, status)
	_ = rt.Patch("inspector_panel", map[string]any{"title": " " + pkgName + " (Info) "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "Loading details for " + pkgName + "...", "show_line_numbers": false})
	setBusy(rt, true)
	setStatus(rt, "Inspecting: "+pkgName, "INSPECT", cCyan)
	r.startFetchInfoTask(rt, pkgName, delay)
}

func (r *Runner) startFetchInfoTask(rt *tui.Runtime, name string, delay time.Duration) {
	if name == "" {
		return
	}
	if r.cfg.TestMode {
		info := fmt.Sprintf(
			"Repository      : extra\nName            : %s\nVersion         : 1.0.0-1\nDescription     : High performance package in PAKU simulation\nArchitecture    : x86_64\nURL             : https://archlinux.org\nLicenses        : Apache-2.0\nDepends On      : glibc gcc-libs\nDownload Size   : 14.20 MiB\nInstalled Size  : 42.10 MiB\nPackager        : Arch Linux Packager\nBuild Date      : Fri 31 Oct 2026\nValidated By    : MD5 Sum  SHA-256 Sum  Signature\n",
			name,
		)
		r.onInfoDone(rt, map[string]any{"name": name, "info": info, "url": "https://archlinux.org"})
		return
	}
	_, _ = rt.StartTaskDebounced("info", delay, "info_done", func(ctx context.Context) (map[string]any, error) {
		details, err := r.mgr.GetDetails(ctx, name)
		if err != nil {
			return map[string]any{"name": name, "info": "Failed to load info: " + err.Error()}, nil
		}
		return map[string]any{"name": name, "info": details.Info, "url": details.URL}, nil
	})
}

func (r *Runner) startFetchPKGBUILDTask(rt *tui.Runtime, name string) {
	if name == "" {
		return
	}
	if r.cfg.TestMode {
		pkgbuild := fmt.Sprintf(
			"# Maintainer: Arch User <user@archlinux.org>\npkgname=%s\npkgver=1.0.0\npkgrel=1\npkgdesc=\"Package %s in PAKU simulation\"\narch=('x86_64')\nurl=\"https://archlinux.org\"\nlicense=('MIT')\ndepends=('glibc')\nmakedepends=('cargo')\nsource=(\"$pkgname-$pkgver.tar.gz\")\nsha256sums=('SKIP')\n\nbuild() {\n  cd \"$pkgname-$pkgver\"\n}\n\npackage() {\n  install -Dm755 \"$pkgname\" \"$pkgdir/usr/bin/$pkgname\"\n}\n",
			name, name,
		)
		r.onPKGBUILDDone(rt, map[string]any{"name": name, "pkgbuild": pkgbuild})
		return
	}
	_, _ = rt.StartTaskNamed("pkgbuild", "pkgbuild_done", func(ctx context.Context) (map[string]any, error) {
		content, err := r.mgr.GetPKGBUILD(ctx, name)
		if err != nil {
			return map[string]any{"name": name, "pkgbuild": "Error: " + err.Error()}, nil
		}
		return map[string]any{"name": name, "pkgbuild": content}, nil
	})
}

func (r *Runner) syncSelectedPkg(rt *tui.Runtime, rows []any) {
	if len(rows) == 0 {
		return
	}
	index := max(0, min(rt.State("pkg_table").Selected, len(rows)-1))
	_, name, _, status, ok := extractRow(rows[index])
	if !ok {
		r.selectedPkg = ""
		r.selectedStatus = "-"
		updateActionButtons(rt, "-")
		return
	}
	if r.forceInspect || r.selectedPkg != name {
		r.forceInspect = false
		r.inspectPkg(rt, name, status, 0)
		return
	}
	r.selectedStatus = status
	updateActionButtons(rt, status)
}

func (r *Runner) toggleMark(rt *tui.Runtime) {
	if r.selectedPkg == "" {
		return
	}
	if r.marked[r.selectedPkg] {
		delete(r.marked, r.selectedPkg)
		setStatus(rt, "Unmarked "+r.selectedPkg, "UNMARKED", cMuted)
	} else {
		r.marked[r.selectedPkg] = true
		setStatus(rt, "Marked "+r.selectedPkg, "MARKED", cYellow)
	}
	r.updateMarkedStatus(rt)
}

func (r *Runner) showInfo(rt *tui.Runtime) {
	if r.selectedPkg == "" {
		return
	}
	r.inspectMode = "info"
	_ = rt.Patch("inspector_panel", map[string]any{"title": " " + r.selectedPkg + " (Info) "})
	setBusy(rt, true)
	r.startFetchInfoTask(rt, r.selectedPkg, 0)
}

func (r *Runner) togglePKGBUILD(rt *tui.Runtime) {
	if r.selectedPkg == "" {
		setStatus(rt, "Select a package first", "WARN", cYellow)
		return
	}
	if r.inspectMode == "info" {
		r.inspectMode = "pkgbuild"
		_ = rt.Patch("inspector_panel", map[string]any{"title": " " + r.selectedPkg + " (PKGBUILD) "})
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "Fetching PKGBUILD via yay -Gp...", "show_line_numbers": true})
		setBusy(rt, true)
		r.startFetchPKGBUILDTask(rt, r.selectedPkg)
	} else {
		r.inspectMode = "info"
		_ = rt.Patch("inspector_panel", map[string]any{"title": " " + r.selectedPkg + " (Info) "})
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "Loading info...", "show_line_numbers": false})
		setBusy(rt, true)
		r.startFetchInfoTask(rt, r.selectedPkg, 0)
	}
}

func isValidWebURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

func (r *Runner) openWebsite(rt *tui.Runtime) {
	if !isValidWebURL(r.pkgURL) {
		setStatus(rt, "No valid HTTP/HTTPS URL found for selected package", "WARN", cYellow)
		return
	}
	if err := exec.Command("xdg-open", r.pkgURL).Start(); err != nil {
		setStatus(rt, "Failed to open browser: "+err.Error(), "WARN", cYellow)
		return
	}
	setStatus(rt, "Opened: "+r.pkgURL, "BROWSER", cCyan)
}

func (r *Runner) getTargets() []string {
	targets := make([]string, 0, len(r.marked))
	for p := range r.marked {
		targets = append(targets, p)
	}
	sort.Strings(targets)
	if len(targets) == 0 && r.selectedPkg != "" {
		targets = append(targets, r.selectedPkg)
	}
	return targets
}

func (r *Runner) openConfirmInstall(rt *tui.Runtime) {
	switch r.selectedStatus {
	case "update", "pending":
		r.openConfirmTargets(rt, "Upgrade", []string{"yay", "-S", "--"})
	case "installed", "unneeded", "orphan":
		setStatus(rt, "Package is already installed", "INFO", cCyan)
	default:
		r.openConfirmTargets(rt, "Install", []string{"yay", "-S", "--"})
	}
}

func (r *Runner) openConfirmRemove(rt *tui.Runtime) {
	if r.selectedStatus == "-" || r.selectedStatus == "" {
		if len(r.marked) == 0 {
			setStatus(rt, "Package is not installed", "WARN", cYellow)
			return
		}
	}
	r.openConfirmTargets(rt, "Remove", []string{"yay", "-Rns", "--"})
}

func (r *Runner) openConfirmTargets(rt *tui.Runtime, actionLabel string, baseCmd []string) {
	targets := r.getTargets()
	if len(targets) == 0 {
		setStatus(rt, "Select or mark packages first", "WARN", cYellow)
		return
	}
	cmd := make([]string, 0, len(baseCmd)+len(targets))
	cmd = append(cmd, baseCmd...)
	cmd = append(cmd, targets...)
	r.openConfirmDirect(
		rt,
		fmt.Sprintf("%s %d package(s)", actionLabel, len(targets)),
		"Packages: "+strings.Join(targets, ", "),
		cmd,
	)
}

func (r *Runner) openConfirmDirect(rt *tui.Runtime, actionText, targetsText string, cmd []string) {
	if r.execRunning.Load() {
		setStatus(rt, "Operation already in progress", "BUSY", cYellow)
		return
	}
	r.pendingCmd = cmd
	r.showPassword = false
	_ = rt.Patch("confirm_action_text", map[string]any{"text": "Action: " + actionText})
	_ = rt.Patch("confirm_targets_text", map[string]any{"text": targetsText})
	_ = rt.Patch("confirm_sudo_badge", map[string]any{"text": " 󰌆 Checking sudo status... ", "fg": cMuted, "bold": false})
	_ = rt.Patch("sudo_password_input", map[string]any{"echo": "password", "echo_character": "*", "text": ""})
	_ = rt.Patch("btn_toggle_password", map[string]any{"text": " Show ", "fg": cCyan})
	_ = rt.Set("sudo_password", "")
	_ = rt.Patch("confirm_modal", map[string]any{"hidden": false})

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		active := r.isSudoActive(ctx)
		r.sendAction("on_sudo_status", map[string]any{"active": active})
	}()
}

func (r *Runner) togglePasswordVisibility(rt *tui.Runtime) {
	r.showPassword = !r.showPassword
	if r.showPassword {
		_ = rt.Patch("sudo_password_input", map[string]any{"echo": "normal"})
		_ = rt.Patch("btn_toggle_password", map[string]any{"text": " Hide ", "fg": cYellow})
	} else {
		_ = rt.Patch("sudo_password_input", map[string]any{"echo": "password", "echo_character": "*"})
		_ = rt.Patch("btn_toggle_password", map[string]any{"text": " Show ", "fg": cCyan})
	}
	_ = rt.SetFocus("sudo_password_input")
}

func (r *Runner) onSudoStatus(rt *tui.Runtime, payload any) {
	active := payloadBool(payload, "active", false)
	if isNodeHidden(rt, "confirm_modal") {
		return
	}
	if active {
		_ = rt.Patch("confirm_sudo_badge", map[string]any{
			"text": " 󰌆 Sudo: ACTIVE (Session cached, password not required) ",
			"fg":   cGreen,
			"bold": true,
		})
		_ = rt.Patch("sudo_password_input", map[string]any{
			"placeholder": "Active. Press Enter to execute or enter new password...",
		})
		_ = rt.SetFocus("btn_modal_confirm")
	} else {
		_ = rt.Patch("confirm_sudo_badge", map[string]any{
			"text": " 󰌆 Sudo: Password required ",
			"fg":   cYellow,
			"bold": false,
		})
		_ = rt.Patch("sudo_password_input", map[string]any{
			"placeholder": "Enter root/sudo password...",
		})
		_ = rt.SetFocus("sudo_password_input")
	}
}

func (r *Runner) executeConfirmedAction(rt *tui.Runtime, payload any) {
	if len(r.pendingCmd) == 0 || !r.execRunning.CompareAndSwap(false, true) {
		return
	}
	cmd := append([]string(nil), r.pendingCmd...)
	r.pendingCmd = nil
	sudoPass := payloadString(payload, "value", "")
	if sudoPass == "" {
		sudoPass = rt.String("sudo_password")
	}

	_ = rt.Patch("sudo_password_input", map[string]any{"text": ""})
	_ = rt.Set("sudo_password", "")
	_ = rt.Patch("confirm_modal", map[string]any{"hidden": true})
	_ = rt.Patch("output_modal", map[string]any{"hidden": false})
	_ = rt.Patch("exec_spinner", map[string]any{"hidden": false})
	_ = rt.Patch("btn_output_cancel", map[string]any{"hidden": false})
	_ = rt.Patch("exec_status_text", map[string]any{"text": "Starting: " + strings.Join(cmd, " "), "fg": cCyan})
	_ = rt.Patch("exec_output_viewport", map[string]any{"text": ":: Starting package manager...\n:: Command: " + strings.Join(cmd, " ") + "\n"})
	_ = rt.Patch("exec_input", map[string]any{"text": ""})
	_ = rt.Set("exec_input_text", "")
	rt.Emit("focus", "exec_input")
	setStatus(rt, "Running command...", "BUSY", cYellow)

	clear(r.marked)
	r.updateMarkedStatus(rt)

	if r.cfg.TestMode {
		go r.simulateCommandAsync(cmd)
		return
	}
	go r.executeCommandAsync(cmd, sudoPass)
}

func (r *Runner) closeOutputModal(rt *tui.Runtime) {
	r.stopAutoCloseCountdown()
	r.execRunning.Store(false)
	_ = rt.Patch("output_modal", map[string]any{"hidden": true})
	rt.Emit("focus", "pkg_table")
}

func (r *Runner) submitExecInput(rt *tui.Runtime, payload any) {
	val := payloadString(payload, "value", rt.String("exec_input_text"))
	r.writeExecStdin(val + "\n")
	_ = rt.Patch("exec_input", map[string]any{"text": ""})
	_ = rt.Set("exec_input_text", "")
	_ = rt.SetFocus("exec_input")
}

func (r *Runner) onExecStart(rt *tui.Runtime, payload any) {
	cmd := payloadString(payload, "cmd", "")
	r.execLog = "$ " + cmd + "\n\n"
	r.execRunning.Store(true)
	r.tracker.reset()
	_ = rt.Patch("exec_progress", map[string]any{"percent": 0.0})
	_ = rt.Patch("exec_output_viewport", map[string]any{"text": r.execLog})
	_ = rt.Patch("exec_status_text", map[string]any{"text": "Running: " + cmd, "fg": cCyan})
	_ = rt.Patch("exec_spinner", map[string]any{"hidden": false})
	_ = rt.Patch("btn_output_cancel", map[string]any{"hidden": false})
	_ = rt.Patch("exec_input", map[string]any{"text": ""})
	_ = rt.Set("exec_input_text", "")
	_ = rt.SetFocus("exec_input")
}

func trimLogTail(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	tail := s[len(s)-maxBytes:]
	for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
		tail = tail[1:]
	}
	if nl := strings.IndexByte(tail, '\n'); nl >= 0 && nl+1 < len(tail) {
		return tail[nl+1:]
	}
	return tail
}

func (r *Runner) onExecChunk(rt *tui.Runtime, payload any) {
	raw := payloadString(payload, "chunk", "")
	if raw == "" {
		return
	}
	r.execLog = trimLogTail(r.execLog+cleanTerminalChunk(raw), 65536)
	_ = rt.Patch("exec_output_viewport", map[string]any{"text": r.execLog})

	upd := r.tracker.processChunk(raw)
	if upd.progressChanged {
		_ = rt.Patch("exec_progress", map[string]any{"percent": upd.percent})
	}
	if upd.hasStatus {
		_ = rt.Patch("exec_status_text", map[string]any{"text": upd.statusText, "fg": upd.statusFG})
	}
}

func (r *Runner) onExecProgress(rt *tui.Runtime, payload any) {
	pct := payloadFloat(payload, "percent", 0)
	if pct > r.tracker.progress {
		r.tracker.progress = pct
		_ = rt.Patch("exec_progress", map[string]any{"percent": pct})
	}
}

func (r *Runner) onExecDone(rt *tui.Runtime, payload any) {
	code := int(payloadFloat(payload, "exitCode", 0))
	r.tracker.active = false
	r.tracker.downloadActive = false
	r.execRunning.Store(false)
	_ = rt.Patch("exec_spinner", map[string]any{"hidden": true})
	_ = rt.Patch("btn_output_cancel", map[string]any{"hidden": true})
	if code == 0 {
		r.tracker.progress = 1.0
		_ = rt.Patch("exec_progress", map[string]any{"percent": 1.0})
		_ = rt.Patch("exec_status_text", map[string]any{
			"text": "✔ Operation completed! Auto-closing in 3s... (Esc to close now)",
			"fg":   cGreen,
		})
		setStatus(rt, "Operation succeeded", "SUCCESS", cGreen)
	} else {
		_ = rt.Patch("exec_status_text", map[string]any{
			"text": fmt.Sprintf("✘ Operation finished with code %d", code),
			"fg":   cRed,
		})
		setStatus(rt, fmt.Sprintf("Operation exit code: %d", code), "WARN", cYellow)
	}
	_ = rt.SetFocus("btn_output_close")

	r.forceInspect = true
	switch r.activeMode {
	case "updates":
		_ = r.loadUpdatesMode(rt)
	case "installed":
		_ = r.loadInstalledMode(rt)
	case "orphans":
		_ = r.loadOrphansMode(rt)
	default:
		if q := strings.TrimSpace(rt.String("search_query")); q != "" {
			r.startSearchTask(rt, q, 0)
		}
	}
}

func (r *Runner) onExecCountdown(rt *tui.Runtime, payload any) {
	if isNodeHidden(rt, "output_modal") || r.execRunning.Load() {
		r.stopAutoCloseCountdown()
		return
	}
	seconds := int(payloadFloat(payload, "seconds", 0))
	if seconds > 0 {
		_ = rt.Patch("exec_status_text", map[string]any{
			"text": fmt.Sprintf("✔ Operation completed! Auto-closing in %ds... (Esc to close now)", seconds),
			"fg":   cGreen,
		})
	}
}

func (r *Runner) toggleHelp(rt *tui.Runtime) {
	if isNodeHidden(rt, "help_modal") {
		_ = rt.Patch("help_modal", map[string]any{"hidden": false})
		rt.Emit("focus", "btn_help_close")
	} else {
		_ = rt.Patch("help_modal", map[string]any{"hidden": true})
		rt.Emit("focus", "pkg_table")
	}
}

func (r *Runner) onSearchDone(rt *tui.Runtime, payload any) {
	query := payloadString(payload, "query", "")
	if r.activeMode != "search" || (query != "" && !strings.EqualFold(query, strings.TrimSpace(rt.String("search_query")))) {
		return
	}
	partial := payloadBool(payload, "partial", false)
	if !partial {
		setBusy(rt, false)
	}
	rows, _ := payloadSlice(payload, "rows")
	count := len(rows)
	total := int(payloadFloat(payload, "count", 0))
	title := " Packages (Search) "
	if total > count {
		title = fmt.Sprintf(" Packages · %d of %d ", count, total)
	}
	_ = rt.Patch("table_panel", map[string]any{"title": title})
	if errMsg := payloadString(payload, "error", ""); errMsg != "" && !partial {
		_ = rt.Patch("pkg_table", map[string]any{"rows": []any{}})
		r.selectedPkg = ""
		r.selectedStatus = "-"
		updateActionButtons(rt, "-")
		_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "Search failed: " + errMsg, "show_line_numbers": false})
		setStatus(rt, "Search failed: "+errMsg, "ERROR", cRed)
		return
	}
	if count > 0 {
		_ = rt.Patch("pkg_table", map[string]any{"rows": rows})
		r.syncSelectedPkg(rt, rows)
		if partial {
			setStatus(rt, fmt.Sprintf("%d repo · searching AUR", count), "SEARCHING", cCyan)
		} else {
			setStatus(rt, fmt.Sprintf("Found %d packages", max(total, count)), "DONE", cGreen)
		}
		return
	}
	if !partial {
		_ = rt.Patch("pkg_table", map[string]any{"rows": []any{}})
		r.selectedPkg = ""
		r.selectedStatus = "-"
		updateActionButtons(rt, "-")
		_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "No packages found for query.", "show_line_numbers": false})
		setStatus(rt, "No packages found", "EMPTY", cMuted)
	}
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
	_ = rt.Patch("pkg_table", map[string]any{"rows": rows})
	if len(rows) > 0 {
		r.syncSelectedPkg(rt, rows)
		setStatus(rt, fmt.Sprintf("%d updates pending", len(rows)), "UPDATES", cYellow)
		if isAllModalsHidden(rt) {
			_ = rt.SetFocus("pkg_table")
		}
		return
	}
	r.selectedPkg = ""
	r.selectedStatus = "-"
	updateActionButtons(rt, "-")
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	if repoOnly {
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "No repository updates.\nAUR check unavailable.\nSelect Updates to retry."})
		setStatus(rt, "AUR unavailable", "PARTIAL", cYellow)
		return
	}
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "System is up to date. No pending updates found.", "show_line_numbers": false})
	setStatus(rt, "System is up to date (0 updates)", "UP TO DATE", cGreen)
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
	_ = rt.Patch("pkg_table", map[string]any{"rows": rows})
	if len(rows) > 0 {
		r.syncSelectedPkg(rt, rows)
	} else {
		r.selectedPkg = ""
		r.selectedStatus = "-"
		updateActionButtons(rt, "-")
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
	_ = rt.Patch("pkg_table", map[string]any{"rows": rows})
	if len(rows) > 0 {
		r.syncSelectedPkg(rt, rows)
		setStatus(rt, fmt.Sprintf("%d orphan packages found", len(rows)), "ORPHANS", cRed)
		return
	}
	r.selectedPkg = ""
	r.selectedStatus = "-"
	updateActionButtons(rt, "-")
	_ = rt.Patch("inspector_panel", map[string]any{"title": " Inspector "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "No orphan packages found on system.", "show_line_numbers": false})
	setStatus(rt, "No orphan packages", "ORPHANS", cGreen)
}

func (r *Runner) onInfoDone(rt *tui.Runtime, payload any) {
	setBusy(rt, false)
	name := payloadString(payload, "name", "")
	if r.selectedPkg != "" && name != "" && name != r.selectedPkg {
		return
	}
	info := payloadString(payload, "info", "")
	if info == "" {
		return
	}
	_ = rt.Patch("inspector_viewport", map[string]any{"text": info, "show_line_numbers": false})
	if urlStr := payloadString(payload, "url", ""); urlStr != "" {
		r.pkgURL = urlStr
	} else {
		r.pkgURL = ""
	}
	setStatus(rt, "Details: "+name, "READY", cGreen)
}

func (r *Runner) onPKGBUILDDone(rt *tui.Runtime, payload any) {
	setBusy(rt, false)
	name := payloadString(payload, "name", "")
	if r.selectedPkg != "" && name != "" && name != r.selectedPkg {
		return
	}
	pkgbuild := payloadString(payload, "pkgbuild", "")
	if pkgbuild == "" {
		return
	}
	_ = rt.Patch("inspector_viewport", map[string]any{"text": pkgbuild, "show_line_numbers": true})
	setStatus(rt, "PKGBUILD: "+name, "READY", cCyan)
}

func rowsToAny(rows []service.PackageRow) []any {
	res := make([]any, len(rows))
	for i, r := range rows {
		res[i] = []any{r.Repo, r.Name, r.Ver, r.Status, r.Stats}
	}
	return res
}

func extractRow(val any) (repo, name, ver, status string, ok bool) {
	switch row := val.(type) {
	case []any:
		if len(row) < 4 {
			return "", "", "", "", false
		}
		repo = cellText(row[0])
		name = cellText(row[1])
		ver = cellText(row[2])
		status = cellText(row[3])
		return repo, name, ver, status, name != ""
	case []string:
		if len(row) < 4 {
			return "", "", "", "", false
		}
		return row[0], row[1], row[2], row[3], row[1] != ""
	default:
		return "", "", "", "", false
	}
}

func cellText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		s, _ := x["text"].(string)
		return s
	default:
		return ""
	}
}

func payloadString(payload any, key, fallback string) string {
	m, ok := payload.(map[string]any)
	if !ok {
		return fallback
	}
	s, ok := m[key].(string)
	if !ok {
		return fallback
	}
	return s
}

func payloadBool(payload any, key string, fallback bool) bool {
	m, ok := payload.(map[string]any)
	if !ok {
		return fallback
	}
	b, ok := m[key].(bool)
	if !ok {
		return fallback
	}
	return b
}

func payloadFloat(payload any, key string, fallback float64) float64 {
	m, ok := payload.(map[string]any)
	if !ok {
		return fallback
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	default:
		return fallback
	}
}

func payloadSlice(payload any, key string) ([]any, bool) {
	m, ok := payload.(map[string]any)
	if !ok {
		return nil, false
	}
	s, ok := m[key].([]any)
	return s, ok
}

func parseCLIArgs(args []string) (cfg Config, passthrough []string, shouldProxy bool) {
	if len(args) > 0 && (args[0] == "test" || args[0] == "--test" || args[0] == "--demo") {
		cfg.TestMode = true
		args = args[1:]
	}

	if !cfg.TestMode && len(args) > 0 && strings.HasPrefix(args[0], "-") &&
		args[0] != "--tui" && args[0] != "--socket" && args[0] != "--check" {
		return cfg, args, true
	}

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "test", "--test", "--demo":
			cfg.TestMode = true
		case "--check":
			cfg.CheckOnly = true
		case "--socket":
			if i+1 < len(args) {
				cfg.SocketPath = args[i+1]
				i++
			}
		case "--tui":
		default:
			if !strings.HasPrefix(args[i], "-") && cfg.InitialQuery == "" {
				cfg.InitialQuery = args[i]
			}
		}
	}
	return cfg, nil, false
}

func RunCLI(args []string) {
	cfg, passthrough, shouldProxy := parseCLIArgs(args)
	if shouldProxy {
		cmd := exec.Command("yay", passthrough...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Env = os.Environ()
		if err := cmd.Run(); err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				os.Exit(exitErr.ExitCode())
			}
			log.Fatal(err)
		}
		return
	}

	runner := NewRunner(cfg)
	if err := runner.Run(); err != nil {
		log.Fatalf("paku runtime error: %v", err)
	}
}
