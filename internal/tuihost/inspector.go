package tuihost

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/VintlGvard/LugoTUI/tui"
	"github.com/VintlGvard/paku/internal/pacman"
)

func (r *Runner) onPkgEvent(rt *tui.Runtime, payload any, delay time.Duration) {
	index := rt.State(r.tableID()).Selected
	if index < 0 || index >= len(r.visible) {
		return
	}
	r.pin = true
	r.current = r.visible[index]
	r.inspectPkg(rt, r.current.Name, r.current.Status, delay)
}

func (r *Runner) inspectPkg(rt *tui.Runtime, pkgName string, status pacman.Status, delay time.Duration) {
	r.resetDetails(rt)
	if pkgName == "" {
		return
	}
	if status == "" {
		status = pacman.Available
	}
	rt.CancelTaskNamed("pkgbuild")
	rt.CancelTaskNamed("files")
	r.pkgURL = ""
	r.selectedPkg = pkgName
	r.setSelectedStatus(rt, status)
	r.inspectMode = "info"
	_ = rt.Patch("inspector_panel", map[string]any{"title": " " + pkgName + " (Info) "})
	if r.current.Repo == "aur" && r.current.Metadata != "" && !r.cfg.TestMode {
		rt.CancelTaskNamed("info")
		p := r.current
		info := fmt.Sprintf("Name: %s\nVersion: %s\nRepository: aur\nDescription: %s\nURL: %s\n", p.Name, p.Ver, p.Description, p.URL)
		r.card = parseCard(p.Name, info, p.URL)
		r.card.text += "\nF5 · Fetch full details via yay"
		r.drawCard(rt)
		return
	}
	_ = rt.Patch("inspector_viewport", map[string]any{"text": r.preview() + "Loading details…", "show_line_numbers": false})

	r.startFetchInfoTask(rt, pkgName, delay)
}

func (r *Runner) startFetchInfoTask(rt *tui.Runtime, name string, delay time.Duration) {
	if name == "" {
		return
	}
	if r.cfg.TestMode {
		info := fmt.Sprintf(
			"Repository      : %s\nName            : %s\nVersion         : %s\nDescription     : High performance package in PAKU simulation\nArchitecture    : x86_64\nURL             : https://archlinux.org\nLicenses        : Apache-2.0\nDepends On      : glibc gcc-libs\nDownload Size   : 14.20 MiB\nInstalled Size  : 42.10 MiB\nPackager        : Arch Linux Packager\nBuild Date      : Fri 31 Oct 2026\nValidated By    : MD5 Sum  SHA-256 Sum  Signature\n",
			r.current.Repo, name, r.current.Ver,
		)
		r.onInfoDone(rt, map[string]any{"name": name, "info": info, "url": "https://archlinux.org"})
		return
	}
	source := ""
	if r.activeMode == "installed" || r.activeMode == "orphans" {
		source = "local"
	} else if r.current.Repo != "" && r.current.Repo != "unknown" && r.current.Repo != "aur" && r.current.Repo != "foreign" {
		source = "repo"
	}
	_, _ = rt.StartTaskDebounced("info", delay, "info_done", func(ctx context.Context) (map[string]any, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		details, err := r.mgr.Details(ctx, name, source)
		if err != nil {
			return map[string]any{"name": name, "info": "Failed to load info: " + err.Error()}, nil
		}
		return map[string]any{"name": name, "info": details.Info, "url": details.URL}, nil
	})
}

