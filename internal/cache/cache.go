package cache

import (
	"sync"
	"time"
)

type item struct {
	value     any
	expiresAt time.Time
}

type Store struct {
	mu    sync.RWMutex
	items map[string]item
	ttl   time.Duration
}

func New(ttl time.Duration) *Store {
	return &Store{
		items: make(map[string]item),
		ttl:   ttl,
	}
}

func (s *Store) Get(key string) (any, bool) {
	s.mu.RLock()
	it, ok := s.items[key]
	s.mu.RUnlock()
	if !ok || time.Now().After(it.expiresAt) {
		return nil, false
	}
	return it.value, true
}

func (s *Store) Set(key string, value any) {
	s.mu.Lock()
	now := time.Now()
	if len(s.items) > 100 {
		for k, it := range s.items {
			if now.After(it.expiresAt) {
				delete(s.items, k)
			}
		}
		if len(s.items) >= 200 {
			for k := range s.items {
				delete(s.items, k)
				if len(s.items) < 150 {
					break
				}
			}
		}
	}
	s.items[key] = item{
		value:     value,
		expiresAt: now.Add(s.ttl),
	}
	s.mu.Unlock()
}

func (s *Store) Clear() {
	s.mu.Lock()
	clear(s.items)
	s.mu.Unlock()
}
