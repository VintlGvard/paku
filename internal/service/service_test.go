package service

import (
	"compress/gzip"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VintlGvard/paku/internal/pacman"
)

func TestCalcStatus(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "vercmp"), []byte("#!/bin/sh\necho -1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	installedMap := map[string]string{
		"ripgrep": "14.1.0-1",
		"curl":    "8.6.0-1",
	}

	tests := []struct {
		name     string
		pkgName  string
		ver      string
		fallback string
		want     string
	}{
		{
			name:     "matching version installed",
			pkgName:  "ripgrep",
			ver:      "14.1.0-1",
			fallback: "-",
			want:     "installed",
		},
		{
			name:     "new version available -> update",
			pkgName:  "curl",
			ver:      "8.7.0-1",
			fallback: "-",
			want:     "update",
		},
		{
			name:     "not installed -> fallback",
			pkgName:  "htop",
			ver:      "3.3.0-1",
			fallback: "-",
			want:     "-",
		},
		{
			name:     "fallback preserved for uninstalled with custom flag",
			pkgName:  "git",
			ver:      "2.45.0-1",
			fallback: "orphan",
			want:     "orphan",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewManager().status(t.Context(), tt.pkgName, tt.ver, pacman.Status(tt.fallback), installedMap)
			if string(got) != tt.want {
				t.Fatalf("calcStatus(%q, %q) = %q, want %q", tt.pkgName, tt.ver, got, tt.want)
			}
		})
	}
}

func TestServiceSearchCache(t *testing.T) {
	mgr := NewManager()
	ctx := context.Background()

	mgr.cache.Set("search:ripgrep", []PackageRow{
		{Repo: "extra", Name: "ripgrep", Ver: "14.1.0", Status: "installed"},
	})

	rows, err := mgr.Search(ctx, "ripgrep")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 1 || rows[0].Name != "ripgrep" {
		t.Fatalf("expected cached row, got: %+v", rows)
	}
}

