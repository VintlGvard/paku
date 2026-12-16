package tuihost

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/pacman"
	"github.com/VintlGvard/paku/internal/service"
	"github.com/gdamore/tcell/v2"
)

type Config struct {
	SocketPath   string
	InitialQuery string
	InitialMode  string
	CheckOnly    bool
	TestMode     bool
}

type Runner struct {
	card             card
	parents          []card
	rawInfo          bool
	recipe           string
	hits             []int
	hit              int
	interrupted      time.Time
	forceUntil       time.Time
	tabs             map[string]tabState
	restore          string
	detailOpen       bool
	mgr              *service.Manager
	cfg              Config
	mu               sync.Mutex
	program          *tui.Program
	activeCmd        *exec.Cmd
	activeStdin      io.WriteCloser
	activeCancel     context.CancelFunc
	activeRunning    bool
	testInputChan    chan string
	stopUntil        time.Time
	completedTargets []string
	execRunning      atomic.Bool

	marked         map[string]pacman.Status
	pendingCmd     []string
	execLog        string
	tracker        execProgressTracker
	showPassword   bool
	inspectMode    string
	activeMode     string
	selectedPkg    string
	selectedStatus pacman.Status
	pkgURL         string
	forceInspect   bool
	all, visible   []service.PackageRow
	current        service.PackageRow
	filter, scope  string
	pin            bool
	lastSearch     string
	history        []string
	historyIndex   int
	searchID       uint64
	catalogPage    int
	catalog        bool
	matchCount     int
}

func NewRunner(cfg Config) *Runner {
	return &Runner{
		tabs: make(map[string]tabState), mgr: service.NewManager(),
		cfg:         cfg,
		marked:      make(map[string]pacman.Status),
		inspectMode: "info",
		activeMode:  "search",
	}
}

func (r *Runner) Run() error {
	if !r.cfg.TestMode && !r.cfg.CheckOnly {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r.mgr.EnableIndex(ctx)
	}
	opts := []tui.Option{
		tui.WithView(buildRootView()),
		tui.WithInitialData(map[string]any{
			"search_query": "", "local_filter": "",
			"sudo_password":   "",
			"exec_input_text": "",
		}),
		tui.WithHandlers(r.actions()),
		tui.WithOnEvent(r.handleEvent),
		tui.WithInputFilter(r.filterInput),
		tui.WithTheme(pakuTheme()),
		tui.WithClipboard(tui.NewSystemClipboard()),
		tui.WithReservedKeys(tui.ReservedKeys{Quit: []string{"Ctrl-Q", "Ctrl-C"}}),
		tui.WithOnReady(r.onReady),
	}
	if r.cfg.SocketPath != "" {
		opts = append(opts, tui.WithSocket(r.cfg.SocketPath))
	}
	if r.cfg.CheckOnly {
		opts = append(opts, tui.WithCheck())
	}

	p := tui.NewProgram(opts...)
	r.mu.Lock()
	r.program = p
	r.mu.Unlock()

	err := p.Run()

	r.cancelActiveExec()
	return err
}

func (r *Runner) filterInput(ev tcell.Event) tcell.Event {
	if _, ok := ev.(*tcell.EventResize); ok {
		r.mu.Lock()
		p := r.program
		r.mu.Unlock()
		if p != nil {
			_ = p.Post("resize", nil)
		}
	}
	key, ok := ev.(*tcell.EventKey)
	if !ok {
		return ev
	}
	// Intercept Escape while a package transaction is active so LugoTUI's built-in modal-hide does not detach the console.
	if r.execRunning.Load() && (key.Key() == tcell.KeyEscape || key.Key() == tcell.KeyCtrlC || key.Key() == tcell.KeyCtrlQ) {
		return tcell.NewEventKey(tcell.KeyF10, 0, tcell.ModNone)
	}
	return ev
}

