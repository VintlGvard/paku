package tuihost

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
)

func (r *Runner) updateActionButtons(rt *tui.Runtime) {
	var install, upgrade, remove bool
	classify := func(status string) {
		switch status {
		case "-":
			install = true
		case "update", "pending":
			upgrade = true
			remove = true
		case "installed", "unneeded", "orphan", "local newer", "different":
			remove = true
		}
	}
	if len(r.marked) > 0 {
		for _, status := range r.marked {
			classify(status)
		}
	} else if r.selectedPkg != "" {
		classify(r.selectedStatus)
	}
	next := "btn_info"
	switch {
	case install:
		next = "btn_install"
	case upgrade:
		next = "btn_upgrade_pkg"
	case remove:
		next = "btn_remove"
	}
	_ = rt.Patch("btn_install", map[string]any{"hidden": !install})
	_ = rt.Patch("btn_upgrade_pkg", map[string]any{"hidden": !upgrade || install})
	_ = rt.Patch("btn_remove", map[string]any{"hidden": !remove})
	_ = rt.Patch("pkg_table", map[string]any{"nav_right": next})
	_ = rt.Patch("btn_info", map[string]any{"nav_up": next})
}

func (r *Runner) updateMarkedStatus(rt *tui.Runtime) {
	r.updateActionButtons(rt)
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

func (r *Runner) setSelectedStatus(rt *tui.Runtime, status string) {
	r.selectedStatus = status
	r.updateActionButtons(rt)
}

func (r *Runner) toggleMark(rt *tui.Runtime) {
	if r.selectedPkg == "" {
		return
	}
	if _, ok := r.marked[r.selectedPkg]; ok {
		delete(r.marked, r.selectedPkg)
		setStatus(rt, "Unmarked "+r.selectedPkg, "UNMARKED", cMuted)
	} else {
		r.marked[r.selectedPkg] = r.selectedStatus
		setStatus(rt, "Marked "+r.selectedPkg, "MARKED", cYellow)
	}
	r.updateMarkedStatus(rt)
	r.renderRows(rt)
}

func (r *Runner) openConfirmInstall(rt *tui.Runtime) { r.confirmSelection(rt, "-S") }
func (r *Runner) openConfirmRemove(rt *tui.Runtime)  { r.confirmSelection(rt, "-R") }

func (r *Runner) confirmSelection(rt *tui.Runtime, op string) {
	items := r.marked
	if len(items) == 0 && r.selectedPkg != "" {
		items = map[string]string{r.selectedPkg: r.selectedStatus}
	}
	var targets, skipped []string
	upgrades := 0
	for name, status := range items {
		eligible := false
		switch op {
		case "-S":
			eligible = status == "-" || status == "update" || status == "pending"
			if status == "update" || status == "pending" {
				upgrades++
			}
		case "-R", "-Rs":
			eligible = status != "" && status != "-" && status != "unknown"
		}
		if eligible {
			targets = append(targets, name)
		} else {
			skipped = append(skipped, name)
		}
	}
	if len(targets) == 0 {
		setStatus(rt, "No eligible packages in selection", "CHECK", cYellow)
		return
	}
	sort.Strings(targets)
	sort.Strings(skipped)
	label := fmt.Sprintf("Remove %d", len(targets))
	cmd := []string{"yay", op}
	if op == "-S" {
		label = fmt.Sprintf("Install %d · Upgrade %d", len(targets)-upgrades, upgrades)
		cmd = append(cmd, "--needed")
	}
	if op == "-Rs" {
		label += " + unused dependencies"
	}
	note := ""
	if len(skipped) > 0 {
		note = "Skipped: " + strings.Join(skipped, ", ")
	}
	cmd = append(cmd, "--")
	r.openConfirmDirect(rt, label, note, append(cmd, targets...))
}

func (r *Runner) openConfirmDirect(rt *tui.Runtime, actionText, targetsText string, cmd []string) {
	if r.execRunning.Load() {
		setStatus(rt, "Operation already in progress", "BUSY", cYellow)
		return
	}
	r.pendingCmd = normalizeExecArgs(cmd)
	targetsText = strings.Join(r.pendingCmd, " ") + "\n" + targetsText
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
	if isNodeHidden(rt, "confirm_modal") || len(r.pendingCmd) == 0 || !r.execRunning.CompareAndSwap(false, true) {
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

	r.completedTargets = nil
	if i := slices.Index(cmd, "--"); i >= 0 {
		r.completedTargets = cmd[i+1:]
	}
	r.stopUntil = time.Time{}
	_ = rt.Patch("exec_prompt_bar", map[string]any{"hidden": false})
	_ = rt.Patch("btn_output_close", map[string]any{"hidden": true})

	if r.cfg.TestMode {
		go r.simulateCommandAsync(cmd)
		return
	}
	go r.executeCommandAsync(cmd, sudoPass)
}
