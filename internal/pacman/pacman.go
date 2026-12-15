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

	"github.com/VintlGvard/paku/internal/aur"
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
	Status      Status
	Size        string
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
		status := Available
		for field := range strings.FieldsSeq(line) {
			if pkg == "" {
				pkg = field
			} else if version == "" {
				version = field
			} else if strings.HasPrefix(field, "[installed") || strings.HasPrefix(field, "[установлен") {
				status = Installed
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

func queryYay(ctx context.Context, client *aur.Client, args ...string) (string, error) {
	if err := client.RateLimit(); err != nil {
		return "", err
	}
	out, err := execCmd(ctx, "yay", args...)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "status 429") || strings.Contains(message, "rate limit reached") || strings.Contains(message, "429 too many requests") {
			return "", client.Pause("")
		}
	}
	return out, err
}

func ListUpdates(ctx context.Context, client *aur.Client) (items []PackageItem, repoOnly bool, err error) {
	out, err := queryYay(ctx, client, "-Qu", "--color=never")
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
				Status: Update,
				Stats:  stats,
			})
		}
	}
	return items
}

// One query for the entire inventory, including sizes. Keep the compact
// queries as a fallback for older or incomplete pacman output.
func inventory(ctx context.Context, flag string) ([]PackageItem, error) {
	out, err := execCmd(ctx, "pacman", flag, "--color=never")
	if err != nil && !isEmptyQueryExit(err, out) {
		return nil, err
	}
	return parseInventory(out, flag), nil
}

func parseInventory(out, flag string) []PackageItem {
	items := make([]PackageItem, 0, strings.Count(out, "\n\n")+1)
	var p *PackageItem
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" || line[0] == ' ' {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "Name" {
			items = append(items, PackageItem{Name: value, Repo: "repo", Status: Installed, Reason: "dependency"})
			p = &items[len(items)-1]
			if flag == "-Qtdi" {
				p.Repo = "orphan"
				p.Status = Orphan
			}
		}
		if p == nil {
			continue
		}
		switch key {
		case "Version":
			p.Version = value
		case "Description":
			p.Description = value
		case "Installed Size":
			p.Size = value
		case "Install Reason":
			if strings.HasPrefix(value, "Explicitly") {
				p.Reason = "explicit"
			}
		}
	}
	return items
}

func ListInstalled(ctx context.Context) ([]PackageItem, error) {
	items, err := inventory(ctx, "-Qi")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	fallback := err != nil || len(items) == 0
	if fallback {
		out, err := execCmd(ctx, "pacman", "-Q")
		if err != nil && !isEmptyQueryExit(err, out) {
			return nil, err
		}
		items = ParsePacmanInstalled(out, "repo")
	}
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
	var explicit map[string]bool
	if fallback {
		explicit, err = names("-Qeq")
		if err != nil {
			return nil, err
		}
	}
	for i := range items {
		p := &items[i]
		if foreign[p.Name] {
			p.Repo = "foreign"
		}
		if fallback {
			p.Reason = "dependency"
		}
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
				Status:  Installed,
				Stats:   "-",
			})
		}
	}
	return items
}

func ListOrphans(ctx context.Context) ([]PackageItem, error) {
	if items, err := inventory(ctx, "-Qtdi"); err == nil {
		return items, nil
	}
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
			Status: Orphan,
			Stats:  "-",
		})
	}
	return items
}

func PackageInfo(ctx context.Context, client *aur.Client, name string) (string, error) {
	out, err := RepoInfo(ctx, name)
	if err == nil && strings.TrimSpace(out) != "" {
		return out, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	out, err = queryYay(ctx, client, "-Si", "--", name)
	if err == nil && strings.TrimSpace(out) != "" {
		return out, nil
	}
	local, localErr := LocalInfo(ctx, name)
	if limit := client.RateLimit(); localErr != nil && limit != nil {
		return "", limit
	}
	return local, localErr
}

func PKGBUILD(ctx context.Context, client *aur.Client, name string) (string, error) {
	out, err := queryYay(ctx, client, "-Gp", "--", name)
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
func Compare(ctx context.Context, local, available string) Status {
	out, err := execCmd(ctx, "vercmp", local, available)
	if err == nil {
		switch strings.TrimSpace(out) {
		case "-1":
			return Update
		case "0":
			return Installed
		case "1":
			return LocalNewer
		}
	}
	return Different
}

// FreshUpdates uses checkupdates' separate database only on explicit request.
func FreshUpdates(ctx context.Context, client *aur.Client) ([]PackageItem, bool, error) {
	out, err := execCmd(ctx, "checkupdates")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 2) {
		return nil, false, fmt.Errorf("checkupdates (pacman-contrib): %w", err)
	}
	rows := ParsePacmanUpdates(out)
	for i := range rows {
		rows[i].Repo = "repo"
	}
	raw, err := queryYay(ctx, client, "-Qua", "--color=never")
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if err != nil && !isEmptyQueryExit(err, raw) {
		return rows, true, nil
	}
	aur := ParsePacmanUpdates(raw)
	if len(aur) == 0 && strings.TrimSpace(raw) != "" {
		return rows, true, nil
	}
	for i := range aur {
		aur[i].Repo = "aur"
	}
	return append(rows, aur...), false, nil
}
