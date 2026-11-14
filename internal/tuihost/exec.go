package tuihost

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

func (r *Runner) sendAction(action string, payload map[string]any) {
	r.mu.Lock()
	p := r.program
	r.mu.Unlock()
	if p == nil {
		return
	}
	_ = p.Send(action, payload)
}

func (r *Runner) isSudoActive(ctx context.Context) bool {
	if r.cfg.TestMode {
		return true
	}
	return exec.CommandContext(ctx, "sudo", "-n", "true").Run() == nil
}

func (r *Runner) streamPipe(reader io.Reader) {
	buf := make([]byte, 2048)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			r.sendAction("on_exec_chunk", map[string]any{
				"chunk": string(buf[:n]),
			})
		}
		if err != nil {
			break
		}
	}
}

func (r *Runner) writeExecStdin(input string) {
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
		return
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
}

func (r *Runner) cancelActiveExec() {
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
}

func (r *Runner) stopAutoCloseCountdown() {
	r.mu.Lock()
	cancel := r.countdownCancel
	r.countdownCancel = nil
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (r *Runner) startAutoCloseCountdown() {
	r.stopAutoCloseCountdown()
	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.countdownCancel = cancel
	r.mu.Unlock()

	go func() {
		defer cancel()
		for s := 3; s >= 1; s-- {
			r.sendAction("on_exec_countdown", map[string]any{"seconds": s})
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Second):
			}
			r.mu.Lock()
			running := r.activeRunning
			r.mu.Unlock()
			if running {
				return
			}
		}
		if ctx.Err() == nil {
			r.sendAction("auto_close_modal", map[string]any{})
		}
	}()
}

func normalizeExecArgs(args []string) []string {
	var cmdArgs []string
	var hasColor, hasNoConfirm, hasAnswerClean, hasAnswerDiff bool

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
	return cmdArgs
}

func (r *Runner) executeCommandAsync(args []string, sudoPass string) {
	r.stopAutoCloseCountdown()
	ctx, cancel := context.WithCancel(context.Background())
	cmdArgs := normalizeExecArgs(args)

	r.sendAction("on_exec_start", map[string]any{
		"cmd": strings.Join(cmdArgs, " "),
	})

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
		r.sendAction("on_exec_chunk", map[string]any{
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
		r.sendAction("on_exec_chunk", map[string]any{
			"chunk": "[!] Notice: Running without cached sudo session or password.\nIf root privileges are required, sudo will prompt below.\n\n",
		})
		cmd = exec.CommandContext(ctx, execBinary, finalArgs...)
	}
	cmd.Env = env

	if pw != nil {
		go func(pass string) {
			_, _ = io.WriteString(pw, pass+"\n")
			_ = pw.Close()
		}(sudoPass)
		sudoPass = ""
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
			r.finishExecError(cancel, "\nError creating stdin pipe: "+err.Error()+"\n")
			return
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			r.finishExecError(cancel, "\nError creating stdout pipe: "+err.Error()+"\n")
			return
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			r.finishExecError(cancel, "\nError creating stderr pipe: "+err.Error()+"\n")
			return
		}

		if err := cmd.Start(); err != nil {
			r.finishExecError(cancel, "\nFailed to start command: "+err.Error()+"\n")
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
	r.execRunning.Store(false)

	r.mgr.ClearCache()

	r.sendAction("on_exec_done", map[string]any{
		"exitCode": exitCode,
	})
	cancel()

	if exitCode == 0 {
		r.startAutoCloseCountdown()
	}
}

func (r *Runner) finishExecError(cancel context.CancelFunc, msg string) {
	r.execRunning.Store(false)
	r.sendAction("on_exec_chunk", map[string]any{"chunk": msg})
	r.sendAction("on_exec_done", map[string]any{"exitCode": 1})
	cancel()
}

func (r *Runner) simulateCommandAsync(args []string) {
	r.stopAutoCloseCountdown()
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
		r.execRunning.Store(false)
		cancel()
	}()

	r.sendAction("on_exec_start", map[string]any{"cmd": strings.Join(args, " ")})
	r.sendAction("on_exec_progress", map[string]any{"percent": 0.0})

	intro := ":: PAKU Simulation Mode (Testing TUI & Progress Bar)\n" +
		":: Resolving dependencies...\n" +
		":: Looking for conflicting packages...\n\n" +
		"Packages (3) neovim-0.10.2-1  ripgrep-14.1.0-1  visual-studio-code-bin-1.95.1-1\n\n" +
		"Total Download Size:    500.00 MiB\n" +
		"Total Installed Size:   1200.00 MiB\n\n" +
		":: Proceed with installation? [Y/n] "

	r.sendAction("on_exec_chunk", map[string]any{"chunk": intro})

	var response string
	select {
	case <-ctx.Done():
		r.execRunning.Store(false)
		r.sendAction("on_exec_chunk", map[string]any{"chunk": "\n:: Cancelled.\n"})
		r.sendAction("on_exec_done", map[string]any{"exitCode": 130})
		return
	case response = <-inCh:
	}

	response = strings.TrimSpace(strings.ToLower(response))
	if response == "n" || response == "no" {
		r.execRunning.Store(false)
		r.sendAction("on_exec_chunk", map[string]any{"chunk": "n\n:: Operation aborted by user.\n"})
		r.sendAction("on_exec_done", map[string]any{"exitCode": 1})
		return
	}

	r.sendAction("on_exec_chunk", map[string]any{"chunk": "y\n:: Retrieving packages...\n"})

	for i := 1; i <= 100; i++ {
		select {
		case <-ctx.Done():
			r.execRunning.Store(false)
			r.sendAction("on_exec_chunk", map[string]any{"chunk": "\n:: Cancelled.\n"})
			r.sendAction("on_exec_done", map[string]any{"exitCode": 130})
			return
		case <-time.After(30 * time.Millisecond):
		}

		pct := float64(i) / 100.0
		curMb := 500.0 * pct
		if i == 20 || i == 40 || i == 60 || i == 80 || i == 100 {
			chunk := fmt.Sprintf("downloading packages... %.1f MiB / 500.0 MiB (%3d%%)\n", curMb, i)
			r.sendAction("on_exec_chunk", map[string]any{"chunk": chunk})
		}
		r.sendAction("on_exec_progress", map[string]any{"percent": pct})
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

	r.execRunning.Store(false)
	r.sendAction("on_exec_chunk", map[string]any{"chunk": finalize})
	r.sendAction("on_exec_progress", map[string]any{"percent": 1.0})
	r.sendAction("on_exec_done", map[string]any{"exitCode": 0})
	r.startAutoCloseCountdown()
}
