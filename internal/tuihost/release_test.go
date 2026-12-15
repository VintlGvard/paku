package tuihost

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/VintlGvard/paku/internal/pacman"
	"github.com/VintlGvard/paku/internal/service"
	"github.com/gdamore/tcell/v2"
)

func TestMixedMarks(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	r.marked = map[string]pacman.Status{"vim": "installed", "spotify": "-", "rg": pacman.Update, "other": "local newer"}
	r.openConfirmInstall(rt)
	if !slices.Equal(r.pendingCmd, []string{"yay", "-S", "--needed", "--color=never", "--", "rg", "spotify"}) {
		t.Fatal(r.pendingCmd)
	}
	if !strings.Contains(cellText(rt.Node("confirm_targets_text").Props["text"]), "Skipped: other, vim") {
		t.Fatal("missing skipped list")
	}
	r.openConfirmRemove(rt)
	if !slices.Equal(r.pendingCmd, []string{"yay", "-R", "--color=never", "--", "other", "rg", "vim"}) {
		t.Fatal(r.pendingCmd)
	}
	r.completedTargets = []string{"vim"}
	r.onExecDone(rt, map[string]any{"exitCode": 1})
	if len(r.marked) != 4 {
		t.Fatal("failed transaction lost marks")
	}
	r.completedTargets = []string{"vim"}
	r.onExecDone(rt, map[string]any{"exitCode": 0})
	if len(r.marked) != 3 || r.marked["vim"] != "" {
		t.Fatal(r.marked)
	}
}

func TestRunningConsoleGuard(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	r.execRunning.Store(true)
	_ = rt.Patch("output_modal", map[string]any{"hidden": false})
	r.closeOutputModal(rt)
	if !r.execRunning.Load() || isNodeHidden(rt, "output_modal") {
		t.Fatal("running console detached")
	}
	for _, key := range []tcell.Key{tcell.KeyCtrlC, tcell.KeyCtrlQ, tcell.KeyEscape} {
		if r.filterInput(tcell.NewEventKey(key, 0, 0)).(*tcell.EventKey).Key() != tcell.KeyF10 {
			t.Fatal(key)
		}
	}
	if err := rt.Action("cancel_exec", nil); err != nil {
		t.Fatal(err)
	}
	if time.Now().After(r.stopUntil) {
		t.Fatal("interrupt was not armed")
	}
	if err := rt.Action("cancel_exec", nil); err != nil {
		t.Fatal(err)
	}
	if !r.stopUntil.IsZero() || !r.execRunning.Load() {
		t.Fatal("interrupt must wait for process exit")
	}
}

func TestFilterAndMarkIdentity(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	rt.Layout(80, 24)
	if err := rt.Action("toggle_mark", nil); err != nil {
		t.Fatal(err)
	}
	rows := rt.Node(r.tableID()).Props["rows"].([]any)
	if !strings.Contains(cellText(rows[0].([]any)[1]), "[x] neovim") || r.selectedPkg != "neovim" {
		t.Fatal(rows[0])
	}
	if err := rt.Action("filter", nil); err != nil {
		t.Fatal(err)
	}
	if err := rt.Action("filter_change", map[string]any{"value": "spotify"}); err != nil {
		t.Fatal(err)
	}
	if len(r.visible) != 1 || r.selectedPkg != "spotify" {
		t.Fatal(r.visible, r.selectedPkg)
	}
	if err := rt.Action("handle_escape", nil); err != nil {
		t.Fatal(err)
	}
	if len(r.visible) != len(demoRows()) || len(r.marked) != 1 {
		t.Fatal(r.visible)
	}
	if err := rt.Action("clear_marks", nil); err != nil {
		t.Fatal(err)
	}
	if len(r.marked) != 0 {
		t.Fatal("marks retained")
	}
}

