package pacman

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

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

func TestLivePacmanOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live pacman tests in short mode")
	}
	if _, err := exec.LookPath("pacman"); err != nil {
		t.Skip("pacman not found, skipping live tests")
	}
	ctx := context.Background()

	t.Run("ListUpdates", func(t *testing.T) {
		items, err := ListUpdates(ctx)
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
