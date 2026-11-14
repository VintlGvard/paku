package tuihost

import (
	"strings"
	"testing"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/gdamore/tcell/v2"
)

func newTestRuntime(t *testing.T, r *Runner) *tui.Runtime {
	t.Helper()
	rt, err := tui.LoadView(
		buildRootView(),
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
	)
	if err != nil {
		t.Fatalf("LoadView failed: %v", err)
	}
	r.onReady(rt)
	return rt
}

func TestPureGoViewLayoutAndFocus(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()

	rt.Layout(120, 36)

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("SimulationScreen Init failed: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(120, 36)
	rt.Draw(screen, "")

	if focus := rt.Focus(); focus != "search_box" {
		t.Fatalf("expected initial focus on search_box, got %q", focus)
	}

	tableNode := rt.Node("pkg_table")
	if tableNode == nil {
		t.Fatal("pkg_table node not found")
	}
	rows, _ := tableNode.Props["rows"].([]any)
	if len(rows) == 0 {
		t.Fatal("expected demo rows in TestMode")
	}

	if err := rt.Action("toggle_help", nil); err != nil {
		t.Fatalf("toggle_help failed: %v", err)
	}
	helpNode := rt.Node("help_modal")
	if helpNode == nil || helpNode.Props["hidden"] != false {
		t.Fatalf("expected help_modal visible after toggle_help, got %+v", helpNode)
	}
	if err := rt.Action("toggle_help", nil); err != nil {
		t.Fatalf("toggle_help close failed: %v", err)
	}
	helpNode = rt.Node("help_modal")
	if helpNode == nil || helpNode.Props["hidden"] != true {
		t.Fatalf("expected help_modal hidden after second toggle_help, got %+v", helpNode)
	}
}

func TestKeybindingsF4F5AndModals(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	rt.Layout(120, 36)

	if err := rt.Key(tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone)); err != nil {
		t.Fatalf("F5 key dispatch failed: %v", err)
	}
	inspectorNode := rt.Node("inspector_panel")
	if inspectorNode == nil || !strings.Contains(cellText(inspectorNode.Props["title"]), "(Info)") {
		t.Fatalf("expected F5 to inspect package info, got inspector_panel %v", inspectorNode)
	}

	if err := rt.Key(tcell.NewEventKey(tcell.KeyF4, 0, tcell.ModNone)); err != nil {
		t.Fatalf("F4 key dispatch failed: %v", err)
	}
	confirmNode := rt.Node("confirm_modal")
	if confirmNode == nil || confirmNode.Props["hidden"] != false {
		t.Fatalf("expected F4 to open confirm_modal for system upgrade")
	}
	actionNode := rt.Node("confirm_action_text")
	if actionNode == nil || !strings.Contains(cellText(actionNode.Props["text"]), "Upgrade") {
		t.Fatalf("expected confirm_action_text to mention Upgrade, got %v", actionNode)
	}

	if err := rt.Action("close_confirm_modal", nil); err != nil {
		t.Fatalf("close_confirm_modal failed: %v", err)
	}
	if err := rt.Action("open_confirm_clean_cache", nil); err != nil {
		t.Fatalf("open_confirm_clean_cache failed: %v", err)
	}
	actionNode = rt.Node("confirm_action_text")
	if actionNode == nil || !strings.Contains(cellText(actionNode.Props["text"]), "Cache") {
		t.Fatalf("expected confirm_action_text to mention Cache, got %v", actionNode)
	}

	if err := rt.Action("close_confirm_modal", nil); err != nil {
		t.Fatalf("close_confirm_modal failed: %v", err)
	}
	if err := rt.Action("open_confirm_clean_orphans", nil); err != nil {
		t.Fatalf("open_confirm_clean_orphans failed: %v", err)
	}
	actionNode = rt.Node("confirm_action_text")
	if actionNode == nil || !strings.Contains(cellText(actionNode.Props["text"]), "Orphan") {
		t.Fatalf("expected confirm_action_text to mention Orphan, got %v", actionNode)
	}
}

