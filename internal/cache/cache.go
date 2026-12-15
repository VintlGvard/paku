package cache

import (
	"container/list"
	"sync"
	"time"
)

type item struct {
	value     any
	expiresAt time.Time
	position  *list.Element
}

type Store struct {
	mu    sync.RWMutex
	items map[string]item
	order list.List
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
	const capacity = 200
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for s.order.Len() > 0 {
		first := s.order.Front()
		oldest := first.Value.(string)
		if now.Before(s.items[oldest].expiresAt) {
			break
		}
		delete(s.items, oldest)
		s.order.Remove(first)
	}
	pos := s.items[key].position
	if pos != nil {
		s.order.MoveToBack(pos)
	} else {
		if len(s.items) == capacity {
			delete(s.items, s.order.Remove(s.order.Front()).(string))
		}
		pos = s.order.PushBack(key)
	}
	s.items[key] = item{
		value:     value,
		expiresAt: now.Add(s.ttl),
		position:  pos,
	}
}

func (s *Store) Clear() {
	s.mu.Lock()
	clear(s.items)
	s.order.Init()
	s.mu.Unlock()
}
