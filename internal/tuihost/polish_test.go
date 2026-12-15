package tuihost

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/VintlGvard/paku/internal/service"
	"github.com/gdamore/tcell/v2"
)

func TestCatalogNavigation(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	r.onSearchInput(rt, nil, true)
	if rt.Focus() != "pkg_table" {
		t.Fatal("empty submit should focus the catalog")
	}
	rows := make([]service.PackageRow, 401)
	for i := range rows {
		rows[i].Name = fmt.Sprintf("pkg%03d", i)
	}
	r.acceptPackages(rt, rows, true)
	for _, step := range []struct {
		key  rune
		name string
	}{{']', "pkg200"}, {']', "pkg400"}, {']', "pkg400"}, {'[', "pkg200"}} {
		if err := rt.Key(tcell.NewEventKey(tcell.KeyRune, step.key, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
		if r.selectedPkg != step.name || len(r.visible) > 200 {
			t.Fatalf("key %c: %s (%d rows)", step.key, r.selectedPkg, len(r.visible))
		}
	}
	r.filter = "pkg400"
	r.applyFilter(rt)
	if len(r.visible) != 1 || r.selectedPkg != "pkg400" {
		t.Fatal("filter must cover all pages")
	}
}

func TestTabPositionAndCompactInspector(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(80, 15)
	draw := func() { rt.Layout(80, 15); rt.Draw(screen, "") }
	act := func(a string) {
		t.Helper()
		if err := rt.Action(a, nil); err != nil {
			t.Fatal(a, err)
		}
		draw()
	}
	draw()
	act("resize")
	if !isNodeHidden(rt, "inspector_panel") {
		t.Fatal("expected single pane")
	}
	_ = rt.SetFocus("pkg_table")
	for range 9 {
		if err := rt.Key(tcell.NewEventKey(tcell.KeyDown, 0, 0)); err != nil {
			t.Fatal(err)
		}
		draw()
	}
	before := rt.State("pkg_table")
	if before.Scroll == 0 || r.selectedPkg != "spotify" {
		t.Fatalf("expected scroll before switch: %+v %s", before, r.selectedPkg)
	}
	act("mode_installed")
	act("mode_search")
	after := rt.State("pkg_table")
	if before.Selected != after.Selected || before.Scroll != after.Scroll || r.selectedPkg != "spotify" {
		t.Fatalf("before %+v after %+v %s", before, after, r.selectedPkg)
	}
	act("on_pkg_select")
	if rt.Focus() != "inspector_viewport" || !isNodeHidden(rt, "table_panel") {
		t.Fatal(rt.Focus())
	}
	act("handle_escape")
	if rt.Focus() != "pkg_table" || isNodeHidden(rt, "table_panel") {
		t.Fatal(rt.Focus())
	}
	act("mode_orphans")
	if !strings.Contains(cellText(rt.Node("table_panel").Props["title"]), "0.50 MiB") {
		t.Fatal(rt.Node("table_panel").Props["title"])
	}
}

func TestDependenciesAndRecipeSearch(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	rt.Layout(120, 30)
	act := func(a string) {
		t.Helper()
		if err := rt.Action(a, nil); err != nil {
			t.Fatal(a, err)
		}
	}
	act("show_info")
	act("dep_next")
	act("dep_open")
	if r.card.name != "gcc-libs" || r.selectedPkg != "neovim" {
		t.Fatal(r.card, r.selectedPkg)
	}
	act("open_confirm_remove")
	if r.pendingCmd != nil {
		t.Fatal("dependency view targeted parent package")
	}
	act("dep_back")
	if r.card.name != "neovim" || r.card.index != 1 {
		t.Fatal(r.card)
	}
	act("toggle_pkgbuild")
	act("find_recipe")
	if err := rt.Action("find_submit", map[string]any{"value": "PKGNAME"}); err != nil {
		t.Fatal(err)
	}
	if len(r.hits) < 2 || rt.Focus() != "inspector_viewport" {
		t.Fatal(r.hits, rt.Focus())
	}
	act("prev_hit")
	if r.hit != len(r.hits)-1 {
		t.Fatal("backward wrap")
	}
	act("next_hit")
	if r.hit != 0 {
		t.Fatal("forward wrap")
	}
	act("toggle_pkgbuild")
	if len(r.hits) > 0 || r.recipe != "" {
		t.Fatal("stale search")
	}
	c := parseCard("a", "Name : a\nVersion : 2\nDepends On : b>=1 c\n             d=4\nRequired By : z", "")
	if strings.Join(c.deps, ",") != "b,c,d" || !strings.Contains(c.text, "Required By: z") {
		t.Fatal(c)
	}
}

func TestFilterSurvivesTabs(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	rt.Layout(110, 25)
	for _, cmd := range []string{"mode_installed", "filter", "filter_change", "mode_updates", "mode_installed"} {
		if err := rt.Action(cmd, map[string]any{"value": "ripgrep"}); err != nil {
			t.Fatal(cmd, err)
		}
	}
	if r.filter != "ripgrep" || len(r.visible) != 1 || r.current.Name != "ripgrep" {
		t.Fatal(r.filter, r.visible)
	}
}

func TestPhaseAndForceGuard(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	r.onExecStart(rt, nil)
	r.onExecChunk(rt, map[string]any{"chunk": "downloading 1 MiB / 2 MiB (50%)\n"})
	if isNodeHidden(rt, "exec_progress") {
		t.Fatal("missing measured progress")
	}
	r.onExecChunk(rt, map[string]any{"chunk": "==> Starting build()...\n"})
	if !isNodeHidden(rt, "exec_progress") {
		t.Fatal("stale progress")
	}
	for _, delay := range []time.Duration{0, time.Second, 6 * time.Second} {
		if delay != 0 {
			r.interrupted = time.Now().Add(-delay)
		}
		if err := rt.Action("force_exec", nil); err != nil {
			t.Fatal(err)
		}
		if r.forceUntil.IsZero() != (delay < 5*time.Second) {
			t.Fatal(delay)
		}
	}
}

func BenchmarkCard(b *testing.B) {
	raw := fmt.Sprintf("Name : foo\nVersion : 2\nDescription : %s\nDepends On : foo>=2 bar baz\nRequired By : qux\n", strings.Repeat("x", 100))
	for b.Loop() {
		parseCard("foo", raw, "")
	}
}

func TestInventoryRows(t *testing.T) {
	rows := []service.PackageRow{{Repo: "repo", Name: "foo", Size: "1.2 MiB", Reason: "explicit", Status: "installed"}}
	if got := decodeRows(rowsToAny(rows)); len(got) != 1 || got[0] != rows[0] {
		t.Fatal(got)
	}
}

func TestSearchRestoresAURAfterRepoPreview(t *testing.T) {
	r := NewRunner(Config{TestMode: true})
	rt := newTestRuntime(t, r)
	defer rt.Close()
	rt.Layout(120, 30)
	r.activeMode = "search"
	r.restore = "example-bin"
	repo := service.PackageRow{Name: "example", Repo: "extra"}
	aur := service.PackageRow{Name: "example-bin", Repo: "aur"}
	r.onSearchDone(rt, searchResults("", []service.PackageRow{repo}, true))
	if r.restore != aur.Name {
		t.Fatal("repo preview consumed saved selection")
	}
	r.onSearchDone(rt, searchResults("", []service.PackageRow{repo, aur}, false))
	if r.selectedPkg != aur.Name {
		t.Errorf("want %s got %s", aur.Name, r.selectedPkg)
	}
}
