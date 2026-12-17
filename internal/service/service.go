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
	URL         string
	Description string
	Installed   string
	Reason      string
	Metadata    string
	Repo        string
	Name        string
	Ver         string
	Status      pacman.Status
	Size        string
	Stats       string
}

type PackageDetails struct {
	Name string
	Info string
	URL  string
}

type Manager struct {
	index     *aur.Index
	aurClient *aur.Client
	cache     *cache.Store
	instMu    sync.Mutex
}

func (m *Manager) EnableIndex(ctx context.Context) {
	m.index = aur.NewIndex(ctx)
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

func (m *Manager) AURRateLimit() error {
	return m.aurClient.RateLimit()
}

func (m *Manager) getInstalledMap(ctx context.Context) map[string]string {
	m.instMu.Lock()
	defer m.instMu.Unlock()
	if val, ok := m.cache.Get("installed:map"); ok {
		return val.(map[string]string)
	}
	mp, err := pacman.InstalledPackages(ctx)
	if err == nil && mp != nil {
		m.cache.Set("installed:map", mp)
		return mp
	}
	return nil
}

func (m *Manager) status(ctx context.Context, name, ver string, fallback pacman.Status, inst map[string]string) pacman.Status {
	if inst == nil && fallback == pacman.Available {
		return pacman.Unknown
	}
	instVer, ok := inst[name]
	if !ok {
		return fallback
	}
	if ver == "" || instVer == "" || ver == instVer {
		return pacman.Installed
	}
	key := "cmp:" + instVer + " " + ver
	if cached, ok := m.cache.Get(key); ok {
		return cached.(pacman.Status)
	}
	result := pacman.Compare(ctx, instVer, ver)
	if result != pacman.Different {
		m.cache.Set(key, result)
	}
	return result
}

func (m *Manager) CachedCatalog() []PackageRow {
	value, _ := m.cache.Get("search:")
	catalog, _ := value.(catalogResult)
	return catalog.rows
}

type catalogResult struct {
	rows    []PackageRow
	warning error
}

func (m *Manager) Search(ctx context.Context, query string, onRepoFound ...func([]PackageRow)) ([]PackageRow, error) {
	return m.SearchWithDelay(ctx, query, 0, onRepoFound...)
}

func (m *Manager) searchAUR(ctx context.Context, query string, rpcDelay time.Duration) ([]aur.Package, error) {
	if m.index != nil {
		rows, err := m.index.Search(ctx, query)
		if rows != nil || err == nil || query == "" || ctx.Err() != nil {
			return rows, err
		}
	}
	if rpcDelay > 0 && m.aurClient.RateLimit() == nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(rpcDelay):
		}
	}
	return m.aurClient.Search(ctx, query)
}

