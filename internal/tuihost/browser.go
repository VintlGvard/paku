package tuihost

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/pacman"
	"github.com/VintlGvard/paku/internal/service"
)

// Tasks carry plain values. Keep display strings (including marks) out of
// the package data used for commands.
func rowsToAny(rows []service.PackageRow) []any {
	out := make([]any, len(rows))
	for i, p := range rows {
		out[i] = []string{p.Repo, p.Name, p.Ver, p.Status, p.Stats, p.Description, p.Installed, p.Reason, p.Metadata}
	}
	return out
}

func decodeRows(rows []any) []service.PackageRow {
	out := make([]service.PackageRow, 0, len(rows))
	for _, v := range rows {
		repo, name, ver, status, ok := extractRow(v)
		if !ok {
			continue
		}
		p := service.PackageRow{Name: name, Repo: repo, Ver: ver, Status: status}
		if fields, ok := v.([]string); ok && len(fields) >= 9 {
			p.Stats, p.Description, p.Installed, p.Reason, p.Metadata = fields[4], fields[5], fields[6], fields[7], fields[8]
		} else if fields, ok := v.([]any); ok && len(fields) >= 9 {
			p.Stats = cellText(fields[4])
			p.Description = cellText(fields[5])
			p.Installed = cellText(fields[6])
			p.Reason = cellText(fields[7])
			p.Metadata = cellText(fields[8])
		}
		out = append(out, p)
	}
	return out
}

func (r *Runner) acceptRows(rt *tui.Runtime, rows []any) {
	r.all = decodeRows(rows)
	for _, p := range r.all {
		if _, ok := r.marked[p.Name]; ok {
			r.marked[p.Name] = p.Status
		}
	}
	r.renderRows(rt)
}

func matches(p service.PackageRow, scope, term string) bool {
	if term != "" && !strings.Contains(strings.ToLower(p.Name), term) && !strings.Contains(strings.ToLower(p.Description), term) {
		return false
	}
	switch scope {
	case "repo":
		return p.Repo != "aur" && p.Repo != "foreign" && p.Repo != "unknown"
	case "aur", "foreign":
		return p.Repo == scope
	case "explicit", "dependency":
		return p.Reason == scope
	case "installed":
		return p.Installed != "" || p.Status == "installed"
	case "available":
		return p.Status == "-"
	}
	return true
}

func (r *Runner) renderRows(rt *tui.Runtime) {
	term := strings.ToLower(strings.TrimSpace(r.filter))
	r.visible = r.visible[:0]
	for _, p := range r.all {
		if matches(p, r.scope, term) {
			r.visible = append(r.visible, p)
		}
	}
	// LugoTUI keeps a numeric cursor on ordinary rows. When a late AUR
	// response arrives, keep the user's current package under that cursor.
	index := max(0, min(rt.State("pkg_table").Selected, len(r.visible)-1))
	if r.pin && r.selectedPkg != "" {
		for i, p := range r.visible {
			if p.Name == r.selectedPkg && i != index {
				if i > index {
					copy(r.visible[index+1:i+1], r.visible[index:i])
				} else {
					copy(r.visible[i:index], r.visible[i+1:index+1])
				}
				r.visible[index] = p
				break
			}
		}
	}
	w, _ := rt.ViewportSize()
	compact := w > 0 && w < 115
	col := func(title string, width any) any { return map[string]any{"title": title, "width": width} }
	cols := []any{col("Repo", 8), col("Package", "2fr"), col("Version", "1fr"), col("Status", 11)}
	switch r.activeMode {
	case "updates":
		cols[2] = col("Installed", "1fr")
		cols[3] = col("Available", "1fr")
	case "installed":
		cols[3] = col("Reason", 11)
	case "orphans":
		cols = cols[:3]
	default:
		if !compact {
			cols = append(cols, col("Votes/Pop", 10))
		}
	}
	if compact && r.activeMode != "updates" && r.activeMode != "orphans" {
		cols = []any{cols[0], cols[1], cols[3]}
	}
	data := make([]any, len(r.visible))
	for i, p := range r.visible {
		name := p.Name
		if _, ok := r.marked[name]; ok {
			name = "[x] " + name
		}
		state := p.Status
		if state == "-" {
			state = "available"
		}
		if r.activeMode == "installed" && p.Reason != "" {
			state = p.Reason
		}
		switch {
		case r.activeMode == "updates":
			data[i] = []any{p.Repo, name, p.Installed, p.Ver}
		case r.activeMode == "orphans":
			data[i] = []any{p.Repo, name, p.Ver}
		case compact:
			data[i] = []any{p.Repo, name, state}
		case r.activeMode == "installed":
			data[i] = []any{p.Repo, name, p.Ver, state}
		default:
			data[i] = []any{p.Repo, name, p.Ver, state, p.Stats}
		}
	}
	_ = rt.Patch("pkg_table", map[string]any{"rows": data, "columns": cols})
	if len(data) == 0 {
		r.clearResults(rt, "No matches")
		return
	}
	p := r.visible[index]
	if r.forceInspect || r.current != p || r.selectedPkg != p.Name {
		r.forceInspect = false
		r.current = p
		r.inspectPkg(rt, p.Name, p.Status, 0)
	} else {
		r.setSelectedStatus(rt, p.Status)
	}
}