func TestYayRateLimitSharedWithSearch(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	log := filepath.Join(bin, "calls")
	for name, script := range map[string]string{
		"yay": "echo x >> '" + log + "'\necho 'status 429: Rate limit reached' >&2\nexit 1",
		"pacman": `case "$1" in
-Qu) echo 'bash 1 -> 2';;
-Ss) echo 'core/bash 2';;
-Q) echo 'bash 2';;
-Si) echo 'Name : bash';;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager()
	for range 2 {
		rows, partial, err := m.ListUpdates(t.Context())
		if err != nil || !partial || len(rows) != 1 {
			t.Fatalf("repo fallback: %v %v %v", rows, partial, err)
		}
		m.ClearCache()
	}
	if _, err := m.GetDetails(t.Context(), "bash"); err != nil {
		t.Fatal(err)
	}
	if m.aurClient.RateLimit() == nil {
		t.Fatal("yay did not pause AUR RPC")
	}
	if rows, err := m.Search(t.Context(), "bash"); len(rows) != 1 || err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("want partial results and cooldown, got %v %v", rows, err)
	}
	if data, err := os.ReadFile(log); err != nil || string(data) != "x\n" {
		t.Fatalf("expected one yay call, got %q: %v", data, err)
	}
}

func TestOfflineCatalogDuringRateLimit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	if err := os.Mkdir(filepath.Join(dir, "paku"), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "paku", "aur-v1.cache"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(file)
	if _, err := z.Write([]byte(`[{"Name":"beta","Version":"3"},{"Name":"alpha-bin","Version":"2","URL":"https://example.org","Description":"Code editor"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
case "$1" in
-Q) echo 'alpha-bin 2';;
-Ss) test "$4" = . || exit 1
echo 'core/beta 1';;
esac`
	if err := os.WriteFile(filepath.Join(dir, "pacman"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	m.EnableIndex(t.Context())
	m.aurClient.Pause("")
	rows, err := m.Search(t.Context(), "")
	if err != nil || len(rows) != 2 || rows[0].Name != "alpha-bin" || rows[0].Status != pacman.Installed || rows[1].Repo != "core" {
		t.Fatalf("catalog: %v %v", rows, err)
	}
	rows, err = m.Search(t.Context(), "EDITOR")
	if err != nil || len(rows) != 1 || rows[0].URL != "https://example.org" {
		t.Fatalf("offline description search: %v %v", rows, err)
	}
}

func TestEmptySearchCatalog(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
-Q) echo 'zoo 1';;
-Ss) test "$4" = . || exit 2
echo 'first/zoo 1
second/alpha 2
    An editor
second/zoo 3';;
esac`
	if err := os.WriteFile(filepath.Join(bin, "pacman"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	m := NewManager()
	rows, err := m.Search(t.Context(), " ")
	if err != nil || len(rows) != 2 || rows[0].Name != "alpha" || rows[0].Description != "An editor" || rows[1].Repo != "first" || rows[1].Status != pacman.Installed {
		t.Fatalf("unexpected catalog: %v %v", rows, err)
	}
	t.Setenv("PATH", t.TempDir())
	if cached, err := m.Search(t.Context(), ""); err != nil || len(cached) != 2 {
		t.Fatal("catalog not cached", err)
	}
	m.ClearCache()
	if _, err := m.Search(t.Context(), ""); err == nil {
		t.Fatal("refresh must report missing pacman")
	}
}

func TestSingleCharacterSearch(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$1\" in\n-Q) echo 'bash 1';;\n-Ss) echo 'core/bash 2';;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "pacman"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	rows, err := NewManager().Search(t.Context(), "a", func([]PackageRow) {
		t.Error("redundant partial result without AUR search")
	})
	if err != nil || len(rows) != 1 || rows[0].Status != "different" {
		t.Fatalf("unexpected results: %v, %v", rows, err)
	}
}

func TestLiveSearch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live search in short mode")
	}
	if _, err := exec.LookPath("pacman"); err != nil {
		t.Skip("pacman not found, skipping live search test")
	}

	mgr := NewManager()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rows, err := mgr.Search(ctx, "ripgrep")
	if err != nil && len(rows) == 0 {
		t.Fatalf("live search failed: %v", err)
	}
	if err != nil {
		t.Logf("partial live search: %v", err)
	}
	if len(rows) == 0 {
		t.Fatalf("expected search results for ripgrep, got 0")
	}

	found := false
	for _, r := range rows {
		if r.Name == "ripgrep" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("ripgrep package not found in search results: %+v", rows[:min(len(rows), 5)])
	}

	details, err := mgr.GetDetails(ctx, "ripgrep")
	if err != nil {
		t.Fatalf("failed to get details for ripgrep: %v", err)
	}
	if details.Name != "ripgrep" || details.Info == "" {
		t.Fatalf("unexpected details: %+v", details)
	}
}

func TestConcurrentGetInstalledMap(t *testing.T) {
	mgr := NewManager()
	ctx := context.Background()

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = mgr.getInstalledMap(ctx)
		}()
	}
	wg.Wait()
}

func TestRankAndStableTies(t *testing.T) {
	rows := []PackageRow{{Name: "description"}, {Name: "myvim"}, {Name: "n-vim"}, {Name: "vim-git"}, {Name: "vim"}, {Name: "vim-bin"}}
	rank(rows, "VIM")
	for i, name := range []string{"vim", "vim-git", "vim-bin", "n-vim", "myvim", "description"} {
		if rows[i].Name != name {
			t.Error(rows)
		}
	}
}

func TestFailedRecipeCanRetry(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	write := func(code string) {
		if err := os.WriteFile(filepath.Join(bin, "yay"), []byte("#!/bin/sh\n"+code+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager()
	write("exit 1")
	if _, err := m.GetPKGBUILD(t.Context(), "pkg"); err == nil {
		t.Fatal("expected fetch error")
	}
	write("echo pkgname=pkg")
	if got, err := m.GetPKGBUILD(t.Context(), "pkg"); err != nil || got != "pkgname=pkg\n" {
		t.Fatal(got, err)
	}
}

func BenchmarkRank(b *testing.B) {
	src := make([]PackageRow, 12000)
	names := []string{"lib-foo", "tool", "foo", "other-foo", "fooutil", "myfoo"}
	for i := range src {
		src[i].Name = names[i%len(names)]
	}
	rows := make([]PackageRow, len(src))
	b.ReportAllocs()
	for b.Loop() {
		copy(rows, src)
		rank(rows, "foo")
	}
}
