package timer

import (
	"sync"
	"time"
)

// ActionFunc is called when a timer fires.
type ActionFunc func(name string)

type entry struct {
	name   string
	ticker *time.Ticker
	stop   chan struct{}
}

// Manager handles named repeating timers and one-shot delays.
type Manager struct {
	mu      sync.Mutex
	timers  map[string]*entry
}

func New() *Manager {
	return &Manager{timers: make(map[string]*entry)}
}

// AddDelay fires fn once after d.
func (m *Manager) AddDelay(d time.Duration, fn ActionFunc) {
	go func() {
		time.Sleep(d)
		fn("delay")
	}()
}

// AddTimer fires fn every interval. Replaces any existing timer with the same name.
func (m *Manager) AddTimer(name string, interval time.Duration, fn ActionFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.timers[name]; ok {
		close(existing.stop)
		existing.ticker.Stop()
	}
	t := &entry{
		name:   name,
		ticker: time.NewTicker(interval),
		stop:   make(chan struct{}),
	}
	m.timers[name] = t
	go func() {
		for {
			select {
			case <-t.ticker.C:
				fn(name)
			case <-t.stop:
				return
			}
		}
	}()
}

// Has reports whether a named repeating timer is running.
func (m *Manager) Has(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.timers[name]
	return ok
}

// RemoveTimer stops and removes a named timer.
func (m *Manager) RemoveTimer(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.timers[name]; ok {
		close(t.stop)
		t.ticker.Stop()
		delete(m.timers, name)
	}
}

// StopAll stops all timers.
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.timers {
		close(t.stop)
		t.ticker.Stop()
	}
	m.timers = make(map[string]*entry)
}
