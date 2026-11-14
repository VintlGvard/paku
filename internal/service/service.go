package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/VintlGvard/paku/internal/aur"
	"github.com/VintlGvard/paku/internal/cache"
	"github.com/VintlGvard/paku/internal/pacman"
)

type PackageRow struct {
	Repo   string
	Name   string
	Ver    string
	Status string
	Stats  string
}

type PackageDetails struct {
	Name string
	Info string
	URL  string
}

type Manager struct {
	aurClient *aur.Client
	cache     *cache.Store
	instMu    sync.Mutex
}

func NewManager() *Manager {
	return &Manager{
		aurClient: aur.NewClient(),
		cache:     cache.New(3 * time.Minute),
	}
}

func (m *Manager) ClearCache() {
	m.cache.Clear()
}

func (m *Manager) getInstalledMap(ctx context.Context) map[string]string {
	if val, ok := m.cache.Get("installed:map"); ok {
		if mp, ok := val.(map[string]string); ok {
			return mp
		}
	}
	m.instMu.Lock()
	defer m.instMu.Unlock()
	if val, ok := m.cache.Get("installed:map"); ok {
		if mp, ok := val.(map[string]string); ok {
			return mp
		}
	}
	mp, err := pacman.InstalledPackages(ctx)
	if err == nil && mp != nil {
		m.cache.Set("installed:map", mp)
		return mp
	}
	return nil
}

func calcStatus(name, ver, fallback string, inst map[string]string) string {
	if instVer, ok := inst[name]; ok {
		if ver != "" && instVer != "" && ver != instVer {
			return "update"
		}
		return "installed"
	}
	return fallback
}

func (m *Manager) Search(ctx context.Context, query string, onRepoFound ...func([]PackageRow)) ([]PackageRow, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}

	cacheKey := "search:" + strings.ToLower(query)
	if val, ok := m.cache.Get(cacheKey); ok {
		if rows, ok := val.([]PackageRow); ok {
			return rows, nil
		}
	}

	var (
		wg           sync.WaitGroup
		repoPkgs     []pacman.PackageItem
		repoErr      error
		aurPkgs      []aur.Package
		aurErr       error
		installedMap map[string]string
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		installedMap = m.getInstalledMap(ctx)
	}()

	go func() {
		defer wg.Done()
		repoPkgs, repoErr = pacman.SearchRepo(ctx, query)
		if ctx.Err() != nil {
			return
		}
		if len(onRepoFound) > 0 && onRepoFound[0] != nil && len(repoPkgs) > 0 {
			inst := m.getInstalledMap(ctx)
			repoRows := make([]PackageRow, len(repoPkgs))
			for i, p := range repoPkgs {
				repoRows[i] = PackageRow{
					Repo:   p.Repo,
					Name:   p.Name,
					Ver:    p.Version,
					Status: calcStatus(p.Name, p.Version, p.Status, inst),
					Stats:  "-",
				}
			}
			onRepoFound[0](repoRows)
		}
	}()

	go func() {
		defer wg.Done()
		aurPkgs, aurErr = m.aurClient.Search(ctx, query)
	}()

	wg.Wait()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if repoErr != nil && aurErr != nil {
		return nil, fmt.Errorf("repo: %w; aur: %v", repoErr, aurErr)
	}

	slices.SortFunc(aurPkgs, func(a, b aur.Package) int {
		return cmp.Compare(b.NumVotes, a.NumVotes)
	})

	seen := make(map[string]bool, len(repoPkgs))
	rows := make([]PackageRow, 0, len(repoPkgs)+len(aurPkgs))

	for _, p := range repoPkgs {
		seen[p.Name] = true
		rows = append(rows, PackageRow{
			Repo:   p.Repo,
			Name:   p.Name,
			Ver:    p.Version,
			Status: calcStatus(p.Name, p.Version, p.Status, installedMap),
			Stats:  "-",
		})
	}

	for _, p := range aurPkgs {
		if seen[p.Name] {
			continue
		}
		stats := fmt.Sprintf("+%d", p.NumVotes)
		if p.Popularity > 0 {
			stats = fmt.Sprintf("+%d %.1f", p.NumVotes, p.Popularity)
		}
		rows = append(rows, PackageRow{
			Repo:   "aur",
			Name:   p.Name,
			Ver:    p.Version,
			Status: calcStatus(p.Name, p.Version, "-", installedMap),
			Stats:  stats,
		})
	}

	if repoErr == nil && aurErr == nil {
		m.cache.Set(cacheKey, rows)
	}
	return rows, nil
}

func (m *Manager) GetDetails(ctx context.Context, name string) (PackageDetails, error) {
	cacheKey := "info:" + name
	if val, ok := m.cache.Get(cacheKey); ok {
		if d, ok := val.(PackageDetails); ok {
			return d, nil
		}
	}

	info, err := pacman.PackageInfo(ctx, name)
	if ctx.Err() != nil {
		return PackageDetails{}, ctx.Err()
	}
	if err != nil && len(info) == 0 {
		return PackageDetails{}, err
	}

	url := ""
	for line := range strings.SplitSeq(info, "\n") {
		if key, u, ok := strings.Cut(strings.TrimSpace(line), ":"); ok && strings.TrimSpace(key) == "URL" {
			url = strings.TrimSpace(u)
			break
		}
	}

	details := PackageDetails{
		Name: name,
		Info: info,
		URL:  url,
	}

	if err == nil {
		m.cache.Set(cacheKey, details)
	}
	return details, nil
}

func (m *Manager) GetPKGBUILD(ctx context.Context, name string) (string, error) {
	cacheKey := "pkgbuild:" + name
	if val, ok := m.cache.Get(cacheKey); ok {
		if s, ok := val.(string); ok {
			return s, nil
		}
	}

	content, err := pacman.PKGBUILD(ctx, name)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}

	m.cache.Set(cacheKey, content)
	return content, nil
}

func toRows(items []pacman.PackageItem) []PackageRow {
	rows := make([]PackageRow, len(items))
	for i, it := range items {
		rows[i] = PackageRow{
			Repo:   it.Repo,
			Name:   it.Name,
			Ver:    it.Version,
			Status: it.Status,
			Stats:  it.Stats,
		}
	}
	return rows
}

func (m *Manager) ListUpdates(ctx context.Context) ([]PackageRow, error) {
	items, err := pacman.ListUpdates(ctx)
	if err != nil {
		return nil, err
	}
	return toRows(items), nil
}

func (m *Manager) ListInstalled(ctx context.Context) ([]PackageRow, error) {
	items, err := pacman.ListInstalled(ctx)
	if err != nil {
		return nil, err
	}
	return toRows(items), nil
}

func (m *Manager) ListOrphans(ctx context.Context) ([]PackageRow, error) {
	items, err := pacman.ListOrphans(ctx)
	if err != nil {
		return nil, err
	}
	return toRows(items), nil
}
