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
		out[i] = []string{p.Repo, p.Name, p.Ver, string(p.Status), p.Stats, p.Description, p.Installed, p.Reason, p.Metadata, p.Size, p.URL}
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
		p := service.PackageRow{Name: name, Repo: repo, Ver: ver, Status: pacman.Status(status)}
		if fields, ok := v.([]string); ok && len(fields) >= 9 {
			if len(fields) > 10 {
				p.URL = fields[10]
			}
			if len(fields) > 9 {
				p.Size = fields[9]
			}
			p.Stats, p.Description, p.Installed, p.Reason, p.Metadata = fields[4], fields[5], fields[6], fields[7], fields[8]
		} else if fields, ok := v.([]any); ok && len(fields) >= 9 {
			if len(fields) > 10 {
				p.URL = cellText(fields[10])
			}
			p.Stats = cellText(fields[4])
			p.Description = cellText(fields[5])
			p.Installed = cellText(fields[6])
			p.Reason = cellText(fields[7])
			p.Metadata = cellText(fields[8])
			if len(fields) > 9 {
				p.Size = cellText(fields[9])
			}
		}
		out = append(out, p)
	}
	return out
}

func (r *Runner) acceptRows(rt *tui.Runtime, rows []any) {
	r.acceptPackages(rt, decodeRows(rows), false)
}

func (r *Runner) acceptPackages(rt *tui.Runtime, rows []service.PackageRow, catalog bool) {
	r.catalog = catalog
	r.all = rows
	_ = rt.Patch(r.tableID(), map[string]any{"hidden": false})
	if r.restore != "" {
		r.pin = true
		r.selectedPkg = r.restore
		r.restore = ""
	}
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
		return p.Status.IsInstalled()
	case "available":
		return p.Status == pacman.Available
	}
	return true
}

const catalogPageSize = 200

func (r *Runner) inCatalog() bool {
	return r.activeMode == "search" && r.catalog
}

func (r *Runner) changePage(rt *tui.Runtime, delta int) {
	next := r.catalogPage + delta
	if !r.inCatalog() || len(r.all) == 0 || next < 0 || next*catalogPageSize >= r.matchCount {
		return
	}
	r.catalogPage = next
	r.pin = false
	r.renderRows(rt)
}

func (r *Runner) collectVisible(rt *tui.Runtime) {
	term := strings.ToLower(strings.TrimSpace(r.filter))
	r.visible = r.visible[:0]
	if !r.inCatalog() {
		for _, p := range r.all {
			if matches(p, r.scope, term) {
				r.visible = append(r.visible, p)
			}
		}
		r.matchCount = len(r.visible)
		return
	}
	var indices []int
	r.matchCount = len(r.all)
	filtered := term != "" || r.scope != ""
	if filtered {
		for i, p := range r.all {
			if matches(p, r.scope, term) {
				indices = append(indices, i)
			}
		}
		r.matchCount = len(indices)
	}
	r.catalogPage = min(r.catalogPage, max(0, r.matchCount-1)/catalogPageSize)
	start := r.catalogPage * catalogPageSize
	for i := start; i < min(start+catalogPageSize, r.matchCount); i++ {
		index := i
		if filtered {
			index = indices[i]
		}
		r.visible = append(r.visible, r.all[index])
	}
	title := fmt.Sprintf(" Catalog · %d packages ", r.matchCount)
	if r.matchCount > catalogPageSize {
		title = fmt.Sprintf(" Catalog · %d–%d / %d · [ ] Pages ", start+1, start+len(r.visible), r.matchCount)
	}
	_ = rt.Patch("table_panel", map[string]any{"title": title})
}

func (r *Runner) renderRows(rt *tui.Runtime) {
	r.collectVisible(rt)
	// LugoTUI keeps a numeric cursor on ordinary rows. When a late AUR
	// response arrives, keep the user's current package under that cursor.
	index := max(0, min(rt.State(r.tableID()).Selected, len(r.visible)-1))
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
		cols = append(cols[:3], col("Size", 12))
	default:
		if !compact {
			cols = append(cols, col("Votes/Pop", 10))
		}
	}
	if compact && r.activeMode != "updates" && r.activeMode != "orphans" {
		cols = []any{cols[0], cols[1], cols[3]}
	}
	if r.activeMode == "installed" {
		cols = append(cols, col("Size", 12))
	}
	data := make([]any, len(r.visible))
	for i, p := range r.visible {
		name := p.Name
		if _, ok := r.marked[name]; ok {
			name = "[x] " + name
		}
		state := string(p.Status)
		if p.Status == pacman.Available {
			state = "available"
		}
		if r.activeMode == "installed" && p.Reason != "" {
			state = p.Reason
		}
		switch {
		case r.activeMode == "updates":
			data[i] = []any{p.Repo, name, p.Installed, p.Ver}
		case r.activeMode == "orphans":
			data[i] = []any{p.Repo, name, p.Ver, p.Size}
		case compact && r.activeMode == "installed":
			data[i] = []any{p.Repo, name, state, p.Size}
		case compact:
			data[i] = []any{p.Repo, name, state}
		case r.activeMode == "installed":
			data[i] = []any{p.Repo, name, p.Ver, state, p.Size}
		default:
			data[i] = []any{p.Repo, name, p.Ver, state, p.Stats}
		}
	}
	_ = rt.Patch(r.tableID(), map[string]any{"rows": data, "columns": cols})
	r.filterHint(rt)
	if r.activeMode == "orphans" {
		var mb float64
		known := 0
		for _, p := range r.visible {
			fields := strings.Fields(p.Size)
			if len(fields) == 2 {
				if value, ok := parseSizeMB(fields[0], fields[1]); ok {
					mb += value
					known++
				}
			}
		}
		title := " Orphans "
		if known > 0 && known == len(data) {
			title = fmt.Sprintf(" %d orphans · ~%.2f MiB installed ", known, mb)
		}
		_ = rt.Patch("table_panel", map[string]any{"title": title})
	}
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
	if r.inCatalog() {
		r.catalogPage = 0
	}
	r.pin = false
	r.renderRows(rt)
}

func (r *Runner) resetFilter(rt *tui.Runtime) {
	r.filter = ""
	r.scope = ""
	r.pin = false
	_ = rt.Set("local_filter", "")
	r.showInput(rt)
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
		r.startSearchTask(rt, strings.TrimSpace(rt.String("search_query")), 0)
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
	if name == "" || !r.selectedStatus.IsInstalled() {
		setStatus(rt, "Select an installed package", "FILES", cYellow)
		return
	}
	if len(r.parents) > 0 {
		return
	}
	r.resetDetails(rt)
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
