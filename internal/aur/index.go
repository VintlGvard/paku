package aur

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const indexTTL = 4 * time.Hour

type snapshot struct {
	packages []Package
	etag     string
	checked  time.Time
}

type Index struct {
	ctx       context.Context
	path, url string
	mu        sync.Mutex
	loading   chan struct{}
	data      snapshot
	err       error
	next      time.Time
}

func NewIndex(ctx context.Context) *Index {
	idx := &Index{ctx: ctx, url: "https://aur.archlinux.org/packages-meta-v1.json.gz"}
	dir, err := os.UserCacheDir()
	if err == nil {
		idx.path = filepath.Join(dir, "paku", "aur-v1.cache")
	}
	return idx
}

func (idx *Index) Search(ctx context.Context, query string) ([]Package, error) {
	idx.mu.Lock()
	if idx.loading == nil && time.Now().After(idx.next) {
		idx.loading = make(chan struct{})
		go idx.refresh(idx.data)
	}
	done := idx.loading
	idx.mu.Unlock()
	if done != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-done:
		}
	}
	idx.mu.Lock()
	data, err := idx.data, idx.err
	idx.mu.Unlock()
	if query == "" || data.packages == nil {
		return data.packages, err
	}
	term := strings.ToLower(query)
	matches := make([]Package, 0)
	for i, p := range data.packages {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if strings.Contains(strings.ToLower(p.Name), term) || strings.Contains(strings.ToLower(p.Description), term) {
			matches = append(matches, p)
		}
	}
	return matches, err
}

func (idx *Index) refresh(old snapshot) {
	if len(old.packages) == 0 && idx.path != "" {
		if cached, err := idx.readCache(); err == nil {
			old = cached
		}
	}
	data := old
	var err error
	if time.Since(old.checked) >= indexTTL || old.checked.After(time.Now()) {
		data, err = idx.download(old)
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.next = data.checked.Add(indexTTL)
	if err != nil {
		idx.next = time.Now().Add(5 * time.Minute)
		if len(data.packages) > 0 {
			err = fmt.Errorf("using cached AUR data: %w", err)
		}
	}
	idx.data, idx.err = data, err
	close(idx.loading)
	idx.loading = nil
}

func (idx *Index) readCache() (snapshot, error) {
	file, err := os.Open(idx.path)
	if err != nil {
		return snapshot{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return snapshot{}, err
	}
	reader := bufio.NewReader(file)
	etag, err := reader.ReadSlice('\n')
	if err != nil {
		return snapshot{}, err
	}
	data := snapshot{etag: strings.TrimSpace(string(etag)), checked: info.ModTime()}
	data.packages, err = decodeIndex(reader)
	return data, err
}

func (idx *Index) download(old snapshot) (snapshot, error) {
	ctx, cancel := context.WithTimeout(idx.ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, idx.url, nil)
	if err != nil {
		return old, err
	}
	req.Header.Set("User-Agent", "PAKU/1.3.0")
	if old.etag != "" {
		req.Header.Set("If-None-Match", old.etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return old, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && len(old.packages) > 0 {
		old.checked = time.Now()
		return old, os.Chtimes(idx.path, old.checked, old.checked)
	}
	if resp.StatusCode != http.StatusOK {
		return old, fmt.Errorf("metadata HTTP %d", resp.StatusCode)
	}
	const maxBytes = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return old, err
	}
	if len(raw) > maxBytes {
		return old, fmt.Errorf("AUR archive exceeds %d bytes", maxBytes)
	}
	packages, err := decodeIndex(bytes.NewReader(raw))
	if err != nil {
		return old, err
	}
	data := snapshot{packages: packages, etag: resp.Header.Get("ETag"), checked: time.Now()}
	return data, idx.save(data.etag, raw)
}

func (idx *Index) save(etag string, raw []byte) error {
	if idx.path == "" {
		return fmt.Errorf("no user cache directory")
	}
	dir := filepath.Dir(idx.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "aur-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(etag + "\n"); err == nil {
		_, err = f.Write(raw)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), idx.path)
}

func decodeIndex(reader io.Reader) ([]Package, error) {
	z, err := gzip.NewReader(io.LimitReader(reader, 32<<20))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	input := &io.LimitedReader{R: z, N: 128 << 20}
	dec := json.NewDecoder(input)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, fmt.Errorf("invalid AUR package array")
	}
	packages := make([]Package, 0, 135000)
	for dec.More() {
		var p Package
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		if p.Name == "" || p.Version == "" || strings.ContainsAny(p.Name, " \t\r\n/") || len(packages) >= 300000 {
			return nil, fmt.Errorf("invalid AUR package entry")
		}
		packages = append(packages, p)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF || input.N == 0 || len(packages) == 0 {
		return nil, fmt.Errorf("invalid or incomplete AUR archive")
	}
	return packages, nil
}
