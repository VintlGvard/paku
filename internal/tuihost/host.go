package tuihost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/VintlGvard/paku/internal/service"
	"github.com/VintlGvard/paku/ui"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/creack/pty"
)

type Config struct {
	AppFile      string
	SocketPath   string
	InitialQuery string
	CheckOnly    bool
	TestMode     bool
}

type Runner struct {
	mgr           *service.Manager
	cfg           Config
	mu            sync.Mutex
	activeCmd     *exec.Cmd
	activeStdin   io.WriteCloser
	activeCancel  context.CancelFunc
	activeRunning bool
	testInputChan chan string
	lastSudoPass  string
}

func resolveAppFile(customPath string) string {
	if customPath != "" {
		if _, err := os.Stat(customPath); err == nil {
			return customPath
		}
	}
	if _, err := os.Stat("ui/app.lua"); err == nil {
		return "ui/app.lua"
	}
	if _, err := os.Stat("/usr/local/share/paku/ui/app.lua"); err == nil {
		return "/usr/local/share/paku/ui/app.lua"
	}
	home, err := os.UserHomeDir()
	if err == nil {
		destDir := filepath.Join(home, ".local", "share", "paku")
		_ = os.MkdirAll(destDir, 0755)
		destFile := filepath.Join(destDir, "app.lua")
		_ = os.WriteFile(destFile, []byte(ui.DefaultAppLua), 0644)
		return destFile
	}
	tmpFile := filepath.Join(os.TempDir(), "paku-app.lua")
	_ = os.WriteFile(tmpFile, []byte(ui.DefaultAppLua), 0644)
	return tmpFile
}

func NewRunner(cfg Config) *Runner {
	cfg.AppFile = resolveAppFile(cfg.AppFile)
	if cfg.SocketPath == "" {
		cfg.SocketPath = filepath.Join(os.TempDir(), fmt.Sprintf("paku-%d.sock", os.Getpid()))
	}
	return &Runner{
		mgr: service.NewManager(),
		cfg: cfg,
	}
}

func (r *Runner) emitAction(action string, payload map[string]any) error {
	r.mu.Lock()
	sock := r.cfg.SocketPath
	r.mu.Unlock()
	if sock == "" {
		return nil
	}

	conn, err := net.Dial("unix", sock)
	if err != nil {
		return err
	}
	defer conn.Close()

	if payload == nil {
		payload = make(map[string]any)
	}

	req := map[string]any{
		"method":  "message",
		"action":  action,
		"payload": payload,
	}
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, err := conn.Write(data); err != nil {
		return err
	}
	var b [64]byte
	_, _ = conn.Read(b[:])
	return nil
}

func (r *Runner) cancelSearchTask(rt *tui.Runtime) {
	rt.CancelTaskNamed("search")
}

func (r *Runner) streamPipe(reader io.Reader) {
	buf := make([]byte, 2048)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			_ = r.emitAction("on_exec_chunk", map[string]any{
				"chunk": string(buf[:n]),
			})
		}
		if err != nil {
			break
		}
	}
}

func (r *Runner) isSudoActive(ctx context.Context) bool {
	if r.cfg.TestMode {
		return true
	}
	r.mu.Lock()
	hasCachedPass := r.lastSudoPass != ""
	r.mu.Unlock()
	return hasCachedPass
}

func (r *Runner) Run() error {
	defer func() {
		if r.cfg.SocketPath != "" {
			_ = os.Remove(r.cfg.SocketPath)
		}
	}()
	if r.cfg.SocketPath != "" {
		_ = os.Remove(r.cfg.SocketPath)
	}

	keepaliveCtx, keepaliveCancel := context.WithCancel(context.Background())
	defer keepaliveCancel()
	go func() {
		ticker := time.NewTicker(45 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-keepaliveCtx.Done():
				return
			case <-ticker.C:
				if exec.CommandContext(keepaliveCtx, "sudo", "-n", "true").Run() == nil {
					_ = exec.CommandContext(keepaliveCtx, "sudo", "-n", "-v").Run()
				} else {
					r.mu.Lock()
					pass := r.lastSudoPass
					r.mu.Unlock()
					if pass != "" {
						authCmd := exec.CommandContext(keepaliveCtx, "sudo", "-S", "-v")
						authCmd.Stdin = strings.NewReader(pass + "\n")
						_ = authCmd.Run()
					}
				}
			}
		}
	}()

	opts := tui.Options{
		AppFile:    r.cfg.AppFile,
		SocketPath: r.cfg.SocketPath,
		Check:      r.cfg.CheckOnly,
		OnEvent:    r.handleEvent,
		Theme: tui.Theme{
			Foreground:      "#cdd6f4",
			Background:      "#1e1e2e",
			FocusForeground: "#89dceb",
		},
	}
	return tui.RunOptions(opts)
}

