package tuihost

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/VintlGvard/LugoTUI/tui"
)

func (r *Runner) closeOutputModal(rt *tui.Runtime) {
	if r.execRunning.Load() {
		return
	}
	_ = rt.Patch("output_modal", map[string]any{"hidden": true})
	r.listFocus(rt)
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
	_ = rt.Patch("exec_progress", map[string]any{"percent": 0.0, "hidden": true})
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
	chunk := cleanTerminalChunk(raw)
	if chunk == "" {
		return
	}
	r.execLog = trimLogTail(r.execLog+chunk, 65536)
	_ = rt.Patch("exec_output_viewport", map[string]any{"text": r.execLog})

	upd := r.tracker.processChunk(chunk)
	if !r.tracker.downloadActive && upd.hasStatus {
		_ = rt.Patch("exec_progress", map[string]any{"hidden": true})
	} else if upd.progressChanged {
		_ = rt.Patch("exec_progress", map[string]any{"percent": upd.percent, "hidden": upd.percent == 0})
	}
	if upd.hasStatus && time.Now().After(r.stopUntil) && r.interrupted.IsZero() {
		_ = rt.Patch("exec_status_text", map[string]any{"text": upd.statusText, "fg": upd.statusFG})
	}
	_ = rt.ScrollToBottom("exec_output_viewport")
}

func (r *Runner) onExecProgress(rt *tui.Runtime, payload any) {
	pct := payloadFloat(payload, "percent", 0)
	if pct > r.tracker.progress {
		r.tracker.progress = pct
		_ = rt.Patch("exec_progress", map[string]any{"percent": pct, "hidden": false})
	}
}

func (r *Runner) onExecDone(rt *tui.Runtime, payload any) {
	code := int(payloadFloat(payload, "exitCode", 1))
	if code != 0 {
		_ = rt.Patch("exec_progress", map[string]any{"hidden": true})
	}
	r.tracker.active = false
	r.tracker.downloadActive = false
	r.execRunning.Store(false)
	_ = rt.Patch("exec_prompt_bar", map[string]any{"hidden": true})
	_ = rt.Patch("btn_output_close", map[string]any{"hidden": false})
	if code == 0 {
		for _, name := range r.completedTargets {
			delete(r.marked, name)
		}
		r.updateMarkedStatus(rt)
	}
	r.completedTargets = nil
	_ = rt.Patch("exec_spinner", map[string]any{"hidden": true})
	_ = rt.Patch("btn_output_cancel", map[string]any{"hidden": true})
	if code == 0 {
		r.tracker.progress = 1.0
		_ = rt.Patch("exec_progress", map[string]any{"percent": 1.0, "hidden": false})
		_ = rt.Patch("exec_status_text", map[string]any{
			"text": "✔ Operation completed · Esc to close",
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
	rt.Emit("focus", "btn_output_close")

	if r.cfg.TestMode {
		r.renderRows(rt)
	} else {
		r.refresh(rt)
	}
}
