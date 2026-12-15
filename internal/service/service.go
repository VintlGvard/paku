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

	installed := make(chan map[string]string, 1)
	go func() {
		installed <- m.getInstalledMap(ctx)
	}()

	var aurPkgs []aur.Package
	var aurErr error
	aurDone := make(chan struct{})
	searchAUR := aur.CanSearch(query)
	if searchAUR {
		go func() {
			defer close(aurDone)
			aurPkgs, aurErr = m.aurClient.Search(ctx, query)
		}()
	} else {
		close(aurDone)
	}
	repoPkgs, repoErr := pacman.SearchRepo(ctx, query)
	installedMap := <-installed
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	rows := toRows(repoPkgs)
	for i := range rows {
		p := &rows[i]
		p.Status = calcStatus(p.Name, p.Ver, p.Status, installedMap)
	}
	select {
	case <-aurDone:
	default:
		if len(rows) > 0 && len(onRepoFound) > 0 && onRepoFound[0] != nil {
			onRepoFound[0](rows)
		}
		<-aurDone
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if repoErr != nil && !searchAUR {
		return nil, repoErr
	}
	if repoErr != nil && aurErr != nil {
		return nil, fmt.Errorf("repo: %w; aur: %v", repoErr, aurErr)
	}
	if len(rows) == 0 && aurErr != nil {
		return nil, aurErr
	}
	if len(aurPkgs) > 0 {
		rows = appendAUR(rows, aurPkgs, installedMap)
	}
	const maxCachedRows = 1000
	if repoErr == nil && aurErr == nil && installedMap != nil && len(rows) <= maxCachedRows {
		m.cache.Set(cacheKey, rows)
	}
	return rows, nil
}

func appendAUR(rows []PackageRow, aurPkgs []aur.Package, installedMap map[string]string) []PackageRow {
	slices.SortFunc(aurPkgs, func(a, b aur.Package) int {
		return cmp.Compare(b.NumVotes, a.NumVotes)
	})

	seen := make(map[string]bool, len(rows))
	for _, p := range rows {
		seen[p.Name] = true
	}
	rows = slices.Grow(rows, len(aurPkgs))
	for _, p := range aurPkgs {
		if seen[p.Name] {
			continue
		}
		var stats string
		if p.Popularity > 0 {
			stats = fmt.Sprintf("+%d %.1f", p.NumVotes, p.Popularity)
		} else {
			stats = fmt.Sprintf("+%d", p.NumVotes)
		}
		rows = append(rows, PackageRow{
			Repo:   "aur",
			Name:   p.Name,
			Ver:    p.Version,
			Status: calcStatus(p.Name, p.Version, "-", installedMap),
			Stats:  stats,
		})
	}

	return rows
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
	if err != nil {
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

	m.cache.Set(cacheKey, details)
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

func (m *Manager) ListUpdates(ctx context.Context) ([]PackageRow, bool, error) {
	items, repoOnly, err := pacman.ListUpdates(ctx)
	return toRows(items), repoOnly, err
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