func rowsToAny(rows []service.PackageRow) []any {
	res := make([]any, len(rows))
	for i, r := range rows {
		res[i] = []any{r.Repo, r.Name, r.Ver, r.Status, r.Stats}
	}
	return res
}

func (r *Runner) handleEvent(rt *tui.Runtime, event tui.HostEvent) error {
	payload, _ := event.Payload.(map[string]any)

	switch event.Action {
	case "init":
		if r.cfg.TestMode {
			_ = rt.Action("init_test_mode", map[string]any{})
		} else if r.cfg.InitialQuery != "" {
			_ = rt.Action("set_initial_query", map[string]any{"query": r.cfg.InitialQuery})
			r.cfg.InitialQuery = ""
		}
		return nil

	case "search":
		query, _ := payload["query"].(string)
		query = strings.TrimSpace(query)
		immediate, _ := payload["immediate"].(bool)
		r.cancelSearchTask(rt)
		if query == "" {
			r.cancelSearchTask(rt)
			return rt.Action("search_done", map[string]any{"rows": []any{}, "count": 0})
		}

		delay := 0 * time.Millisecond
		if !immediate {
			delay = 150 * time.Millisecond
		}
		_, err := rt.StartTaskDebounced("search", delay, "search_done", func(ctx context.Context) (map[string]any, error) {
			rows, err := r.mgr.Search(ctx, query, func(repoRows []service.PackageRow) {
				_ = r.emitAction("search_done", map[string]any{
					"rows":    rowsToAny(repoRows),
					"count":   len(repoRows),
					"query":   query,
					"partial": true,
				})
			})
			if err != nil {
				return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
			}
			return map[string]any{"rows": rowsToAny(rows), "count": len(rows), "query": query, "partial": false}, nil
		})
		return err

	case "load_updates":
		r.cancelSearchTask(rt)
		if r.cfg.TestMode {
			mockUpdates := []service.PackageRow{
				{Repo: "extra", Name: "neovim", Ver: "0.10.2-1 -> 0.10.3-1", Status: "pending", Stats: "-"},
				{Repo: "aur", Name: "visual-studio-code-bin", Ver: "1.95.1-1 -> 1.95.2-1", Status: "pending", Stats: "+1450 48.2"},
				{Repo: "aur", Name: "hyprland-git", Ver: "0.45.0.r20-1 -> 0.45.0.r25-1", Status: "pending", Stats: "+820 22.5"},
				{Repo: "aur", Name: "waybar-hyprland-git", Ver: "0.10.4.r15-1 -> 0.10.5-1", Status: "pending", Stats: "+410 12.1"},
			}
			return rt.Action("updates_done", map[string]any{"rows": rowsToAny(mockUpdates), "count": len(mockUpdates)})
		}

		var err error
		_, err = rt.StartTask("updates_done", func(ctx context.Context) (map[string]any, error) {
			rows, err := r.mgr.ListUpdates(ctx)
			if err != nil {
				return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
			}
			return map[string]any{"rows": rowsToAny(rows), "count": len(rows)}, nil
		})
		return err

	case "load_installed":
		r.cancelSearchTask(rt)
		if r.cfg.TestMode {
			mockInstalled := []service.PackageRow{
				{Repo: "extra", Name: "neovim", Ver: "0.10.2-1", Status: "installed", Stats: "-"},
				{Repo: "extra", Name: "ripgrep", Ver: "14.1.0-1", Status: "installed", Stats: "-"},
				{Repo: "extra", Name: "alacritty", Ver: "0.13.2-1", Status: "installed", Stats: "-"},
				{Repo: "aur", Name: "yay", Ver: "12.4.2-1", Status: "installed", Stats: "+3200 89.0"},
			}
			return rt.Action("installed_done", map[string]any{"rows": rowsToAny(mockInstalled), "count": len(mockInstalled)})
		}

		var err error
		_, err = rt.StartTask("installed_done", func(ctx context.Context) (map[string]any, error) {
			rows, err := r.mgr.ListInstalled(ctx)
			if err != nil {
				return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
			}
			return map[string]any{"rows": rowsToAny(rows), "count": len(rows)}, nil
		})
		return err

	case "load_orphans":
		r.cancelSearchTask(rt)
		if r.cfg.TestMode {
			mockOrphans := []service.PackageRow{
				{Repo: "extra", Name: "libunwind", Ver: "1.8.1-1", Status: "orphan", Stats: "-"},
			}
			return rt.Action("orphans_done", map[string]any{"rows": rowsToAny(mockOrphans), "count": len(mockOrphans)})
		}

		var err error
		_, err = rt.StartTask("orphans_done", func(ctx context.Context) (map[string]any, error) {
			rows, err := r.mgr.ListOrphans(ctx)
			if err != nil {
				return map[string]any{"rows": []any{}, "count": 0, "error": err.Error()}, nil
			}
			return map[string]any{"rows": rowsToAny(rows), "count": len(rows)}, nil
		})
		return err

	case "fetch_info":
		name, _ := payload["name"].(string)
		if name == "" {
			return nil
		}
		delayMs, _ := payload["delay_ms"].(float64)
		if r.cfg.TestMode {
			info := fmt.Sprintf("Repository      : extra\nName            : %s\nVersion         : 1.0.0-1\nDescription     : High performance package in PAKU simulation\nArchitecture    : x86_64\nURL             : https://archlinux.org\nLicenses        : Apache-2.0\nDepends On      : glibc gcc-libs\nDownload Size   : 14.20 MiB\nInstalled Size  : 42.10 MiB\nPackager        : Arch Linux Packager\nBuild Date      : Fri 31 Oct 2026\nValidated By    : MD5 Sum  SHA-256 Sum  Signature\n", name)
			return rt.Action("info_done", map[string]any{"name": name, "info": info, "url": "https://archlinux.org"})
		}
		delay := time.Duration(delayMs) * time.Millisecond
		_, err := rt.StartTaskDebounced("info", delay, "info_done", func(ctx context.Context) (map[string]any, error) {
			details, err := r.mgr.GetDetails(ctx, name)
			if err != nil {
				return map[string]any{"name": name, "info": "Failed to load info: " + err.Error()}, nil
			}
			return map[string]any{"name": name, "info": details.Info, "url": details.URL}, nil
		})
		return err

	case "fetch_pkgbuild":
		name, _ := payload["name"].(string)
		if name == "" {
			return nil
		}
		if r.cfg.TestMode {
			pkgbuild := fmt.Sprintf("# Maintainer: Arch User <user@archlinux.org>\npkgname=%s\npkgver=1.0.0\npkgrel=1\npkgdesc=\"Package %s in PAKU simulation\"\narch=('x86_64')\nurl=\"https://archlinux.org\"\nlicense=('MIT')\ndepends=('glibc')\nmakedepends=('cargo')\nsource=(\"$pkgname-$pkgver.tar.gz\")\nsha256sums=('SKIP')\n\nbuild() {\n  cd \"$pkgname-$pkgver\"\n}\n\npackage() {\n  install -Dm755 \"$pkgname\" \"$pkgdir/usr/bin/$pkgname\"\n}\n", name, name)
			return rt.Action("pkgbuild_done", map[string]any{"name": name, "pkgbuild": pkgbuild})
		}
		_, err := rt.StartTaskNamed("pkgbuild", "pkgbuild_done", func(ctx context.Context) (map[string]any, error) {
			content, err := r.mgr.GetPKGBUILD(ctx, name)
			if err != nil {
				return map[string]any{"name": name, "pkgbuild": "Error: " + err.Error()}, nil
			}
			return map[string]any{"name": name, "pkgbuild": content}, nil
		})
		return err

	case "check_sudo":
		go func() {
			active := r.isSudoActive(context.Background())
			_ = r.emitAction("on_sudo_status", map[string]any{
				"active": active,
			})
		}()
		return nil

	case "run_task":
		argsRaw, ok := payload["cmd"].([]any)
		if !ok || len(argsRaw) == 0 {
			return errors.New("empty command")
		}
		var args []string
		for _, a := range argsRaw {
			if s, ok := a.(string); ok {
				args = append(args, s)
			}
		}
		sudoPass, _ := payload["sudo_password"].(string)

		if r.cfg.TestMode {
			go r.simulateCommandAsync(args)
			return nil
		}
		go r.executeCommandAsync(args, sudoPass)
		return nil

	case "exec_stdin":
		input, _ := payload["input"].(string)
		if r.cfg.TestMode {
			r.mu.Lock()
			ch := r.testInputChan
			r.mu.Unlock()
			if ch != nil {
				select {
				case ch <- input:
				default:
				}
			}
			return nil
		}
		r.mu.Lock()
		stdin := r.activeStdin
		running := r.activeRunning
		r.mu.Unlock()
		if stdin != nil && running {
			if !strings.HasSuffix(input, "\n") {
				input += "\n"
			}
			_, _ = io.WriteString(stdin, input)
		}
		return nil

	case "exec_cancel":
		r.mu.Lock()
		cancel := r.activeCancel
		cmd := r.activeCmd
		r.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if cmd != nil && cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = cmd.Process.Kill()
		}
		return nil

	case "open_url":
		url, _ := payload["url"].(string)
		if url != "" {
			_ = exec.Command("xdg-open", url).Start()
		}
		return nil

	default:
		return nil
	}
}

