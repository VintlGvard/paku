package pacman

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

var (
	ansiRegex  = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
	defaultEnv = EnvWithLocaleC()
)

func EnvWithLocaleC() []string {
	raw := os.Environ()
	env := make([]string, 0, len(raw)+1)
	for _, entry := range raw {
		if strings.HasPrefix(entry, "LC_ALL=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "LC_ALL=C")
}

func stripAnsi(str string) string {
	if !strings.Contains(str, "\x1b") {
		return str
	}
	return ansiRegex.ReplaceAllString(str, "")
}

type PackageItem struct {
	Description string
	Installed   string
	Reason      string
	Repo        string
	Name        string
	Version     string
	Status      string
	Stats       string
}

func execCmd(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = defaultEnv
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return string(out), err
}

func isEmptyQueryExit(err error, out string) bool {
	if strings.TrimSpace(out) != "" {
		return false
	}
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(exitErr.Stderr) == 0
}

func SearchRepo(ctx context.Context, query string) ([]PackageItem, error) {
	out, err := execCmd(ctx, "pacman", "-Ss", "--color=never", "--", query)
	if err != nil {
		if isEmptyQueryExit(err, out) {
			return nil, nil
		}
		return nil, err
	}
	return ParsePacmanSearch(out), nil
}

func ParsePacmanSearch(raw string) []PackageItem {
	items := make([]PackageItem, 0, (strings.Count(raw, "\n")+1)/2)
	for line := range strings.SplitSeq(raw, "\n") {
		if line == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if len(items) > 0 {
				last := &items[len(items)-1]
				if last.Description != "" {
					last.Description += " "
				}
				last.Description += strings.TrimSpace(line)
			}
			continue
		}
		var pkg, version string
		status := "-"
		for field := range strings.FieldsSeq(line) {
			if pkg == "" {
				pkg = field
			} else if version == "" {
				version = field
			} else if strings.HasPrefix(field, "[installed") || strings.HasPrefix(field, "[установлен") {
				status = "installed"
				break
			}
		}
		if version == "" {
			continue
		}
		repo, name, hasRepo := strings.Cut(pkg, "/")
		if !hasRepo {
			repo, name = "repo", pkg
		}
		items = append(items, PackageItem{
			Repo:    repo,
			Name:    name,
			Version: version,
			Status:  status,
			Stats:   "-",
		})
	}
	return items
}

func InstalledPackages(ctx context.Context) (map[string]string, error) {
	out, err := execCmd(ctx, "pacman", "-Q")
	if err != nil {
		return nil, err
	}
	pkgs := make(map[string]string, strings.Count(out, "\n"))
	for line := range strings.SplitSeq(out, "\n") {
		name, ver, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && name != "" {
			pkgs[name] = strings.TrimSpace(ver)
		}
	}
	return pkgs, nil
}

func ListUpdates(ctx context.Context) (items []PackageItem, repoOnly bool, err error) {
	out, err := execCmd(ctx, "yay", "-Qu", "--color=never")
	if err == nil || isEmptyQueryExit(err, out) {
		items = ParsePacmanUpdates(out)
		if len(items) > 0 || strings.TrimSpace(out) == "" {
			return items, false, nil
		}
	}
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	out, err = execCmd(ctx, "pacman", "-Qu", "--color=never")
	if err != nil && !isEmptyQueryExit(err, out) {
		return nil, true, err
	}
	items = ParsePacmanUpdates(out)
	for i := range items {
		items[i].Repo = "repo"
	}
	return items, true, nil
}

func ParsePacmanUpdates(raw string) []PackageItem {
	items := make([]PackageItem, 0, strings.Count(raw, "\n"))
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(stripAnsi(line))
		if line == "" || strings.HasPrefix(line, "::") || strings.HasPrefix(line, "->") {
			continue
		}
		parts := strings.Fields(line)
		arrowIdx := slices.Index(parts, "->")
		if arrowIdx >= 2 && arrowIdx+1 < len(parts) {
			repo, rawName, hasRepo := strings.Cut(parts[0], "/")
			if !hasRepo {
				repo, rawName = "unknown", parts[0]
			}
			stats := "-"
			if len(parts) > arrowIdx+2 {
				stats = strings.Join(parts[arrowIdx+2:], " ")
			}
			items = append(items, PackageItem{
				Repo:      repo,
				Name:      rawName,
				Installed: parts[arrowIdx-1], Version: parts[arrowIdx+1],
				Status: "pending",
				Stats:  stats,
			})
		}
	}
	return items
}

