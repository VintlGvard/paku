package service

import (
	"context"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func TestCalcStatus(t *testing.T) {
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
			got := calcStatus(tt.pkgName, tt.ver, tt.fallback, installedMap)
			if got != tt.want {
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

func TestLiveSearch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live search in short mode")
	}
	if _, err := exec.LookPath("pacman"); err != nil {
		t.Skip("pacman not found, skipping live search test")
	}

	mgr := NewManager()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rows, err := mgr.Search(ctx, "ripgrep")
	if err != nil {
		t.Fatalf("live search failed: %v", err)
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
