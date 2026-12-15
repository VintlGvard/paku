package tuihost

import (
	"context"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/VintlGvard/paku/internal/pacman"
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

func incompleteUTF8Tail(b []byte) int {
	n := len(b)
	for i := 1; i <= 3 && i <= n; i++ {
		if utf8.RuneStart(b[n-i]) {
			if !utf8.FullRune(b[n-i:]) {
				return i
			}
			return 0
		}
	}
	return 0
}

func (r *Runner) streamPipe(reader io.Reader) {
	buf := make([]byte, 4096)
	carry := 0
	for {
		n, err := reader.Read(buf[carry:])
		total := carry + n
		if total > 0 {
			tail := 0
			if err == nil {
				tail = incompleteUTF8Tail(buf[:total])
			}
			emitLen := total - tail
			if emitLen > 0 {
				r.sendAction("on_exec_chunk", map[string]any{
					"chunk": string(buf[:emitLen]),
				})
			}
			if tail > 0 {
				copy(buf[:tail], buf[emitLen:total])
			}
			carry = tail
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
	defer r.mu.Unlock()
	if r.activeRunning && r.activeCmd != nil {
		_ = syscall.Kill(-r.activeCmd.Process.Pid, syscall.SIGINT)
	} else if r.activeCancel != nil {
		r.activeCancel()
	}
}

func (r *Runner) forceStop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.activeRunning || r.activeCmd == nil || r.activeCmd.Process == nil {
		return os.ErrProcessDone
	}
	return syscall.Kill(-r.activeCmd.Process.Pid, syscall.SIGKILL)
}

func normalizeExecArgs(args []string) []string {
	head, tail := args, []string(nil)
	if i := slices.Index(args, "--"); i >= 0 {
		head, tail = args[:i], args[i:]
	}
	out := slices.Clone(head)
	if !slices.ContainsFunc(head, func(a string) bool { return a == "--color" || strings.HasPrefix(a, "--color=") }) {
		out = append(out, "--color=never")
	}
	return append(out, tail...)
}

func buildExecCmd(ctx context.Context, execBinary string, finalArgs []string, pr *os.File, env []string) *exec.Cmd {
	var cmd *exec.Cmd
	if pr != nil {
		script := `sudo -S -p "" -v <&3 3<&- || exit 1; exec "$@"`
		shellArgs := append([]string{"-c", script, "paku-runner", execBinary}, finalArgs...)
		cmd = exec.CommandContext(ctx, "sh", shellArgs...)
		cmd.ExtraFiles = []*os.File{pr}
	} else {
		cmd = exec.CommandContext(ctx, execBinary, finalArgs...)
	}
	cmd.Env = env
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	return cmd
}

func (r *Runner) executeCommandAsync(args []string, sudoPass string) {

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

	env := pacman.EnvWithLocaleC()

	var pr, pw *os.File
	if sudoPass != "" {
		r.sendAction("on_exec_chunk", map[string]any{
			"chunk": "[*] Authenticating with sudo on terminal...\n",
		})
		var pipeErr error
		pr, pw, pipeErr = os.Pipe()
		if pipeErr == nil {
			go func(pass string) {
				_, _ = io.WriteString(pw, pass+"\n")
				_ = pw.Close()
			}(sudoPass)
		}
		sudoPass = ""
	} else {
		r.sendAction("on_exec_chunk", map[string]any{
			"chunk": "[!] Notice: Running without cached sudo session or password.\nIf root privileges are required, sudo will prompt below.\n\n",
		})
	}

	closeParentPipe := func() {
		if pr != nil {
			_ = pr.Close()
			pr = nil
		}
	}

	cmd := buildExecCmd(ctx, execBinary, finalArgs, pr, env)
	ptmx, ptyErr := pty.Start(cmd)
	if ptyErr == nil {
		closeParentPipe()
		defer ptmx.Close()

		r.mu.Lock()
		r.activeCmd = cmd
		r.activeStdin = ptmx
		r.activeCancel = cancel
		r.activeRunning = true
		r.mu.Unlock()

		r.streamPipe(ptmx)
	} else {
		cmd = buildExecCmd(ctx, execBinary, finalArgs, pr, env)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

		stdin, err := cmd.StdinPipe()
		if err != nil {
			closeParentPipe()
			r.finishExecError(cancel, "\nError creating stdin pipe: "+err.Error()+"\n")
			return
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			closeParentPipe()
			r.finishExecError(cancel, "\nError creating stdout pipe: "+err.Error()+"\n")
			return
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			closeParentPipe()
			r.finishExecError(cancel, "\nError creating stderr pipe: "+err.Error()+"\n")
			return
		}

		if err := cmd.Start(); err != nil {
			closeParentPipe()
			r.finishExecError(cancel, "\nFailed to start command: "+err.Error()+"\n")
			return
		}
		closeParentPipe()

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

	cancel()
	r.sendAction("on_exec_done", map[string]any{"exitCode": exitCode})
}

func (r *Runner) finishExecError(cancel context.CancelFunc, msg string) {

	r.sendAction("on_exec_chunk", map[string]any{"chunk": msg})
	r.sendAction("on_exec_done", map[string]any{"exitCode": 1})
	cancel()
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

	r.sendAction("on_exec_start", map[string]any{"cmd": strings.Join(args, " ")})
	r.sendAction("on_exec_progress", map[string]any{"percent": 0.0})

	label := map[string]string{"-S": "installation", "-Syu": "system upgrade", "-R": "removal", "-Rs": "removal with unused dependencies", "-Yc": "orphan cleanup", "-Sc": "cache cleanup", "-D": "installation reason change"}[args[1]]
	intro := ":: PAKU demo · no system changes\n:: Proceed with " + label + "? [Y/n] "
	r.sendAction("on_exec_chunk", map[string]any{"chunk": intro})

	var response string
	select {
	case <-ctx.Done():
		r.sendAction("on_exec_chunk", map[string]any{"chunk": "\n:: Cancelled.\n"})
		r.sendAction("on_exec_done", map[string]any{"exitCode": 130})
		return
	case response = <-inCh:
	}

	response = strings.TrimSpace(strings.ToLower(response))
	if response == "n" || response == "no" {

		r.sendAction("on_exec_chunk", map[string]any{"chunk": "n\n:: Operation aborted by user.\n"})
		r.sendAction("on_exec_done", map[string]any{"exitCode": 1})
		return
	}

	r.sendAction("on_exec_chunk", map[string]any{"chunk": "y\n:: Simulating " + label + "…\n"})

	for i := 1; i <= 100; i++ {
		select {
		case <-ctx.Done():
			r.sendAction("on_exec_chunk", map[string]any{"chunk": "\n:: Cancelled.\n"})
			r.sendAction("on_exec_done", map[string]any{"exitCode": 130})
			return
		case <-time.After(30 * time.Millisecond):
		}

		pct := float64(i) / 100.0
		r.sendAction("on_exec_progress", map[string]any{"percent": pct})
	}

	finalize := ":: Simulation complete. No packages changed.\n"
	r.sendAction("on_exec_chunk", map[string]any{"chunk": finalize})
	r.sendAction("on_exec_progress", map[string]any{"percent": 1.0})
	r.sendAction("on_exec_done", map[string]any{"exitCode": 0})
}
