package tuihost

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/service"
)

func (r *Runner) switchToSearch(rt *tui.Runtime) {
	if r.activeMode != "search" {
		r.all = nil
		r.visible = nil
		rt.CancelTaskNamed(r.activeMode)
		r.activate(rt, "search")
		r.clearResults(rt, defaultInspectorText)
	}
	updateTabStyles(rt, "search")

	_ = rt.Patch("table_panel", map[string]any{"title": " Packages (Search) "})
	if r.filter != "" {
		_ = rt.SetFocus("filter_box")
	} else {
		_ = rt.SetFocus("search_box")
	}
	setStatus(rt, "Search mode active. Type query...", "SEARCH", cPrimary)
}

func (r *Runner) onSearchInput(rt *tui.Runtime, payload any, submit bool) {
	q := strings.TrimSpace(payloadString(payload, "value", rt.String("search_query")))
	if q == "" {
		if !submit || r.activeMode != "search" || len(r.all) == 0 {
			if r.activeMode == "search" {
				r.selectedPkg, r.restore = "", ""
			}
			r.catalogPage = 0
			r.resetListSelection(rt, "search", " Repositories ", "Loading packages…", "Loading packages…", "LOADING", cCyan)
			r.resetFilter(rt)
			r.restore = ""
			r.startSearchTask(rt, "", 0)
		}
		if submit {
			r.listFocus(rt)
		}
		return
	}
	if r.activeMode != "search" {
		r.switchToSearch(rt)
		r.resetFilter(rt)
		_ = rt.SetFocus("search_box")
	}
	if submit {
		if len(r.history) == 0 || r.history[len(r.history)-1] != q {
			r.history = append(r.history, q)
			if len(r.history) > 25 {
				r.history = r.history[1:]
			}
		}
		r.historyIndex = len(r.history)
		r.startSearchTask(rt, q, 0)
		_ = rt.SetFocus(r.tableID())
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
	if r.lastSearch != query {
		r.pin = false
		r.lastSearch = query
		r.restore = ""
		_ = rt.Patch(r.tableID(), map[string]any{"hidden": false})
	}
	r.searchID++
	id := r.searchID
	demo := r.cfg.TestMode
	if query == "" {
		if demo {
			_ = r.loadTestRows(rt)
			return
		}
		setStatus(rt, "Loading repositories and AUR index…", "LOADING", cCyan)
	}
	_, err := rt.StartTaskDebounced("search", delay, "search_done", func(ctx context.Context) (map[string]any, error) {
		if query == "" {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			result := map[string]any{"query": "", "request": fmt.Sprint(id), "catalog": true}
			rows, err := r.mgr.Search(ctx, "", func(repo []service.PackageRow) {
				if ctx.Err() != nil {
					return
				}
				preview := searchResults("", repo[:min(len(repo), catalogPageSize)], true)
				preview["request"] = fmt.Sprint(id)
				preview["count"] = len(repo)
				r.sendAction("search_done", preview)
			})
			if err != nil {
				if len(rows) == 0 {
					result["error"] = err.Error()
				} else {
					result["warning"] = err.Error()
				}
			}
			return result, nil
		}
		if demo {
			var found []service.PackageRow
			for _, p := range demoRows() {
				if matches(p, "", strings.ToLower(query)) {
					found = append(found, p)
				}
			}
			return searchResults(query, found, false), nil
		}
		var aurDelay time.Duration
		if delay > 0 {
			aurDelay = 900*time.Millisecond - delay
		}
		rows, err := r.mgr.SearchWithDelay(ctx, query, aurDelay, func(repoRows []service.PackageRow) {
			if ctx.Err() != nil {
				return
			}
			result := searchResults(query, repoRows, true)
			result["request"] = fmt.Sprint(id)
			r.sendAction("search_done", result)
		})
		if err != nil {
			if len(rows) > 0 {
				result := searchResults(query, rows, false)
				result["warning"] = err.Error()
				return result, nil
			}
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
		size += len(`["","","","",""],`) + len(row.Repo) + len(row.Name) + len(row.Ver) + len(row.Status) + len(row.Stats) + len(row.Description) + len(row.Installed) + len(row.Reason) + len(row.Metadata) + len(row.URL) + 16
		if size > tableBudgetBytes {
			rows = rows[:min(previewLimit, i)]
			break
		}
	}
	return map[string]any{"rows": rowsToAny(rows), "count": total, "query": query, "partial": partial}
}

func (r *Runner) onSearchDone(rt *tui.Runtime, payload any) {
	if id := payloadString(payload, "request", ""); id != "" && id != fmt.Sprint(r.searchID) {
		return
	}
	query := payloadString(payload, "query", "")
	if r.activeMode != "search" || !strings.EqualFold(query, strings.TrimSpace(rt.String("search_query"))) {
		return
	}
	partial := payloadBool(payload, "partial", false)
	// A repo-only preview can drop the selected AUR package and clamp
	// the saved scroll offset. Wait for the full result on restoration.
	if partial && (r.restore != "" || r.pin && r.selectedPkg != "") {
		return
	}
	if !partial {
		r.searchID++ // Ignore a queued repository preview after the final response.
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
		r.all = nil
		r.visible = nil
		r.restore = ""
		r.clearResults(rt, "Search failed: "+errMsg)
		setStatus(rt, "Search failed: "+errMsg, "ERROR", cRed)
		return
	}
	if payloadBool(payload, "catalog", false) {
		catalog := r.mgr.CachedCatalog()
		if len(catalog) == 0 {
			r.all, r.visible, r.restore = nil, nil, ""
			r.clearResults(rt, "No repository packages. Ctrl+R to retry.")
			setStatus(rt, "Repository catalog empty", "EMPTY", cMuted)
			return
		}
		r.acceptPackages(rt, catalog, true)
		if warning := payloadString(payload, "warning", ""); warning != "" {
			setStatus(rt, warning, "PARTIAL", cYellow)
			return
		}
		setStatus(rt, fmt.Sprintf("%d packages · Type to search repos and AUR", len(catalog)), "READY", cGreen)
		return
	}
	if count > 0 {
		r.acceptRows(rt, rows)

		if warning := payloadString(payload, "warning", ""); warning != "" {
			_ = rt.Patch("table_panel", map[string]any{"title": " " + strings.SplitN(warning, ":", 2)[0] + " "})
			setStatus(rt, warning, "PARTIAL", cYellow)
		} else if partial && query == "" {
			setStatus(rt, fmt.Sprintf("%d repo packages · loading AUR index…", total), "LOADING", cCyan)
		} else if partial {
			setStatus(rt, fmt.Sprintf("%d repo · searching AUR", count), "SEARCHING", cCyan)
		} else {
			setStatus(rt, fmt.Sprintf("Found %d packages", max(total, count)), "DONE", cGreen)
		}
		return
	}
	if !partial {
		r.all = nil
		r.visible = nil
		r.restore = ""
		r.clearResults(rt, "No packages found for query.")
		setStatus(rt, "No packages found", "EMPTY", cMuted)
	}
}