func (m *Manager) SearchWithDelay(ctx context.Context, query string, aurDelay time.Duration, onRepoFound ...func([]PackageRow)) ([]PackageRow, error) {
	query = strings.TrimSpace(query)
	cacheKey := "search:" + strings.ToLower(query)
	if val, ok := m.cache.Get(cacheKey); ok {
		if catalog, ok := val.(catalogResult); ok {
			return catalog.rows, catalog.warning
		}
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
	includeAUR := aur.CanSearch(query) || query == "" && m.index != nil
	if includeAUR {
		go func() {
			defer close(aurDone)
			aurPkgs, aurErr = m.searchAUR(ctx, query, aurDelay)
		}()
	} else {
		close(aurDone)
	}
	pattern := query
	if query == "" {
		pattern = "."
	}
	repoPkgs, repoErr := pacman.SearchRepo(ctx, pattern)
	installedMap := <-installed
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if query == "" {
		slices.SortStableFunc(repoPkgs, func(a, b pacman.PackageItem) int {
			return cmp.Compare(a.Name, b.Name)
		})
		repoPkgs = slices.CompactFunc(repoPkgs, func(a, b pacman.PackageItem) bool {
			return a.Name == b.Name
		})
	}
	rows := toRows(repoPkgs)
	for i := range rows {
		p := &rows[i]
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		p.Installed = installedMap[p.Name]
		p.Status = m.status(ctx, p.Name, p.Ver, p.Status, installedMap)
	}
	ranked := false
	select {
	case <-aurDone:
	default:
		if len(rows) > 0 && len(onRepoFound) > 0 && onRepoFound[0] != nil {
			if query != "" {
				rank(rows, query)
			}
			ranked = true
			onRepoFound[0](rows)
		}
		<-aurDone
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if repoErr != nil && !includeAUR {
		return nil, repoErr
	}
	if repoErr != nil && aurErr != nil && len(aurPkgs) == 0 {
		return nil, fmt.Errorf("repo: %w; aur: %v", repoErr, aurErr)
	}
	if len(rows) == 0 && aurErr != nil && len(aurPkgs) == 0 {
		return nil, aurErr
	}
	if len(aurPkgs) > 0 {
		rows = m.appendAUR(ctx, rows, aurPkgs, installedMap, query == "")
		if query == "" {
			slices.SortFunc(rows, func(a, b PackageRow) int { return cmp.Compare(a.Name, b.Name) })
		}
	}
	if query != "" && (!ranked || len(aurPkgs) > 0) {
		rank(rows, query)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var warning error
	if repoErr != nil {
		warning = fmt.Errorf("Repositories unavailable: %w", repoErr)
	} else if aurErr != nil && aurPkgs != nil {
		warning = aurErr
	} else if aurErr != nil {
		warning = fmt.Errorf("AUR unavailable: %w", aurErr)
	} else if installedMap == nil {
		warning = fmt.Errorf("Installed package list unavailable")
	}
	const maxCachedRows = 1000
	if query == "" {
		m.cache.Set(cacheKey, catalogResult{rows, warning})
	} else if warning == nil && len(rows) <= maxCachedRows {
		m.cache.Set(cacheKey, rows)
	}
	return rows, warning
}

func (m *Manager) appendAUR(ctx context.Context, rows []PackageRow, aurPkgs []aur.Package, installedMap map[string]string, catalog bool) []PackageRow {
	if !catalog {
		slices.SortFunc(aurPkgs, func(a, b aur.Package) int {
			return cmp.Compare(b.NumVotes, a.NumVotes)
		})
	}

	seen := make(map[string]bool, len(rows))
	for _, p := range rows {
		seen[p.Name] = true
	}
	rows = slices.Grow(rows, len(aurPkgs))
	for _, p := range aurPkgs {
		if ctx.Err() != nil {
			break
		}
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		var stats string
		if p.Popularity > 0 {
			stats = fmt.Sprintf("+%d %.1f", p.NumVotes, p.Popularity)
		} else {
			stats = fmt.Sprintf("+%d", p.NumVotes)
		}
		rows = append(rows, PackageRow{
			Repo:        "aur",
			Name:        p.Name,
			Ver:         p.Version,
			Description: p.Description, Installed: installedMap[p.Name], Metadata: aurSummary(p), URL: p.URL,
			Status: m.status(ctx, p.Name, p.Version, pacman.Available, installedMap),
			Stats:  stats,
		})
	}

	return rows
}

func (m *Manager) GetDetails(ctx context.Context, name string) (PackageDetails, error) {
	return m.Details(ctx, name, "")
}

func (m *Manager) Details(ctx context.Context, name, source string) (PackageDetails, error) {
	cacheKey := "info:" + source + ":" + name
	if val, ok := m.cache.Get(cacheKey); ok {
		if d, ok := val.(PackageDetails); ok {
			return d, nil
		}
	}

	var info string
	var err error
	switch source {
	case "local":
		info, err = pacman.LocalInfo(ctx, name)
	case "repo":
		info, err = pacman.RepoInfo(ctx, name)
	default:
		info, err = pacman.PackageInfo(ctx, m.aurClient, name)
	}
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

	content, err := pacman.PKGBUILD(ctx, m.aurClient, name)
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
			Size: it.Size, Description: it.Description, Installed: it.Installed, Reason: it.Reason, Repo: it.Repo,
			Name:   it.Name,
			Ver:    it.Version,
			Status: it.Status,
			Stats:  it.Stats,
		}
	}
	return rows
}

func (m *Manager) ListUpdates(ctx context.Context) ([]PackageRow, bool, error) {
	items, repoOnly, err := pacman.ListUpdates(ctx, m.aurClient)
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

func aurSummary(p aur.Package) string {
	var b strings.Builder
	if p.OutOfDate > 0 {
		b.WriteString("OUT OF DATE\n")
	}
	if p.Maintainer == "" {
		b.WriteString("ORPHANED · no maintainer\n")
	} else {
		fmt.Fprintf(&b, "Maintainer: %s\n", p.Maintainer)
	}
	if p.PackageBase != "" && p.PackageBase != p.Name {
		fmt.Fprintf(&b, "Base: %s\n", p.PackageBase)
	}
	if p.LastModified > 0 {
		fmt.Fprintf(&b, "Modified: %s\n", time.Unix(p.LastModified, 0).UTC().Format("2006-01-02"))
	}
	fmt.Fprintf(&b, "Votes: %d · Popularity: %.2f", p.NumVotes, p.Popularity)
	return b.String()
}

func rank(rows []PackageRow, query string) {
	q := strings.ToLower(query)
	part := "-" + q
	score := func(name string) int {
		name = strings.ToLower(name)
		switch {
		case name == q:
			return 0
		case strings.HasPrefix(name, q):
			return 1
		case strings.Contains(name, part):
			return 2
		case strings.Contains(name, q):
			return 3
		default:
			return 4
		}
	}
	// Five fixed relevance groups. Assign each row its final slot once,
	// preserving source order (including AUR votes) within each group.
	if len(rows) < 2 {
		return
	}
	var next [5]int
	slots := make([]int, len(rows))
	for i := range rows {
		group := score(rows[i].Name)
		slots[i] = group
		next[group]++
	}
	offset := 0
	for i, n := range next {
		next[i] = offset
		offset += n
	}
	for i, group := range slots {
		slots[i] = next[group]
		next[group]++
	}
	for i := range rows {
		for slots[i] != i {
			j := slots[i]
			rows[i], rows[j] = rows[j], rows[i]
			slots[i], slots[j] = slots[j], slots[i]
		}
	}
}

func (m *Manager) FreshUpdates(ctx context.Context) ([]PackageRow, bool, error) {
	items, partial, err := pacman.FreshUpdates(ctx, m.aurClient)
	return toRows(items), partial, err
}
