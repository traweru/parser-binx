package store

import (
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

type MemoryStore struct {
	mu       sync.RWMutex
	live     map[string]models.Spread // key: market:symbol
	history  []models.Spread
	calls    []models.Call
	channels map[string]struct{}
	ttl      time.Duration
}

func NewMemoryStore(historyMinutes int) *MemoryStore {
	return &MemoryStore{
		live:     make(map[string]models.Spread),
		history:  make([]models.Spread, 0, 1024),
		calls:    make([]models.Call, 0, 128),
		channels: make(map[string]struct{}),
		ttl:      time.Duration(historyMinutes) * time.Minute,
	}
}

func spreadKey(s models.Spread) string {
	return string(s.Market) + ":" + s.Symbol
}

func (m *MemoryStore) SetLive(spreads []models.Spread) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	next := make(map[string]models.Spread, len(spreads))
	for _, s := range spreads {
		if s.SeenAt.IsZero() {
			s.SeenAt = now
		}
		next[spreadKey(s)] = s
		m.history = append(m.history, s)
	}
	m.live = next
	m.pruneLocked(now)
}

func (m *MemoryStore) pruneLocked(now time.Time) {
	cut := now.Add(-m.ttl)
	kept := m.history[:0]
	for _, s := range m.history {
		if s.SeenAt.After(cut) {
			kept = append(kept, s)
		}
	}
	m.history = kept
}

func (m *MemoryStore) Live() []models.Spread {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]models.Spread, 0, len(m.live))
	for _, s := range m.live {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SpreadPct > out[j].SpreadPct
	})
	return out
}

func (m *MemoryStore) History(minutes int) []models.Spread {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if minutes <= 0 {
		minutes = int(m.ttl / time.Minute)
	}
	cut := time.Now().UTC().Add(-time.Duration(minutes) * time.Minute)
	out := make([]models.Spread, 0, len(m.history))
	for _, s := range m.history {
		if s.SeenAt.After(cut) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SeenAt.After(out[j].SeenAt)
	})
	return out
}

func (m *MemoryStore) AddCall(c models.Call) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append([]models.Call{c}, m.calls...)
	if len(m.calls) > 500 {
		m.calls = m.calls[:500]
	}
}

func (m *MemoryStore) Calls() []models.Call {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]models.Call, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *MemoryStore) HasCall(symbol string) (bool, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cut := time.Now().UTC().Add(-24 * time.Hour)
	for _, c := range m.calls {
		if c.Symbol == symbol && c.CreatedAt.After(cut) {
			return true, string(c.Side)
		}
	}
	return false, ""
}

func (m *MemoryStore) AddChannel(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels[name] = struct{}{}
}

func (m *MemoryStore) RemoveChannel(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.channels, name)
}

func (m *MemoryStore) Channels() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0, len(m.channels))
	for c := range m.channels {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func (m *MemoryStore) IsWatchedChannel(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.channels[name]
	return ok
}

func (m *MemoryStore) SnapshotJSON() ([]byte, error) {
	type snap struct {
		Live    []models.Spread `json:"live"`
		History []models.Spread `json:"history"`
	}
	return json.Marshal(snap{Live: m.Live(), History: m.History(0)})
}
