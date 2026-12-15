package pacman

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestQueryDiagnosticsAreNotPackages(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\necho 'error: invalid database' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "pacman"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	ctx := t.Context()
	if rows, err := SearchRepo(ctx, "a"); err == nil || len(rows) != 0 {
		t.Errorf("search: %v, %v", rows, err)
	}
	if rows, err := InstalledPackages(ctx); err == nil || len(rows) != 0 {
		t.Errorf("installed map: %v, %v", rows, err)
	}
	if rows, err := ListInstalled(ctx); err == nil || len(rows) != 0 {
		t.Errorf("installed: %v, %v", rows, err)
	}
	if rows, err := ListOrphans(ctx); err == nil || len(rows) != 0 {
		t.Errorf("orphans: %v, %v", rows, err)
	}
	if rows, _, err := ListUpdates(ctx); err == nil || len(rows) != 0 {
		t.Errorf("updates: %v, %v", rows, err)
	}
}

func BenchmarkParseSearch(b *testing.B) {
	raw := strings.Repeat("extra/example 1.0-1 [installed: 0.9-1]\n    Package description\n", 24000)
	for b.Loop() {
		ParsePacmanSearch(raw)
	}
}

func TestParsePacmanSearch(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantCount int
		validate  func(t *testing.T, items []PackageItem)
	}{
		{
			name: "standard and installed packages",
			raw: `
extra/alacritty 0.17.0-1.2 [installed]
    A fast terminal emulator
core/bash 5.2.037-1
    The GNU Bourne Again shell
`,
			wantCount: 2,
			validate: func(t *testing.T, items []PackageItem) {
				if items[0].Repo != "extra" || items[0].Name != "alacritty" || items[0].Status != "installed" {
					t.Errorf("unexpected first item: %+v", items[0])
				}
				if items[1].Repo != "core" || items[1].Name != "bash" || items[1].Status != "-" {
					t.Errorf("unexpected second item: %+v", items[1])
				}
			},
		},
		{
			name: "localized installed status",
			raw: `
extra/neovim 0.10.4-1 [установлен: 0.10.3-2]
    Vim-fork focused on extensibility
`,
			wantCount: 1,
			validate: func(t *testing.T, items []PackageItem) {
				if items[0].Status != "installed" {
					t.Errorf("expected installed status for russian locale, got %s", items[0].Status)
				}
			},
		},
		{
			name: "package without explicit repo prefix",
			raw: `
localpkg 1.0.0-1
    Standalone package
`,
			wantCount: 1,
			validate: func(t *testing.T, items []PackageItem) {
				if items[0].Repo != "repo" || items[0].Name != "localpkg" {
					t.Errorf("expected default repo, got %+v", items[0])
				}
			},
		},
		{
			name:      "empty and blank lines",
			raw:       "\n   \n\t\n",
			wantCount: 0,
			validate:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := ParsePacmanSearch(tt.raw)
			if len(items) != tt.wantCount {
				t.Fatalf("ParsePacmanSearch() got %d items, want %d", len(items), tt.wantCount)
			}
			if tt.validate != nil {
				tt.validate(t, items)
			}
		})
	}
}

func TestParsePacmanUpdates(t *testing.T) {
	raw := ":: Searching AUR for updates...\n-> Missing AUR Debug Packages\n\x1b[1mcore/linux\x1b[0m 6.8.1 -> 6.8.2 [ignored]\nparu-bin 2.0.1 -> 2.0.3\n"
	items := ParsePacmanUpdates(raw)
	if len(items) != 2 {
		t.Fatalf("expected 2 updates, got %d: %+v", len(items), items)
	}
	if items[0].Repo != "core" || items[0].Name != "linux" || items[0].Version != "6.8.1 -> 6.8.2" || items[0].Status != "pending" || items[0].Stats != "[ignored]" {
		t.Fatalf("unexpected first update item: %+v", items[0])
	}
	if items[1].Repo != "aur" || items[1].Name != "paru-bin" || items[1].Version != "2.0.1 -> 2.0.3" || items[1].Stats != "-" {
		t.Fatalf("unexpected second update item: %+v", items[1])
	}
}

func TestParsePacmanInstalledAndOrphans(t *testing.T) {
	installed := ParsePacmanInstalled("git 2.45.0-1\n\nneovim 0.10.0-1\n", "repo")
	if len(installed) != 2 {
		t.Fatalf("expected 2 installed items, got %d", len(installed))
	}
	if installed[0].Name != "git" || installed[0].Version != "2.45.0-1" || installed[0].Repo != "repo" || installed[0].Status != "installed" {
		t.Fatalf("unexpected installed item: %+v", installed[0])
	}

	orphans := ParsePacmanOrphans("libfoo\n\n  libbar \n")
	if len(orphans) != 2 {
		t.Fatalf("expected 2 orphans, got %d", len(orphans))
	}
	if orphans[0].Repo != "orphan" || orphans[0].Name != "libfoo" || orphans[0].Status != "unneeded" {
		t.Fatalf("unexpected first orphan item: %+v", orphans[0])
	}
	if orphans[1].Name != "libbar" {
		t.Fatalf("unexpected second orphan item: %+v", orphans[1])
	}
}

func TestLivePacmanOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live pacman tests in short mode")
	}
	if _, err := exec.LookPath("pacman"); err != nil {
		t.Skip("pacman not found, skipping live tests")
	}
	ctx := context.Background()

	t.Run("ListUpdates", func(t *testing.T) {
		items, _, err := ListUpdates(ctx)
		if err != nil {
			t.Fatalf("ListUpdates failed: %v", err)
		}
		t.Logf("ListUpdates returned %d items", len(items))
	})

	t.Run("ListInstalled", func(t *testing.T) {
		items, err := ListInstalled(ctx)
		if err != nil {
			t.Fatalf("ListInstalled failed: %v", err)
		}
		seen := make(map[string]bool)
		for _, it := range items {
			if seen[it.Name] {
				t.Fatalf("duplicate package in ListInstalled: %s", it.Name)
			}
			seen[it.Name] = true
		}
	})

	t.Run("PackageInfo", func(t *testing.T) {
		info, err := PackageInfo(ctx, "coreutils")
		if err != nil || !strings.Contains(info, "coreutils") {
			t.Fatalf("PackageInfo(coreutils) failed: %v, out: %s", err, info)
		}
	})
}