func (r *Runner) cycleScope(rt *tui.Runtime) {
	scopes := []string{"", "repo", "aur", "installed", "available"}
	if r.activeMode == "installed" {
		scopes = []string{"", "explicit", "dependency", "repo", "foreign"}
	} else if r.activeMode != "search" {
		return
	}
	r.scope = scopes[(slices.Index(scopes, r.scope)+1)%len(scopes)]
	r.applyFilter(rt)
}

func (r *Runner) applyFilter(rt *tui.Runtime) {
	r.pin = false
	r.renderRows(rt)
	scope := r.scope
	if scope == "" {
		scope = "all"
	}
	_ = rt.Patch("filter_hint", map[string]any{"text": fmt.Sprintf("%s · %d/%d", scope, len(r.visible), len(r.all))})
}

func (r *Runner) resetFilter(rt *tui.Runtime) {
	r.filter = ""
	r.scope = ""
	r.pin = false
	_ = rt.Set("local_filter", "")
	_ = rt.Patch("filter_box", map[string]any{"hidden": true})
	_ = rt.Patch("search_box", map[string]any{"hidden": false})
	_ = rt.Patch("filter_hint", map[string]any{"text": "/ Filter · f Scope"})
}

func (r *Runner) refresh(rt *tui.Runtime) {
	r.mgr.ClearCache()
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
		} else if r.cfg.TestMode {
			_ = r.loadTestRows(rt)
		}
	}
}

func (r *Runner) preview() string {
	p := r.current
	if p.Name == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s/%s  %s\n", p.Repo, p.Name, p.Ver)
	if p.Installed != "" && p.Installed != p.Ver {
		fmt.Fprintf(&b, "Installed: %s\n", p.Installed)
	}
	for _, s := range []string{p.Description, p.Metadata, p.Reason} {
		if s != "" {
			b.WriteString(s + "\n")
		}
	}
	return b.String() + "\n"
}

func (r *Runner) showFiles(rt *tui.Runtime) {
	name := r.selectedPkg
	if name == "" || r.selectedStatus == "-" || r.selectedStatus == "unknown" {
		setStatus(rt, "Select an installed package", "FILES", cYellow)
		return
	}
	rt.CancelTaskNamed("info")
	rt.CancelTaskNamed("pkgbuild")
	r.inspectMode = "files"
	_ = rt.Patch("inspector_panel", map[string]any{"title": " " + name + " (Files) "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "Reading files…", "show_line_numbers": false})
	demo := r.cfg.TestMode
	_, _ = rt.StartTaskNamed("files", "files_done", func(ctx context.Context) (map[string]any, error) {
		content := "/usr/bin/" + name + "\n"
		if !demo {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			raw, err := pacman.Files(ctx, name)
			if err != nil {
				content = err.Error()
			} else {
				content = raw
			}
		}
		return map[string]any{"name": name, "text": content}, nil
	})
}

func (r *Runner) copyText(rt *tui.Runtime, value string) {
	if value == "" {
		return
	}
	if err := rt.Clipboard().Write(value); err != nil {
		setStatus(rt, err.Error(), "COPY", cYellow)
		return
	}
	setStatus(rt, "Copied to clipboard", "COPIED", cGreen)
}