func (r *Runner) executeCommandAsync(args []string, sudoPass string) {
	ctx, cancel := context.WithCancel(context.Background())

	var cmdArgs []string
	hasColor := false
	hasNoConfirm := false
	hasAnswerClean := false
	hasAnswerDiff := false

	for _, a := range args {
		if strings.HasPrefix(a, "--color") {
			hasColor = true
		}
		if a == "--noconfirm" {
			hasNoConfirm = true
		}
		if a == "--answerclean" {
			hasAnswerClean = true
		}
		if a == "--answerdiff" {
			hasAnswerDiff = true
		}
		if a == "--sudoflags" || a == "--sudoloop" {
			continue
		}
		cmdArgs = append(cmdArgs, a)
	}

	if !hasColor {
		cmdArgs = append(cmdArgs, "--color=never")
	}
	if !hasNoConfirm {
		cmdArgs = append(cmdArgs, "--noconfirm")
	}
	if len(cmdArgs) > 0 && cmdArgs[0] == "yay" {
		if !hasAnswerClean {
			cmdArgs = append(cmdArgs, "--answerclean", "None")
		}
		if !hasAnswerDiff {
			cmdArgs = append(cmdArgs, "--answerdiff", "None")
		}
		cmdArgs = append(cmdArgs, "--sudoloop")
	}

	_ = r.emitAction("on_exec_start", map[string]any{
		"cmd": strings.Join(cmdArgs, " "),
	})

	if sudoPass == "" {
		r.mu.Lock()
		sudoPass = r.lastSudoPass
		r.mu.Unlock()
	} else {
		r.mu.Lock()
		r.lastSudoPass = sudoPass
		r.mu.Unlock()
	}

	var execBinary string
	var finalArgs []string
	if _, err := exec.LookPath("stdbuf"); err == nil {
		execBinary = "stdbuf"
		finalArgs = append([]string{"-o0", "-e0"}, cmdArgs...)
	} else {
		execBinary = cmdArgs[0]
		finalArgs = cmdArgs[1:]
	}

	var cmd *exec.Cmd
	env := append(os.Environ(), "LC_ALL=C")

	var pr, pw *os.File
	if sudoPass != "" {
		_ = r.emitAction("on_exec_chunk", map[string]any{
			"chunk": "[*] Authenticating with sudo on terminal...\n",
		})
		var pipeErr error
		pr, pw, pipeErr = os.Pipe()
		if pipeErr == nil {
			script := `sudo -S -p "" -v <&3 3<&- || exit 1; exec "$@"`
			shellArgs := append([]string{"-c", script, "paku-runner", execBinary}, finalArgs...)
			cmd = exec.CommandContext(ctx, "sh", shellArgs...)
			cmd.ExtraFiles = []*os.File{pr}
		} else {
			cmd = exec.CommandContext(ctx, execBinary, finalArgs...)
		}
	} else {
		_ = r.emitAction("on_exec_chunk", map[string]any{
			"chunk": "[!] Notice: Running without cached sudo session or password.\nIf root privileges are required, sudo will prompt below.\n\n",
		})
		cmd = exec.CommandContext(ctx, execBinary, finalArgs...)
	}
	cmd.Env = env

	if pw != nil {
		go func() {
			_, _ = io.WriteString(pw, sudoPass+"\n")
			_ = pw.Close()
		}()
		defer pr.Close()
	}

	ptmx, ptyErr := pty.Start(cmd)
	if ptyErr == nil {
		defer ptmx.Close()

		r.mu.Lock()
		r.activeCmd = cmd
		r.activeStdin = ptmx
		r.activeCancel = cancel
		r.activeRunning = true
		r.mu.Unlock()

		r.streamPipe(ptmx)
	} else {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

		stdin, err := cmd.StdinPipe()
		if err != nil {
			_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "\nError creating stdin pipe: " + err.Error() + "\n"})
			_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 1})
			cancel()
			return
		}

		stdout, err := cmd.StdoutPipe()
		if err != nil {
			_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "\nError creating stdout pipe: " + err.Error() + "\n"})
			_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 1})
			cancel()
			return
		}

		stderr, err := cmd.StderrPipe()
		if err != nil {
			_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "\nError creating stderr pipe: " + err.Error() + "\n"})
			_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 1})
			cancel()
			return
		}

		if err := cmd.Start(); err != nil {
			_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "\nFailed to start command: " + err.Error() + "\n"})
			_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 1})
			cancel()
			return
		}

		r.mu.Lock()
		r.activeCmd = cmd
		r.activeStdin = stdin
		r.activeCancel = cancel
		r.activeRunning = true
		r.mu.Unlock()

		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); r.streamPipe(stdout) }()
		go func() { defer wg.Done(); r.streamPipe(stderr) }()
		wg.Wait()
	}

	exitCode := 0
	if err := cmd.Wait(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}

	r.mu.Lock()
	r.activeCmd = nil
	r.activeStdin = nil
	r.activeCancel = nil
	r.activeRunning = false
	r.mu.Unlock()

	r.mgr.ClearCache()

	_ = r.emitAction("on_exec_done", map[string]any{
		"exitCode": exitCode,
	})
	cancel()

	if exitCode == 0 {
		r.startAutoCloseCountdown()
	}
}

