package ratelimit

import (
	"context"
	"sync"
	"time"
)

// Memory is a process-local counter. It is the limiter when RATE_LIMIT_TABLE is unset.
type Memory struct {
	now    func() time.Time
	mu     sync.Mutex
	counts map[string]int
	expiry map[string]time.Time
}

// NewMemory counts with the wall clock.
func NewMemory() *Memory {
	return NewMemoryAt(time.Now)
}

// NewMemoryAt counts with now. A nil clock uses the wall clock.
func NewMemoryAt(now func() time.Time) *Memory {
	if now == nil {
		now = time.Now
	}
	return &Memory{
		now:    now,
		counts: map[string]int{},
		expiry: map[string]time.Time{},
	}
}

// Allow reports whether callerIP may call route.
func (m *Memory) Allow(_ context.Context, callerIP, route string) (bool, error) {
	now := m.now()
	slots, err := slotsFor(callerIP, route, now)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(now)
	for _, slot := range slots {
		if m.counts[slot.key] >= slot.limit {
			return false, nil
		}
	}
	for _, slot := range slots {
		m.counts[slot.key]++
		m.expiry[slot.key] = time.Unix(slot.expires, 0).UTC()
	}
	return true, nil
}

func (m *Memory) prune(now time.Time) {
	for key, expires := range m.expiry {
		if !expires.After(now) {
			delete(m.counts, key)
			delete(m.expiry, key)
		}
	}
}