func (r *Runner) startFetchPKGBUILDTask(rt *tui.Runtime, name string) {
	if name == "" {
		return
	}
	if r.cfg.TestMode {
		pkgbuild := fmt.Sprintf(
			"# Maintainer: Arch User <user@archlinux.org>\npkgname=%s\npkgver=1.0.0\npkgrel=1\npkgdesc=\"Package %s in PAKU simulation\"\narch=('x86_64')\nurl=\"https://archlinux.org\"\nlicense=('MIT')\ndepends=('glibc')\nmakedepends=('cargo')\nsource=(\"$pkgname-$pkgver.tar.gz\")\nsha256sums=('SKIP')\n\nbuild() {\n  cd \"$pkgname-$pkgver\"\n}\n\npackage() {\n  install -Dm755 \"$pkgname\" \"$pkgdir/usr/bin/$pkgname\"\n}\n",
			name, name,
		)
		r.onPKGBUILDDone(rt, map[string]any{"name": name, "pkgbuild": pkgbuild})
		return
	}
	_, _ = rt.StartTaskNamed("pkgbuild", "pkgbuild_done", func(ctx context.Context) (map[string]any, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		content, err := r.mgr.GetPKGBUILD(ctx, name)
		if err != nil {
			return map[string]any{"name": name, "pkgbuild": "Error: " + err.Error()}, nil
		}
		return map[string]any{"name": name, "pkgbuild": content}, nil
	})
}

func (r *Runner) showInfo(rt *tui.Runtime) {
	if r.selectedPkg == "" {
		return
	}
	r.resetDetails(rt)
	r.updateActionButtons(rt)
	rt.CancelTaskNamed("pkgbuild")
	rt.CancelTaskNamed("files")
	r.inspectMode = "info"
	_ = rt.Patch("inspector_panel", map[string]any{"title": " " + r.selectedPkg + " (Info) "})
	_ = rt.Patch("inspector_viewport", map[string]any{"text": "Loading info...", "show_line_numbers": false})
	r.startFetchInfoTask(rt, r.selectedPkg, 0)
}

func (r *Runner) togglePKGBUILD(rt *tui.Runtime) {
	if r.selectedPkg == "" {
		setStatus(rt, "Select a package first", "WARN", cYellow)
		return
	}
	if len(r.parents) > 0 {
		return
	}
	if r.inspectMode != "pkgbuild" {
		r.resetDetails(rt)
		rt.CancelTaskNamed("files")
		rt.CancelTaskNamed("info")
		r.inspectMode = "pkgbuild"
		_ = rt.Patch("inspector_panel", map[string]any{"title": " " + r.selectedPkg + " (PKGBUILD) "})
		_ = rt.Patch("inspector_viewport", map[string]any{"text": "Fetching PKGBUILD via yay -Gp...", "show_line_numbers": true})
		r.startFetchPKGBUILDTask(rt, r.selectedPkg)
	} else {
		r.showInfo(rt)
	}
}

func isValidWebURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

func (r *Runner) openWebsite(rt *tui.Runtime) {
	if !isValidWebURL(r.pkgURL) {
		setStatus(rt, "No valid HTTP/HTTPS URL found for selected package", "WARN", cYellow)
		return
	}
	cmd := exec.Command("xdg-open", r.pkgURL)
	if err := cmd.Start(); err != nil {
		setStatus(rt, "Failed to open browser: "+err.Error(), "WARN", cYellow)
		return
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("xdg-open: %v", err)
		}
	}()
	setStatus(rt, "Opened: "+r.pkgURL, "BROWSER", cCyan)
}

func (r *Runner) onInfoDone(rt *tui.Runtime, payload any) {
	name := payloadString(payload, "name", "")
	if name == "" || name != r.selectedPkg || r.inspectMode != "info" {
		return
	}
	info := payloadString(payload, "info", "")
	if info == "" {
		return
	}
	r.card = parseCard(name, info, payloadString(payload, "url", ""))
	if desc := r.current.Description; desc != "" && !strings.Contains(r.card.text, desc) {
		r.card.text = desc + "\n" + r.card.text
	}
	r.drawCard(rt)
}

func (r *Runner) onPKGBUILDDone(rt *tui.Runtime, payload any) {
	name := payloadString(payload, "name", "")
	if name == "" || name != r.selectedPkg || r.inspectMode != "pkgbuild" {
		return
	}
	pkgbuild := payloadString(payload, "pkgbuild", "")
	if pkgbuild == "" {
		return
	}
	r.recipe = pkgbuild
	_ = rt.Patch("inspector_viewport", map[string]any{"text": pkgbuild, "show_line_numbers": true, "soft_wrap": false})
	_ = rt.Patch("inspector_panel", map[string]any{"title": " " + name + " (PKGBUILD) · / Find "})

}