func (r *Runner) simulateCommandAsync(args []string) {
	ctx, cancel := context.WithCancel(context.Background())
	inCh := make(chan string, 1)

	r.mu.Lock()
	r.activeCancel = cancel
	r.activeRunning = true
	r.testInputChan = inCh
	r.mu.Unlock()

	defer func() {
		r.mu.Lock()
		r.activeCancel = nil
		r.activeRunning = false
		r.testInputChan = nil
		r.mu.Unlock()
		cancel()
	}()

	cmdStr := strings.Join(args, " ")
	_ = r.emitAction("on_exec_start", map[string]any{"cmd": cmdStr})
	_ = r.emitAction("on_exec_progress", map[string]any{"percent": 0.0})

	intro := ":: PAKU Simulation Mode (Testing TUI & Progress Bar)\n" +
		":: Resolving dependencies...\n" +
		":: Looking for conflicting packages...\n\n" +
		"Packages (3) neovim-0.10.2-1  ripgrep-14.1.0-1  visual-studio-code-bin-1.95.1-1\n\n" +
		"Total Download Size:    500.00 MiB\n" +
		"Total Installed Size:   1200.00 MiB\n\n" +
		":: Proceed with installation? [Y/n] "

	_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": intro})

	var response string
	select {
	case <-ctx.Done():
		_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "\n:: Cancelled.\n"})
		_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 130})
		return
	case response = <-inCh:
	}

	response = strings.TrimSpace(strings.ToLower(response))
	if response == "n" || response == "no" {
		_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "n\n:: Operation aborted by user.\n"})
		_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 1})
		return
	}

	_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "y\n:: Retrieving packages...\n"})

	for i := 1; i <= 100; i++ {
		select {
		case <-ctx.Done():
			_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": "\n:: Cancelled.\n"})
			_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 130})
			return
		case <-time.After(30 * time.Millisecond):
		}

		pct := float64(i) / 100.0
		curMb := 500.0 * pct
		if i == 20 || i == 40 || i == 60 || i == 80 || i == 100 {
			chunk := fmt.Sprintf("downloading packages... %.1f MiB / 500.0 MiB (%3d%%)\n", curMb, i)
			_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": chunk})
		}
		_ = r.emitAction("on_exec_progress", map[string]any{"percent": pct})
	}

	finalize := "\n:: Processing package changes...\n" +
		":: Checking keyring...\n" +
		":: Checking package integrity...\n" +
		":: Loading package files...\n" +
		":: Checking for file conflicts...\n" +
		"(1/3) upgrading neovim... [100%]\n" +
		"(2/3) upgrading ripgrep... [100%]\n" +
		"(3/3) installing visual-studio-code-bin... [100%]\n" +
		":: Running post-transaction hooks...\n" +
		"(1/1) Arming ConditionNeedsUpdate...\n\n" +
		":: Simulation complete!\n"

	_ = r.emitAction("on_exec_chunk", map[string]any{"chunk": finalize})
	_ = r.emitAction("on_exec_progress", map[string]any{"percent": 1.0})
	_ = r.emitAction("on_exec_done", map[string]any{"exitCode": 0})
	r.startAutoCloseCountdown()
}

