package cache

import (
	"fmt"
	"testing"
	"time"
)

func BenchmarkCacheWrite(b *testing.B) {
	c := New(time.Minute)
	keys := make([]string, 180)
	for i := range keys {
		keys[i] = fmt.Sprintf("info:%d", i)
		c.Set(keys[i], i)
	}
	i := 0
	for b.Loop() {
		c.Set(keys[i], true)
		i = (i + 1) % len(keys)
	}
}

func TestCacheCapacity(t *testing.T) {
	c := New(time.Minute)
	for i := range 200 {
		c.Set(fmt.Sprint(i), i)
	}
	c.Set("0", "updated")
	c.Set("new", true)
	if v, ok := c.Get("0"); !ok || v != "updated" || len(c.items) != 200 {
		t.Fatalf("lost fresh entries: %v, size %d", v, len(c.items))
	}
	if _, ok := c.Get("1"); ok {
		t.Fatal("expected oldest entry to be evicted")
	}
}

func TestCache(t *testing.T) {
	t.Run("GetAndSet", func(t *testing.T) {
		c := New(1 * time.Minute)
		c.Set("key1", "val1")

		val, ok := c.Get("key1")
		if !ok || val != "val1" {
			t.Fatalf("expected val1, got %v (ok=%v)", val, ok)
		}

		_, ok = c.Get("missing")
		if ok {
			t.Fatal("expected ok=false for missing key")
		}
	})

	t.Run("Expiration", func(t *testing.T) {
		c := New(40 * time.Millisecond)
		c.Set("expiring", 123)

		val, ok := c.Get("expiring")
		if !ok || val != 123 {
			t.Fatalf("expected 123 before expiry, got %v", val)
		}

		time.Sleep(50 * time.Millisecond)
		_, ok = c.Get("expiring")
		if ok {
			t.Fatal("expected expired key to return ok=false")
		}
	})

	t.Run("Clear", func(t *testing.T) {
		c := New(1 * time.Minute)
		c.Set("k1", "v1")
		c.Set("k2", "v2")
		c.Clear()

		if _, ok := c.Get("k1"); ok {
			t.Fatal("expected k1 to be cleared")
		}
		if _, ok := c.Get("k2"); ok {
			t.Fatal("expected k2 to be cleared")
		}
	})

	t.Run("Pruning", func(t *testing.T) {
		c := New(10 * time.Millisecond)
		for i := 0; i < 110; i++ {
			c.Set(fmt.Sprintf("item-%d", i), i)
		}
		time.Sleep(15 * time.Millisecond)
		c.Set("trigger", "val")

		c.mu.RLock()
		count := len(c.items)
		c.mu.RUnlock()
		if count > 10 {
			t.Fatalf("expected pruned cache, got %d items", count)
		}
	})
}
