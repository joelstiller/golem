package keybind

import (
	"fmt"
	"strings"
	"sync"
)

// Bind is a single key → action mapping.
type Bind struct {
	Key    string
	Action string
}

// Store holds all keybindings.
type Store struct {
	mu    sync.RWMutex
	binds map[string]string // normalized key → action
}

func New() *Store {
	return &Store{binds: make(map[string]string)}
}

func normalize(key string) string { return strings.ToLower(strings.TrimSpace(key)) }

func (s *Store) Set(key, action string) {
	k := normalize(key)
	s.mu.Lock()
	s.binds[k] = action
	s.mu.Unlock()
}

func (s *Store) Get(key string) (string, bool) {
	s.mu.RLock()
	a, ok := s.binds[normalize(key)]
	s.mu.RUnlock()
	return a, ok
}

func (s *Store) Delete(key string) {
	s.mu.Lock()
	delete(s.binds, normalize(key))
	s.mu.Unlock()
}

func (s *Store) All() []Bind {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Bind, 0, len(s.binds))
	for k, a := range s.binds {
		out = append(out, Bind{Key: k, Action: a})
	}
	return out
}

// knownBaseKeys is the set of valid non-alt key names.
var knownBaseKeys = map[string]bool{
	// numpad digits and operators
	"kp0": true, "kp1": true, "kp2": true, "kp3": true,
	"kp4": true, "kp5": true, "kp6": true, "kp7": true,
	"kp8": true, "kp9": true, "kp.": true, "kp+": true,
	"kp-": true, "kp*": true, "kp/": true, "kpenter": true,
	// function keys
	"f1": true, "f2": true, "f3":  true, "f4":  true,
	"f5": true, "f6": true, "f7":  true, "f8":  true,
	"f9": true, "f10": true, "f11": true, "f12": true,
	// special keys
	"home": true, "end": true, "ins": true, "del": true, "printscreen": true,
}

// ValidKey returns an error if key is not a recognised bind key name.
// Accepted forms: any knownBaseKey, alt+<knownBaseKey>, alt+<letter>, alt+<digit>.
func ValidKey(key string) error {
	k := normalize(key)
	base, hasAlt := k, false
	if strings.HasPrefix(k, "alt+") {
		base, hasAlt = k[4:], true
	}
	// alt+letter or alt+digit are always valid
	if hasAlt && len(base) == 1 {
		c := base[0]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			return nil
		}
	}
	if knownBaseKeys[base] {
		return nil
	}
	return fmt.Errorf("bind: unknown key %q", key)
}
