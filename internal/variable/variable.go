package variable

import (
	"regexp"
	"sync"
)

var expandRe = regexp.MustCompile(`\$\{(\w+)\}|\$(\w+)`)

type Store struct {
	mu    sync.RWMutex
	vars  map[string]string
	lists map[string][]string
}

func New() *Store {
	return &Store{
		vars:  make(map[string]string),
		lists: make(map[string][]string),
	}
}

func (s *Store) Set(name, value string) {
	s.mu.Lock()
	s.vars[name] = value
	s.mu.Unlock()
}

func (s *Store) Get(name string) (string, bool) {
	s.mu.RLock()
	v, ok := s.vars[name]
	s.mu.RUnlock()
	return v, ok
}

func (s *Store) Delete(name string) {
	s.mu.Lock()
	delete(s.vars, name)
	s.mu.Unlock()
}

// Expand replaces $var and ${var} in s with stored values.
func (s *Store) Expand(str string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return expandRe.ReplaceAllStringFunc(str, func(m string) string {
		sub := expandRe.FindStringSubmatch(m)
		name := sub[1]
		if name == "" {
			name = sub[2]
		}
		if v, ok := s.vars[name]; ok {
			return v
		}
		return m
	})
}

// All returns a snapshot of all scalar variables.
func (s *Store) All() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.vars))
	for k, v := range s.vars {
		out[k] = v
	}
	return out
}

// ── List operations ───────────────────────────────────────────────────────

func (s *Store) CreateList(name string) {
	s.mu.Lock()
	s.lists[name] = []string{}
	s.mu.Unlock()
}

func (s *Store) ListAdd(name, value string) {
	s.mu.Lock()
	s.lists[name] = append(s.lists[name], value)
	s.mu.Unlock()
}

func (s *Store) ListClear(name string) {
	s.mu.Lock()
	s.lists[name] = []string{}
	s.mu.Unlock()
}

func (s *Store) ListSize(name string) int {
	s.mu.RLock()
	n := len(s.lists[name])
	s.mu.RUnlock()
	return n
}

func (s *Store) ListItems(name string) []string {
	s.mu.RLock()
	src := s.lists[name]
	out := make([]string, len(src))
	copy(out, src)
	s.mu.RUnlock()
	return out
}

func (s *Store) ListRemove(name, value string) {
	s.mu.Lock()
	items := s.lists[name]
	for i, v := range items {
		if v == value {
			s.lists[name] = append(items[:i], items[i+1:]...)
			break
		}
	}
	s.mu.Unlock()
}
