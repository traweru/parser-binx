package config

import "sync"

// Settings holds mutable runtime knobs shared across packages.
type Settings struct {
	mu           sync.RWMutex
	MinSpreadPct float64
}

func NewSettings(minSpread float64) *Settings {
	return &Settings{MinSpreadPct: minSpread}
}

func (s *Settings) GetMinSpread() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.MinSpreadPct
}

func (s *Settings) SetMinSpread(v float64) {
	s.mu.Lock()
	s.MinSpreadPct = v
	s.mu.Unlock()
}