func ListInstalled(ctx context.Context) ([]PackageItem, error) {
	out, err := execCmd(ctx, "pacman", "-Q")
	if err != nil && !isEmptyQueryExit(err, out) {
		return nil, err
	}
	items := ParsePacmanInstalled(out, "repo")
	names := func(flag string) (map[string]bool, error) {
		raw, err := execCmd(ctx, "pacman", flag)
		if err != nil && !isEmptyQueryExit(err, raw) {
			return nil, err
		}
		set := map[string]bool{}
		for name := range strings.FieldsSeq(raw) {
			set[name] = true
		}
		return set, nil
	}
	foreign, err := names("-Qmq")
	if err != nil {
		return nil, err
	}
	explicit, err := names("-Qeq")
	if err != nil {
		return nil, err
	}
	for i := range items {
		p := &items[i]
		if foreign[p.Name] {
			p.Repo = "foreign"
		}
		p.Reason = "dependency"
		if explicit[p.Name] {
			p.Reason = "explicit"
		}
	}
	return items, nil
}

func ParsePacmanInstalled(raw, repo string) []PackageItem {
	return appendInstalled(make([]PackageItem, 0, strings.Count(raw, "\n")), raw, repo)
}

func appendInstalled(items []PackageItem, raw, repo string) []PackageItem {
	for line := range strings.SplitSeq(raw, "\n") {
		name, ver, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && name != "" {
			items = append(items, PackageItem{
				Repo:    repo,
				Name:    name,
				Version: strings.TrimSpace(ver),
				Status:  "installed",
				Stats:   "-",
			})
		}
	}
	return items
}

func ListOrphans(ctx context.Context) ([]PackageItem, error) {
	out, err := execCmd(ctx, "pacman", "-Qtd")
	if err != nil && !isEmptyQueryExit(err, out) {
		return nil, err
	}
	return ParsePacmanOrphans(out), nil
}

func ParsePacmanOrphans(raw string) []PackageItem {
	items := make([]PackageItem, 0, strings.Count(raw, "\n"))
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, ver, _ := strings.Cut(line, " ")
		items = append(items, PackageItem{Repo: "orphan", Name: name, Version: ver, Reason: "dependency",
			Status: "unneeded",
			Stats:  "-",
		})
	}
	return items
}

func PackageInfo(ctx context.Context, name string) (string, error) {
	out, err := execCmd(ctx, "yay", "-Si", "--", name)
	if err == nil && strings.TrimSpace(out) != "" {
		return out, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	out, err = execCmd(ctx, "pacman", "-Si", "--", name)
	if err == nil && strings.TrimSpace(out) != "" {
		return out, nil
	}
	return execCmd(ctx, "pacman", "-Qi", "--", name)
}

func PKGBUILD(ctx context.Context, name string) (string, error) {
	out, err := execCmd(ctx, "yay", "-Gp", "--", name)
	if err != nil || strings.TrimSpace(out) == "" {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			return "", fmt.Errorf("fetch PKGBUILD for %s: %w", name, err)
		}
		return "", fmt.Errorf("no PKGBUILD for %s", name)
	}
	return out, nil
}

func LocalInfo(ctx context.Context, name string) (string, error) {
	return execCmd(ctx, "pacman", "-Qi", "--", name)
}
func RepoInfo(ctx context.Context, name string) (string, error) {
	return execCmd(ctx, "pacman", "-Si", "--", name)
}
func Files(ctx context.Context, name string) (string, error) {
	return execCmd(ctx, "pacman", "-Qlq", "--", name)
}
func Owner(ctx context.Context, path string) (string, error) {
	out, err := execCmd(ctx, "pacman", "-Qoq", "--", path)
	return strings.TrimSpace(out), err
}

// Compare uses pacman's version rules, including epoch and optional pkgrel.
func Compare(ctx context.Context, local, available string) string {
	out, err := execCmd(ctx, "vercmp", local, available)
	if err == nil {
		switch strings.TrimSpace(out) {
		case "-1":
			return "update"
		case "0":
			return "installed"
		case "1":
			return "local newer"
		}
	}
	return "different"
}
