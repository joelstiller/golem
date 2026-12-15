package variable

import (
	"regexp"
	"sync"
)

var expandRe = regexp.MustCompile(`\$\{(\w+)\}|\$(\w+)`)

type Store struct {
	mu    sync.RWMutex
	vars  map[string]string
	lists map[string][]listItem
}

func New() *Store {
	return &Store{
		vars:  make(map[string]string),
		lists: make(map[string][]listItem),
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

// List priorities run from MinPriority (the default, lowest) to MaxPriority.
// A list is kept sorted with the highest priority first; items of equal
// priority stay in the order they were added.
const (
	MinPriority = 1
	MaxPriority = 99
)

type listItem struct {
	value    string
	priority int
}

func (s *Store) CreateList(name string) {
	s.mu.Lock()
	s.lists[name] = []listItem{}
	s.mu.Unlock()
}

// ListAdd adds value at the default (lowest) priority, i.e. at the end.
func (s *Store) ListAdd(name, value string) {
	s.ListAddPriority(name, value, MinPriority)
}

// ListAddPriority inserts value below every item of the same or higher
// priority and above every item of lower priority. Out-of-range priorities
// are clamped to MinPriority..MaxPriority.
func (s *Store) ListAddPriority(name, value string, priority int) {
	if priority < MinPriority {
		priority = MinPriority
	}
	if priority > MaxPriority {
		priority = MaxPriority
	}
	s.mu.Lock()
	items := s.lists[name]
	at := len(items)
	for i, it := range items {
		if it.priority < priority {
			at = i
			break
		}
	}
	items = append(items, listItem{})
	copy(items[at+1:], items[at:])
	items[at] = listItem{value: value, priority: priority}
	s.lists[name] = items
	s.mu.Unlock()
}

// ListPop removes and returns the top item (highest priority, oldest first).
// ok is false when the list is empty or does not exist.
func (s *Store) ListPop(name string) (value string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.lists[name]
	if len(items) == 0 {
		return "", false
	}
	value = items[0].value
	s.lists[name] = append(items[:0], items[1:]...)
	return value, true
}

func (s *Store) ListClear(name string) {
	s.mu.Lock()
	s.lists[name] = []listItem{}
	s.mu.Unlock()
}

func (s *Store) ListSize(name string) int {
	s.mu.RLock()
	n := len(s.lists[name])
	s.mu.RUnlock()
	return n
}

// ListItems returns a copy of the list's values, top item first.
func (s *Store) ListItems(name string) []string {
	s.mu.RLock()
	src := s.lists[name]
	out := make([]string, len(src))
	for i, it := range src {
		out[i] = it.value
	}
	s.mu.RUnlock()
	return out
}

// ListPriorities returns the priority of each item, in the same order as
// ListItems.
func (s *Store) ListPriorities(name string) []int {
	s.mu.RLock()
	src := s.lists[name]
	out := make([]int, len(src))
	for i, it := range src {
		out[i] = it.priority
	}
	s.mu.RUnlock()
	return out
}

func (s *Store) ListRemove(name, value string) {
	s.mu.Lock()
	items := s.lists[name]
	for i, it := range items {
		if it.value == value {
			s.lists[name] = append(items[:i], items[i+1:]...)
			break
		}
	}
	s.mu.Unlock()
}
