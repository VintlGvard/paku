package tuihost

import (
	"os"
	"testing"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/service"
)

func TestAppFileResolution(t *testing.T) {
	path := resolveAppFile("")
	if path == "" {
		t.Fatal("expected non-empty path for default app file")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("resolved app file %q does not exist: %v", path, err)
	}
}

func TestTUIHostFlows(t *testing.T) {
	source, err := os.ReadFile("../../ui/app.lua")
	if err != nil {
		t.Fatalf("failed to read ui/app.lua: %v", err)
	}

	t.Run("UpdatesFlow", func(t *testing.T) {
		mgr := service.NewManager()
		r := &Runner{
			mgr: mgr,
			cfg: Config{TestMode: false},
		}

		rt, err := tui.LoadNamed(string(source), "ui/app.lua")
		if err != nil {
			t.Fatalf("failed to load runtime: %v", err)
		}
		defer rt.Close()

		for _, ev := range rt.DrainEvents() {
			if err := r.handleEvent(rt, ev); err != nil {
				t.Fatalf("init handleEvent failed: %v", err)
			}
		}

		err = rt.Action("mode_updates", map[string]any{})
		if err != nil {
			t.Fatalf("mode_updates action failed: %v", err)
		}

		for _, ev := range rt.DrainEvents() {
			if err := r.handleEvent(rt, ev); err != nil {
				t.Fatalf("handleEvent failed: %v", err)
			}
		}

		select {
		case res := <-rt.TaskResults():
			err = rt.HandleTask(res)
			if err != nil {
				t.Fatalf("HandleTask failed: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for updates_done task result")
		}

		tableNode := rt.Node("pkg_table")
		if tableNode == nil {
			t.Fatal("pkg_table node not found")
		}
		rows, _ := tableNode.Props["rows"].([]any)
		t.Logf("pkg_table has %d rows", len(rows))
	})
}
