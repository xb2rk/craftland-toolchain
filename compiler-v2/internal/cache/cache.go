package cache

import "sync"

// Key is a content-addressed cache identity.
//
// We build keys from content hash + model/schema version + options so a cache
// hit is only possible when the meaning of the output would be identical.
type Key string

// Memory is a small in-memory content-addressed cache.
//
// Why in-memory for M3: it proves the keying/invalidation and determinism
// contract without adding disk format complexity. The shape can grow a disk
// backend later; correctness comes from key construction.
type Memory struct {
	mu    sync.RWMutex
	items map[Key]any
}

func NewMemory() *Memory {
	return &Memory{items: map[Key]any{}}
}

func (m *Memory) Get(key Key) (any, bool) {
	m.mu.RLock()
	v, ok := m.items[key]
	m.mu.RUnlock()
	return v, ok
}

func (m *Memory) Put(key Key, v any) {
	m.mu.Lock()
	m.items[key] = v
	m.mu.Unlock()
}

func (m *Memory) Stats() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.items)
}