func (r *Runner) onReady(rt *tui.Runtime) {
	r.layoutPanels(rt)
	_ = rt.SetFocus("search_box")
	switch r.cfg.InitialMode {
	case "updates":
		_ = r.loadUpdatesMode(rt)
		return
	case "installed":
		_ = r.loadInstalledMode(rt)
		return
	case "orphans":
		_ = r.loadOrphansMode(rt)
		return
	}
	q := strings.TrimSpace(r.cfg.InitialQuery)
	r.cfg.InitialQuery = ""
	if q != "" {
		_ = rt.Set("search_query", q)
	}
	r.startSearchTask(rt, q, 0)
}

func (r *Runner) handleEvent(rt *tui.Runtime, event tui.HostEvent) error {
	if event.Action == "focus" {
		if id, ok := event.Payload.(string); ok && id != "" {
			_ = rt.SetFocus(id)
		}
	}
	return nil
}

func isNodeHidden(rt *tui.Runtime, id string) bool {
	n := rt.Node(id)
	if n == nil {
		return true
	}
	h, _ := n.Props["hidden"].(bool)
	return h
}

func isAllModalsHidden(rt *tui.Runtime) bool {
	return isNodeHidden(rt, "confirm_modal") && isNodeHidden(rt, "output_modal") && isNodeHidden(rt, "help_modal")
}

func setBusy(rt *tui.Runtime, busy bool) {
	_ = rt.Patch("busy_spinner", map[string]any{"hidden": !busy})
}

func setStatus(rt *tui.Runtime, msg, badge, badgeFG string) {
	if msg == "" {
		msg = "Ready"
	}
	_ = rt.Patch("status_msg", map[string]any{"text": msg})
	if badge != "" {
		if badgeFG == "" {
			badgeFG = cGreen
		}
		_ = rt.Patch("status_badge", map[string]any{"text": badge, "fg": badgeFG})
	}
}

func updateTabStyles(rt *tui.Runtime, activeTab string) {
	tabs := []string{"search", "updates", "installed", "orphans"}
	for _, tab := range tabs {
		if tab == activeTab {
			_ = rt.Patch("tab_"+tab, map[string]any{"bg": cPrimary, "fg": cSurface, "bold": true})
		} else {
			_ = rt.Patch("tab_"+tab, map[string]any{"bg": cSurface1, "fg": cFg, "bold": false})
		}
	}
}

func (r *Runner) toggleHelp(rt *tui.Runtime) {
	if isNodeHidden(rt, "help_modal") {
		_ = rt.Patch("help_modal", map[string]any{"hidden": false})
		rt.Emit("focus", "btn_help_close")
	} else {
		_ = rt.Patch("help_modal", map[string]any{"hidden": true})
		rt.Emit("focus", r.tableID())
	}
}

func extractRow(val any) (repo, name, ver, status string, ok bool) {
	switch row := val.(type) {
	case []any:
		if len(row) < 4 {
			return "", "", "", "", false
		}
		repo = cellText(row[0])
		name = cellText(row[1])
		ver = cellText(row[2])
		status = cellText(row[3])
		return repo, name, ver, status, name != ""
	case []string:
		if len(row) < 4 {
			return "", "", "", "", false
		}
		return row[0], row[1], row[2], row[3], row[1] != ""
	default:
		return "", "", "", "", false
	}
}

func cellText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		s, _ := x["text"].(string)
		return s
	default:
		return ""
	}
}

func payloadString(payload any, key, fallback string) string {
	m, ok := payload.(map[string]any)
	if !ok {
		return fallback
	}
	s, ok := m[key].(string)
	if !ok {
		return fallback
	}
	return s
}

func payloadBool(payload any, key string, fallback bool) bool {
	m, ok := payload.(map[string]any)
	if !ok {
		return fallback
	}
	b, ok := m[key].(bool)
	if !ok {
		return fallback
	}
	return b
}

func payloadFloat(payload any, key string, fallback float64) float64 {
	m, ok := payload.(map[string]any)
	if !ok {
		return fallback
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	default:
		return fallback
	}
}

func payloadSlice(payload any, key string) ([]any, bool) {
	m, ok := payload.(map[string]any)
	if !ok {
		return nil, false
	}
	s, ok := m[key].([]any)
	return s, ok
}
