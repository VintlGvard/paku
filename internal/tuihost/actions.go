package tuihost

import (
	"strings"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
)

func (r *Runner) actions() map[string]tui.ActionHandler {
	return map[string]tui.ActionHandler{
		"refresh": func(rt *tui.Runtime, _ any) error { r.refresh(rt); return nil },
		"clear_marks": func(rt *tui.Runtime, _ any) error {
			clear(r.marked)
			r.updateMarkedStatus(rt)
			r.renderRows(rt)
			return nil
		},
		"scope": func(rt *tui.Runtime, _ any) error { r.cycleScope(rt); return nil },
		"filter": func(rt *tui.Runtime, _ any) error {
			_ = rt.Patch("search_box", map[string]any{"hidden": true})
			_ = rt.Patch("filter_box", map[string]any{"hidden": false})
			_ = rt.SetFocus("filter_box")
			return nil
		},
		"filter_change": func(rt *tui.Runtime, p any) error {
			r.filter = payloadString(p, "value", rt.String("local_filter"))
			r.applyFilter(rt)
			return nil
		},
		"filter_done": func(rt *tui.Runtime, _ any) error { return rt.SetFocus("pkg_table") },
		"copy_name":   func(rt *tui.Runtime, _ any) error { r.copyText(rt, r.selectedPkg); return nil },
		"copy_install": func(rt *tui.Runtime, _ any) error {
			if r.selectedPkg != "" {
				r.copyText(rt, "yay -S -- "+r.selectedPkg)
			}
			return nil
		},
		"copy_url": func(rt *tui.Runtime, _ any) error { r.copyText(rt, r.pkgURL); return nil },
		"copy_details": func(rt *tui.Runtime, _ any) error {
			r.copyText(rt, cellText(rt.Node("inspector_viewport").Props["text"]))
			return nil
		},
		"show_files": func(rt *tui.Runtime, _ any) error { r.showFiles(rt); return nil },
		"files_done": func(rt *tui.Runtime, p any) error {
			if r.inspectMode == "files" && r.selectedPkg == payloadString(p, "name", "") {
				_ = rt.Patch("inspector_viewport", map[string]any{"text": payloadString(p, "text", "")})
			}
			return nil
		},
		"remove_deps": func(rt *tui.Runtime, _ any) error { r.confirmSelection(rt, "-Rs"); return nil },
		"keep": func(rt *tui.Runtime, _ any) error {
			if r.selectedPkg != "" && (r.activeMode == "orphans" || r.current.Reason == "dependency") {
				r.openConfirmDirect(rt, "Keep as explicitly installed", r.selectedPkg, []string{"yay", "-D", "--asexplicit", "--", r.selectedPkg})
			} else {
				setStatus(rt, "Select an installed dependency", "KEEP", cYellow)
			}
			return nil
		},
		"history": func(rt *tui.Runtime, _ any) error {
			if len(r.history) > 0 {
				if r.activeMode != "search" {
					r.switchToSearch(rt)
				}
				r.historyIndex = (r.historyIndex + len(r.history) - 1) % len(r.history)
				q := r.history[r.historyIndex]
				_ = rt.Set("search_query", q)
				r.startSearchTask(rt, q, 0)
			}
			return nil
		},
		"mode_search": func(rt *tui.Runtime, _ any) error {
			r.switchToSearch(rt)
			r.resetFilter(rt)
			if q := strings.TrimSpace(rt.String("search_query")); q != "" {
				r.startSearchTask(rt, q, 0)
			} else if r.cfg.TestMode {
				_ = r.loadTestRows(rt)
			} else {
				r.all = nil
				r.visible = nil
				r.clearResults(rt, defaultInspectorText)
				setBusy(rt, false)
			}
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
			r.pendingCmd = nil
			_ = rt.Set("sudo_password", "")
			_ = rt.Patch("sudo_password_input", map[string]any{"text": ""})
			_ = rt.Patch("confirm_modal", map[string]any{"hidden": true})
			rt.Emit("focus", "pkg_table")
			return nil
		},
		"execute_confirmed_action": func(rt *tui.Runtime, payload any) error {
			r.executeConfirmedAction(rt, payload)
			return nil
		},
		"cancel_exec": func(rt *tui.Runtime, _ any) error {
			if !r.execRunning.Load() {
				return nil
			}
			if time.Now().After(r.stopUntil) {
				r.stopUntil = time.Now().Add(4 * time.Second)
				_ = rt.Patch("exec_status_text", map[string]any{"text": "Stop? Press Esc again within 4s to interrupt", "fg": cYellow})
			} else {
				r.stopUntil = time.Time{}
				r.cancelActiveExec()
				_ = rt.Patch("exec_status_text", map[string]any{"text": "Interrupt sent. Waiting for process…", "fg": cYellow})
			}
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
			if !isNodeHidden(rt, "filter_box") {
				r.resetFilter(rt)
				r.renderRows(rt)
			}
			_ = rt.SetFocus("search_box")
			return nil
		},
		"handle_escape": func(rt *tui.Runtime, _ any) error {
			if !isNodeHidden(rt, "filter_box") || r.scope != "" {
				r.resetFilter(rt)
				r.renderRows(rt)
			}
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
	}
}