func TestUpdatesFlow(t *testing.T) {
	r := NewRunner(Config{TestMode: false})
	rt := newTestRuntime(t, r)
	defer rt.Close()

	if err := rt.Action("mode_updates", map[string]any{}); err != nil {
		t.Fatalf("mode_updates action failed: %v", err)
	}

	select {
	case res := <-rt.TaskResults():
		if err := rt.HandleTask(res); err != nil {
			t.Fatalf("HandleTask failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for updates_done task result")
	}

	tableNode := rt.Node("pkg_table")
	if tableNode == nil {
		t.Fatal("pkg_table node not found")
	}
	rows, _ := tableNode.Props["rows"].([]any)
	t.Logf("pkg_table has %d rows", len(rows))
}

func TestFilterInputDuringExec(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	esc := tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)

	got := r.filterInput(esc)
	keyGot, ok := got.(*tcell.EventKey)
	if !ok || keyGot.Key() != tcell.KeyEscape {
		t.Fatalf("expected Escape unchanged when idle, got %v", got)
	}

	r.execRunning.Store(true)
	got = r.filterInput(esc)
	keyGot, ok = got.(*tcell.EventKey)
	if !ok || keyGot.Key() != tcell.KeyF10 {
		t.Fatalf("expected Escape remapped to F10 during execution, got %v", got)
	}
}

func TestProgressTrackerAndParsers(t *testing.T) {
	var tr execProgressTracker
	tr.reset()

	up := tr.processChunk("Total Download Size: 10.00 MiB\n")
	if up.progressChanged {
		t.Fatal("total size header should not immediately advance percent")
	}
	if !tr.downloadActive || tr.totalDownloadMB != 10.0 {
		t.Fatalf("expected downloadActive=true total=10.0, got active=%v total=%v", tr.downloadActive, tr.totalDownloadMB)
	}

	up = tr.processChunk(" 5.00 MiB  1.20 MiB/s 00:04 [######-----]\n")
	if !up.progressChanged || up.percent != 0.5 {
		t.Fatalf("expected 50%% progress from singleSize, got changed=%v pct=%v", up.progressChanged, up.percent)
	}

	up = tr.processChunk("==> Starting build()...\n")
	if !up.hasStatus || up.statusText != "Building package..." {
		t.Fatalf("expected building status, got %+v", up)
	}

	cleaned := cleanTerminalChunk("\x1b[32mhello\x1b[0m\r\nworld\r")
	if cleaned != "hello\nworld\n" {
		t.Fatalf("unexpected cleaned chunk: %q", cleaned)
	}
}

func TestCLIArgsAndWebURLValidation(t *testing.T) {
	cfg, _, proxy := parseCLIArgs([]string{"--demo", "neovim"})
	if proxy || !cfg.TestMode || cfg.InitialQuery != "neovim" {
		t.Fatalf("unexpected parseCLIArgs result for demo: cfg=%+v proxy=%v", cfg, proxy)
	}

	_, passthrough, proxy := parseCLIArgs([]string{"-Syu", "git"})
	if !proxy || len(passthrough) != 2 || passthrough[0] != "-Syu" {
		t.Fatalf("expected yay passthrough for -Syu, got proxy=%v passthrough=%v", proxy, passthrough)
	}

	cfg, _, proxy = parseCLIArgs([]string{"--check"})
	if proxy || !cfg.CheckOnly {
		t.Fatalf("expected CheckOnly=true for --check, got cfg=%+v proxy=%v", cfg, proxy)
	}

	if !isValidWebURL("https://archlinux.org/packages/") {
		t.Fatal("expected valid https URL")
	}
	if isValidWebURL("javascript:alert(1)") || isValidWebURL("file:///etc/passwd") || isValidWebURL("") {
		t.Fatal("expected unsafe/empty URLs to be rejected")
	}
}
