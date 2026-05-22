package alias

import (
	"fmt"
	"strings"
	"sync"
)

type Alias struct {
	Pattern string // command name (first word to match)
	Body    string // script body; $1..$9 are positional args, $0 is all args
}

type Store struct {
	mu      sync.RWMutex
	aliases []Alias
}

func New() *Store { return &Store{} }

func (s *Store) Set(pattern, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.aliases {
		if strings.EqualFold(a.Pattern, pattern) {
			s.aliases[i].Body = body
			return
		}
	}
	s.aliases = append(s.aliases, Alias{Pattern: pattern, Body: body})
}

func (s *Store) Delete(pattern string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.aliases {
		if strings.EqualFold(a.Pattern, pattern) {
			s.aliases = append(s.aliases[:i], s.aliases[i+1:]...)
			return
		}
	}
}

// Expand checks input against all aliases.
// An alias matches when the first word of input equals the alias pattern (case-insensitive).
// Remaining words become $1..$9; $0 is all remaining words joined.
func (s *Store) Expand(input string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.aliases {
		if result, ok := matchAlias(a, input); ok {
			return result, true
		}
	}
	return input, false
}

// All returns a snapshot of all aliases.
func (s *Store) All() []Alias {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Alias, len(s.aliases))
	copy(out, s.aliases)
	return out
}

func matchAlias(a Alias, input string) (string, bool) {
	parts := strings.Fields(input)
	if len(parts) == 0 {
		return "", false
	}
	if !strings.EqualFold(parts[0], a.Pattern) {
		return "", false
	}
	args := parts[1:]
	result := a.Body
	// $0 = all args joined
	result = strings.ReplaceAll(result, "$0", strings.Join(args, " "))
	// $1..$9 = individual args
	hasPlaceholder := strings.Contains(a.Body, "$0")
	for i := 1; i <= 9; i++ {
		placeholder := fmt.Sprintf("$%d", i)
		if strings.Contains(a.Body, placeholder) {
			hasPlaceholder = true
		}
		var val string
		if i <= len(args) {
			val = args[i-1]
		}
		result = strings.ReplaceAll(result, placeholder, val)
	}
	// If the body uses no arg placeholders, append any extra args (TinTin++-style).
	if !hasPlaceholder && len(args) > 0 {
		result += " " + strings.Join(args, " ")
	}
	return result, true
}