func TestPartialSearchAndSelection(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	_ = rt.Set("search_query", "vim")
	rows := []service.PackageRow{{Repo: "extra", Name: "neovim", Status: pacman.Installed, Description: "Editor"}}
	r.onSearchDone(rt, searchResults("vim", rows, true))
	r.pin = true
	rows = append([]service.PackageRow{{Repo: "aur", Name: "vim", Status: pacman.Available}}, rows...)
	result := searchResults("vim", rows, false)
	result["warning"] = "AUR unavailable: timeout"
	r.onSearchDone(rt, result)
	if r.selectedPkg != "neovim" || !strings.Contains(cellText(rt.Node("table_panel").Props["title"]), "unavailable") {
		t.Fatal(r.selectedPkg)
	}
	if !strings.Contains(cellText(rt.Node("inspector_viewport").Props["text"]), "Editor") {
		t.Fatal("lost description")
	}
}

func TestCLIEntryPoints(t *testing.T) {
	for _, mode := range []string{"installed", "orphans", "updates"} {
		cfg, _, proxy := parseCLIArgs([]string{"--" + mode})
		if proxy || cfg.InitialMode != mode {
			t.Fatal(cfg)
		}
	}
	cfg, _, proxy := parseCLIArgs([]string{"test", "package"})
	if proxy || cfg.TestMode || cfg.InitialQuery != "test package" {
		t.Fatal(cfg)
	}
	args := []string{"-S", "--needed", "--", "test"}
	_, got, proxy := parseCLIArgs(args)
	if !proxy || !slices.Equal(args, got) {
		t.Fatal(got)
	}
}

func BenchmarkPreview(b *testing.B) {
	rows := make([]service.PackageRow, 24000)
	for i := range rows {
		rows[i] = service.PackageRow{Repo: "extra", Name: "example-pkg", Ver: "1.2.3-1", Description: "Description of this package", Status: pacman.Installed}
	}
	b.ReportAllocs()
	for b.Loop() {
		searchResults("a", rows, false)
	}
}

func TestConsoleInteractiveProcess(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$@" > "$0.args"
echo ready > "$0.ready"
read -r answer
printf '%s' "$answer" > "$0.reply"
`
	path := filepath.Join(bin, "yay")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	r := NewRunner(Config{})
	done := make(chan struct{})
	go func() { defer close(done); r.executeCommandAsync([]string{"yay", "-S", "--", "test-pkg"}, "") }()
	deadline := time.After(5 * time.Second)
	for {
		if _, err := os.Stat(path + ".ready"); err == nil {
			r.mu.Lock()
			active := r.activeRunning
			r.mu.Unlock()
			if active {
				break
			}
		}
		select {
		case <-done:
			t.Fatal("process exited before prompt")
		case <-deadline:
			r.cancelActiveExec()
			t.Fatal("no prompt")
		case <-time.After(5 * time.Millisecond):
		}
	}
	r.writeExecStdin("n")
	select {
	case <-done:
	case <-deadline:
		r.cancelActiveExec()
		t.Fatal("process failed to finish")
	}
	for suffix, want := range map[string]string{".reply": "n", ".args": "-S\n--color=never\n--\ntest-pkg\n"} {
		got, err := os.ReadFile(path + suffix)
		if err != nil || string(got) != want {
			t.Fatal(suffix, string(got), err)
		}
	}
}

func TestResponsiveTable(t *testing.T) {
	for _, width := range []int{80, 120, 160} {
		r := NewRunner(Config{TestMode: true})
		rt := newTestRuntime(t, r)
		rt.Layout(width, 30)
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(width, 30)
		for _, tab := range []string{"mode_installed", "mode_orphans", "mode_updates", "mode_search"} {
			if err := rt.Action(tab, nil); err != nil {
				t.Fatal(width, tab, err)
			}
			rt.Layout(width, 30)
			rt.Draw(screen, "")
			table := rt.Node(r.tableID())
			rows := table.Props["rows"].([]any)
			if len(rows) == 0 || len(rows[0].([]any)) != len(table.Props["columns"].([]any)) {
				t.Fatal(width, tab, rows)
			}
			if r.selectedPkg != cellText(rows[rt.State(r.tableID()).Selected].([]any)[1]) {
				t.Fatal(width, tab, r.selectedPkg)
			}
		}
		screen.Fini()
		rt.Close()
	}
}
