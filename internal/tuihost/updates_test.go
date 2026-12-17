package tuihost

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/pacman"
	"github.com/VintlGvard/paku/internal/service"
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

func TestStaleInspectorResults(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	name := r.selectedPkg
	r.togglePKGBUILD(rt)
	r.onInfoDone(rt, map[string]any{"name": name, "info": "late"})
	if !strings.Contains(cellText(rt.Node("inspector_viewport").Props["text"]), "pkgname=") {
		t.Error("late details replaced PKGBUILD")
	}
	r.onSearchDone(rt, map[string]any{"rows": []any{}})
	r.onPKGBUILDDone(rt, map[string]any{"name": name, "pkgbuild": "late"})
	if r.pkgURL != "" || !strings.Contains(cellText(rt.Node("inspector_viewport").Props["text"]), "No packages") {
		t.Error("empty search retained previous package")
	}
}

func BenchmarkProgress(b *testing.B) {
	raw := strings.Repeat("\x1b[32mCompiling example v1.2.3\x1b[0m\r\n", 100)
	var tracker execProgressTracker
	tracker.reset()
	for b.Loop() {
		tracker.processChunk(cleanTerminalChunk(raw))
	}
}

func TestDemoTabsAndInspector(t *testing.T) {
	rt := newTestRuntime(t, NewRunner(Config{TestMode: true}))
	defer rt.Close()

	for _, step := range []struct{ action, want string }{
		{"mode_updates", "neovim"},
		{"mode_installed", "neovim"},
		{"mode_orphans", "libunwind"},
		{"toggle_pkgbuild", "pkgname=libunwind"},
		{"toggle_pkgbuild", "libunwind  1.8.1-1"},
	} {
		if err := rt.Action(step.action, nil); err != nil {
			t.Fatalf("%s: %v", step.action, err)
		}
		text, _ := rt.Node("inspector_viewport").Props["text"].(string)
		if !strings.Contains(text, step.want) || !isNodeHidden(rt, "busy_spinner") {
			t.Fatalf("%s: expected completed preview of %q, got %q", step.action, step.want, text)
		}
	}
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

	tableNode := rt.Node(r.tableID())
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
	bin := t.TempDir()
	for name, script := range map[string]string{
		"yay":    "echo ' -> status 429: Rate limit reached' >&2\nexit 1",
		"pacman": "[ \"$1\" = -Qu ] || exit 1\necho 'bash 5.3-1 -> 5.3-2'",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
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

	tableNode := rt.Node(r.tableID())
	if tableNode == nil {
		t.Fatal("pkg_table node not found")
	}
	rows, _ := tableNode.Props["rows"].([]any)
	if len(rows) != 1 || r.selectedPkg != "bash" {
		t.Fatalf("expected repository updates despite AUR rate limit, got %v", rows)
	}
	if repo, _, _, _, _ := extractRow(rows[0]); repo != "repo" {
		t.Fatalf("pacman update labeled %q", repo)
	}
	if !strings.Contains(cellText(rt.Node("table_panel").Props["title"]), "AUR unavailable") {
		t.Fatal("expected a visible warning about partial results")
	}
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

func TestLongTransactionShowsPrompt(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(120, 30)
	if err := rt.Patch("output_modal", map[string]any{"hidden": false}); err != nil {
		t.Fatal(err)
	}
	rt.Layout(120, 30)
	rt.Draw(screen, "")
	r.onExecStart(rt, map[string]any{"cmd": "yay -Syu"})
	for _, chunk := range []string{strings.Repeat("package 1 -> 2\n", 70), "Total Download Size: 10.00 MiB\nTotal Installed Size: 2.90 MiB\n", ":: Proceed with installation? [Y/n] "} {
		if err := rt.Action("on_exec_chunk", map[string]any{"chunk": chunk}); err != nil {
			t.Fatal(err)
		}
		rt.Layout(120, 30)
		rt.Draw(screen, "")
	}
	if rt.State("exec_output_viewport").Scroll == 0 || !rt.IsAtBottom("exec_output_viewport") {
		t.Error("confirmation prompt below visible transaction log")
	}
	if !isNodeHidden(rt, "exec_progress") || r.tracker.progress != 0 {
		t.Error("package size summary shown as download progress")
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

func TestNormalizeExecArgsAndLocaleEnv(t *testing.T) {
	got := normalizeExecArgs([]string{"yay", "-S", "--", "ripgrep", "-weird"})
	dash := slices.Index(got, "--")
	if dash < 0 {
		t.Fatalf("expected -- separator preserved, got %v", got)
	}
	if slices.Contains(got[:dash], "--noconfirm") || slices.Contains(got[:dash], "--answerdiff") || !slices.Contains(got[:dash], "--color=never") {
		t.Fatalf("expected flags placed before --, got %v", got)
	}
	if got[dash+1] != "ripgrep" || got[dash+2] != "-weird" {
		t.Fatalf("expected targets preserved after --, got %v", got)
	}

	gotEq := normalizeExecArgs([]string{"yay", "-Syu", "--answerclean=All", "--answerdiff=None"})
	if slices.Contains(gotEq, "--answerclean") && slices.Contains(gotEq, "All") {
		t.Fatalf("did not expect duplicate answerclean flag: %v", gotEq)
	}

	t.Setenv("LC_ALL", "ru_RU.UTF-8")
	env := pacman.EnvWithLocaleC()
	lcCount := 0
	for _, e := range env {
		if strings.HasPrefix(e, "LC_ALL=") {
			lcCount++
			if e != "LC_ALL=C" {
				t.Fatalf("expected LC_ALL=C, got %q", e)
			}
		}
	}
	if lcCount != 1 {
		t.Fatalf("expected single LC_ALL entry, got %d", lcCount)
	}
}

func TestUTF8TailAndMultiLineProgress(t *testing.T) {
	sample := []byte("hello ✔")
	split := sample[:len(sample)-1]
	if tail := incompleteUTF8Tail(split); tail != 2 {
		t.Fatalf("expected incomplete tail of 2 bytes for split checkmark, got %d", tail)
	}
	if tail := incompleteUTF8Tail(sample); tail != 0 {
		t.Fatalf("expected 0 incomplete tail for valid UTF-8, got %d", tail)
	}

	longUTF8 := strings.Repeat("Пакет ✔ установлен\n", 10)
	trimmed := trimLogTail(longUTF8, 45)
	if !utf8.ValidString(trimmed) || !strings.HasPrefix(trimmed, "Пакет") {
		t.Fatalf("expected valid UTF-8 trimmed at line boundary, got %q", trimmed)
	}

	var tr execProgressTracker
	tr.reset()
	up := tr.processChunk("Total Download Size: 20.00 MiB\ndownloading packages... 10.0 MiB / 20.0 MiB (50%)\n:: Processing package changes...\n")
	if !up.progressChanged || up.percent != 0.5 {
		t.Fatalf("expected 50%% progress before Processing package changes line, got %+v", up)
	}
	if tr.downloadActive {
		t.Fatal("expected downloadActive=false after Processing package changes")
	}
}

func TestLiveSearchFromUpdates(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	for _, action := range []string{"mode_updates", "focus_search"} {
		if err := rt.Action(action, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, ch := range "rg" {
		if err := rt.Key(tcell.NewEventKey(tcell.KeyRune, ch, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
	}
	if r.activeMode != "search" || rt.Focus() != "search_box" || rt.TaskResults() == nil || isNodeHidden(rt, "busy_spinner") {
		t.Fatal("typing two characters should start a search without leaving the input")
	}
	if err := rt.Key(tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	if isNodeHidden(rt, "busy_spinner") {
		t.Fatal("a single character should still trigger live search")
	}
	if err := rt.Key(tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	if !isNodeHidden(rt, "busy_spinner") || len(r.visible) != len(demoRows()) || r.selectedPkg != demoRows()[0].Name {
		t.Fatal("clearing the query should cancel the search and restore the demo catalog")
	}
}

func TestCatalogStartupAndClear(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
-Q) echo 'bash 1';;
-Ss) echo 'core/bash 1';;
esac`
	if err := os.WriteFile(filepath.Join(bin, "pacman"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	r := NewRunner(Config{})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	awaitCatalog := func() {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for len(r.visible) == 0 {
			select {
			case result := <-rt.TaskResults():
				if err := rt.HandleTask(result); err != nil {
					t.Fatal(err)
				}
			case <-deadline:
				t.Fatal("catalog not loaded")
			}
		}
		if !r.inCatalog() || r.selectedPkg != "bash" || rt.Focus() != "search_box" {
			t.Fatalf("unexpected catalog selection %q focus %s", r.selectedPkg, rt.Focus())
		}
	}
	awaitCatalog()
	for _, key := range []*tcell.EventKey{tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone), tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone)} {
		if err := rt.Key(key); err != nil {
			t.Fatal(err)
		}
	}
	awaitCatalog()
}

func TestLocalUpdateSearch(t *testing.T) {
	r := NewRunner(Config{TestMode: true, InitialMode: "updates"})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	rt.Layout(120, 30)
	if isNodeHidden(rt, "filter_box") || !isNodeHidden(rt, "search_box") {
		t.Fatal("updates should show only local input")
	}
	for _, key := range "/code" {
		if err := rt.Key(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
	}
	if r.activeMode != "updates" || len(r.visible) != 1 || r.selectedPkg != "visual-studio-code-bin" || rt.String("search_query") != "" {
		t.Fatalf("unexpected filtered updates: %s %v", r.activeMode, r.visible)
	}
	if err := rt.Key(tcell.NewEventKey(tcell.KeyCtrlF, 0, tcell.ModCtrl)); err != nil {
		t.Fatal(err)
	}
	if r.activeMode != "search" || rt.Focus() != "search_box" {
		t.Fatal("Ctrl+F did not leave the local filter", rt.Focus())
	}
	if err := rt.Action("mode_updates", nil); err != nil {
		t.Fatal(err)
	}
	if r.filter != "code" || len(r.visible) != 1 || rt.String("local_filter") != "code" {
		t.Fatal("lost updates filter")
	}
}

func TestBroadSearchPreview(t *testing.T) {
	rt := newTestRuntime(t, NewRunner(Config{TestMode: true}))
	defer rt.Close()
	if err := rt.Set("search_query", "a"); err != nil {
		t.Fatal(err)
	}
	matches := make([]service.PackageRow, 24000)
	for i := range matches {
		matches[i] = service.PackageRow{Repo: "extra", Name: "example-package", Ver: "2026.1.0-1", Status: "-"}
	}
	for _, partial := range []bool{true, false} {
		if err := rt.Action("search_done", searchResults("a", matches, partial)); err != nil {
			t.Fatal(err)
		}
		rows, _ := rt.Node("pkg_table").Props["rows"].([]any)
		title := cellText(rt.Node("table_panel").Props["title"])
		if len(rows) == 0 || !strings.Contains(title, "of 24000") {
			t.Fatalf("expected a preview with the full match count, got %d rows and %q", len(rows), title)
		}
	}
}

func TestLiveResultsFollowHighlightedRow(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	rt.Layout(80, 24)
	if err := rt.SetFocus("pkg_table"); err != nil {
		t.Fatal(err)
	}
	if err := rt.Key(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	if err := rt.Set("search_query", "vim"); err != nil {
		t.Fatal(err)
	}
	rows := []service.PackageRow{{Name: "vim"}, {Name: "neovim"}}
	if err := rt.Action("search_done", map[string]any{"query": "vim", "rows": rowsToAny(rows)}); err != nil {
		t.Fatal(err)
	}
	rt.Layout(80, 24)
	want := rows[rt.State("pkg_table").Selected].Name
	if r.selectedPkg != want {
		t.Fatalf("highlighted %q but the action targets %q", want, r.selectedPkg)
	}
}

func TestLateSearchErrorKeepsCurrentResults(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	if err := rt.Set("search_query", "neo"); err != nil {
		t.Fatal(err)
	}
	setBusy(rt, true)
	if err := rt.Action("search_done", map[string]any{"query": "rg", "error": "timeout"}); err != nil {
		t.Fatal(err)
	}
	if r.selectedPkg != "neovim" || isNodeHidden(rt, "busy_spinner") {
		t.Fatal("an old failure must not clear current results or stop a newer search")
	}
}

func TestStaleSearchAndConcurrentGuard(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()

	_ = rt.Patch("pkg_table", map[string]any{"rows": []any{}})
	_ = rt.Set("search_query", "")
	err := rt.Action("search_done", map[string]any{
		"query":   "neovim",
		"partial": true,
		"rows":    rowsToAny([]service.PackageRow{{Repo: "extra", Name: "neovim", Ver: "1.0", Status: "-"}}),
	})
	if err != nil {
		t.Fatalf("search_done failed: %v", err)
	}
	tableNode := rt.Node("pkg_table")
	if rows, _ := tableNode.Props["rows"].([]any); len(rows) != 0 {
		t.Fatalf("expected stale partial search result ignored when search_query is empty, got %d rows", len(rows))
	}

	r.execRunning.Store(true)
	if err := rt.Action("open_confirm_upgrade", nil); err != nil {
		t.Fatalf("open_confirm_upgrade failed: %v", err)
	}
	if confirmNode := rt.Node("confirm_modal"); confirmNode == nil || confirmNode.Props["hidden"] != true {
		t.Fatal("expected confirm_modal not to open while execution is already running")
	}
}