func (r *Runner) startAutoCloseCountdown() {
	go func() {
		for s := 3; s >= 1; s-- {
			_ = r.emitAction("on_exec_countdown", map[string]any{"seconds": s})
			time.Sleep(1 * time.Second)
			r.mu.Lock()
			running := r.activeRunning
			r.mu.Unlock()
			if running {
				return
			}
		}
		_ = r.emitAction("auto_close_modal", map[string]any{})
	}()
}

func RunCLI(args []string) {
	testMode := false
	if len(args) > 0 && (args[0] == "test" || args[0] == "--test" || args[0] == "--demo") {
		testMode = true
		args = args[1:]
	}

	if !testMode && len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "--tui" && args[0] != "--socket" && args[0] != "--app" && args[0] != "--check" {
		cmd := exec.Command("yay", args...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Env = os.Environ()
		if err := cmd.Run(); err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				os.Exit(exitErr.ExitCode())
			}
			log.Fatal(err)
		}
		return
	}

	initialQuery := ""
	socketPath := ""
	appFile := ""
	checkOnly := false

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "test", "--test", "--demo":
			testMode = true
		case "--check":
			checkOnly = true
		case "--socket":
			if i+1 < len(args) {
				socketPath = args[i+1]
				i++
			}
		case "--app":
			if i+1 < len(args) {
				appFile = args[i+1]
				i++
			}
		case "--tui":
		default:
			if !strings.HasPrefix(args[i], "-") && initialQuery == "" {
				initialQuery = args[i]
			}
		}
	}

	runner := NewRunner(Config{
		AppFile:      appFile,
		SocketPath:   socketPath,
		InitialQuery: initialQuery,
		CheckOnly:    checkOnly,
		TestMode:     testMode,
	})

	if err := runner.Run(); err != nil {
		log.Fatalf("paku runtime error: %v", err)
	}
}
