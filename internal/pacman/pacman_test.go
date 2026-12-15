package pacman

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/VintlGvard/paku/internal/aur"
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
	if rows, _, err := ListUpdates(ctx, aur.NewClient()); err == nil || len(rows) != 0 {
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
	if items[0].Repo != "core" || items[0].Name != "linux" || items[0].Installed != "6.8.1" || items[0].Version != "6.8.2" || items[0].Status != Update || items[0].Stats != "[ignored]" {
		t.Fatalf("unexpected first update item: %+v", items[0])
	}
	if items[1].Repo != "unknown" || items[1].Name != "paru-bin" || items[1].Installed != "2.0.1" || items[1].Version != "2.0.3" || items[1].Stats != "-" {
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
		items, _, err := ListUpdates(ctx, aur.NewClient())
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
		info, err := PackageInfo(ctx, aur.NewClient(), "coreutils")
		if err != nil || !strings.Contains(info, "coreutils") {
			t.Fatalf("PackageInfo(coreutils) failed: %v, out: %s", err, info)
		}
	})
}

func TestInstalledInventory(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
 -Q) printf 'local-tool 1\nlibfoo 2\nbash 3\n';;
 -Qmq) echo local-tool;;
 -Qeq) printf 'local-tool\nbash\n';;
 -Qtd) echo "libfoo 2";;
 -Qlq) echo /usr/bin/bash;;
 -Qoq) echo bash;;
 -Gp) echo "offline" >&2;exit 1;;
 *) exit 2;;
esac
`
	for _, name := range []string{"pacman", "yay"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	rows, err := ListInstalled(t.Context())
	if err != nil || len(rows) != 3 || rows[0].Repo != "foreign" || rows[1].Reason != "dependency" || rows[2].Reason != "explicit" {
		t.Fatalf("inventory: %+v %v", rows, err)
	}
	orphans, err := ListOrphans(t.Context())
	if err != nil || len(orphans) != 1 || orphans[0].Version != "2" || orphans[0].Name != "libfoo" {
		t.Fatalf("orphans: %+v %v", orphans, err)
	}
	if got, err := Owner(t.Context(), "/usr/bin/bash"); got != "bash" || err != nil {
		t.Fatal(got, err)
	}
	if got, err := Files(t.Context(), "bash"); got != "/usr/bin/bash\n" || err != nil {
		t.Fatal(got, err)
	}
	if _, err := PKGBUILD(t.Context(), aur.NewClient(), "bash"); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatal(err)
	}
}

func TestDescriptionContinuation(t *testing.T) {
	rows := ParsePacmanSearch("extra/a 1\n    a package\n    wrapped\nextra/b 2\n    another\n")
	if len(rows) != 2 || rows[0].Description != "a package wrapped" || rows[1].Description != "another" {
		t.Fatal(rows)
	}
}

func TestVersionDirection(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if got := Compare(t.Context(), "2", "1"); got != "different" {
		t.Fatal(got)
	}
	for output, want := range map[string]string{"-1": "update", "1": "local newer", "0": "installed"} {
		if err := os.WriteFile(filepath.Join(bin, "vercmp"), []byte("#!/bin/sh\necho "+output+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
		if got := Compare(t.Context(), "a", "b"); string(got) != want {
			t.Fatal(got)
		}
	}
}
func TestArchVersionRules(t *testing.T) {
	if _, err := exec.LookPath("vercmp"); err != nil {
		t.Skip("requires Arch vercmp")
	}
	for _, tc := range [][3]string{{"2:1.0-1", "1:3.6-1", "local newer"}, {"1.5-1", "1.5", "installed"}, {"1.0-2", "1.0-3", "update"}} {
		if got := Compare(t.Context(), tc[0], tc[1]); string(got) != tc[2] {
			t.Error(tc, got)
		}
	}
}

func TestDetailedInventoryAndFreshUpdates(t *testing.T) {
	bin := t.TempDir()
	write := func(name, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	write("pacman", `case "$1" in
 -Qi|-Qtdi) printf 'Name : lib\nVersion : 2\nDescription : My package\nInstalled Size : 512 KiB\nInstall Reason : Explicitly installed\n';;
 -Qmq) echo lib;;
 *) exit 2;;
 esac`)
	rows, err := ListInstalled(t.Context())
	if err != nil || len(rows) != 1 || rows[0].Size != "512 KiB" || rows[0].Reason != "explicit" || rows[0].Repo != "foreign" {
		t.Fatal(rows, err)
	}
	rows, err = ListOrphans(t.Context())
	if err != nil || len(rows) != 1 || rows[0].Size != "512 KiB" || rows[0].Status != Orphan {
		t.Fatal(rows, err)
	}
	client := aur.NewClient()
	if _, _, err := FreshUpdates(t.Context(), client); err == nil {
		t.Fatal("missing helper")
	}
	write("checkupdates", "echo 'foo 1 -> 2'")
	write("yay", "exit 42")
	rows, partial, err := FreshUpdates(t.Context(), client)
	if err != nil || !partial || len(rows) != 1 || rows[0].Repo != "repo" {
		t.Fatal(rows, partial, err)
	}
	write("checkupdates", "exit 2")
	write("yay", `[ "$1" = -Qua ] || exit 3
 echo 'bar 3 -> 4'`)
	rows, partial, err = FreshUpdates(t.Context(), client)
	if err != nil || partial || len(rows) != 1 || rows[0].Repo != "aur" {
		t.Fatal(rows, partial, err)
	}
	write("checkupdates", "exit 1")
	if _, _, err := FreshUpdates(t.Context(), client); err == nil {
		t.Fatal("failure interpreted as empty")
	}
}

func TestLiveArchInventory(t *testing.T) {
	if testing.Short() {
		t.Skip("live inventory")
	}
	if _, err := exec.LookPath("pacman"); err != nil {
		t.Skip("pacman not installed")
	}
	ctx := t.Context()
	rows, err := ListInstalled(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range rows {
		if p.Name == "pacman" && p.Size != "" && p.Version != "" && p.Description != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("pacman inventory lacks size or version")
	}
	if name, err := Owner(ctx, "/usr/bin/pacman"); err != nil || name != "pacman" {
		t.Fatal(name, err)
	}
	if files, err := Files(ctx, "pacman"); err != nil || !strings.Contains(files, "/usr/bin/pacman") {
		t.Fatal("missing pacman binary", err)
	}
	if _, err := ListOrphans(ctx); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkInventory(b *testing.B) {
	raw := strings.Repeat("Name            : example\nVersion         : 1.0-1\nDescription     : Example package\nInstalled Size  : 34.00 MiB\nInstall Reason  : Explicitly installed\n\n", 4000)
	b.ReportAllocs()
	for b.Loop() {
		parseInventory(raw, "-Qi")
	}
}
