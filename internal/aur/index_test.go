package aur

import (
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestIndexSharedDownload(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		z := gzip.NewWriter(w)
		_, _ = z.Write([]byte(`[{"Name":"editor-bin","Version":"1"}]`))
		if err := z.Close(); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	idx := NewIndex(t.Context())
	idx.url = server.URL
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := idx.Search(ctx, "ed")
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("download didn't start")
	}
	cancel()
	err := <-result
	close(release)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	rows, err := idx.Search(t.Context(), "editor")
	if err != nil || len(rows) != 1 || calls.Load() != 1 {
		t.Fatalf("shared download: %v %v %d", rows, err, calls.Load())
	}
}

func TestIndexCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("ETag", `"v1"`)
			z := gzip.NewWriter(w)
			_, _ = z.Write([]byte(`[{"Name":"editor-bin","Version":"1","Description":"Code tools"}]`))
			if err := z.Close(); err != nil {
				t.Error(err)
			}
		case 2:
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("missing validator")
			}
			w.WriteHeader(304)
		default:
			_, _ = w.Write([]byte("corrupt"))
		}
	}))
	defer server.Close()
	for i, want := range []int32{1, 1, 2, 3} {
		index := NewIndex(t.Context())
		index.url = server.URL
		if i >= 2 {
			old := time.Now().Add(-24 * time.Hour)
			if err := os.Chtimes(index.path, old, old); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := index.Search(t.Context(), "CODE")
		if (err != nil) != (i == 3) || len(rows) != 1 || rows[0].Name != "editor-bin" || calls.Load() != want {
			t.Fatalf("round %d: %v %v requests=%d", i, rows, err, calls.Load())
		}
		if _, err := index.readCache(); err != nil {
			t.Fatal("damaged cache", err)
		}
	}
}
