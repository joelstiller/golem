package trigger

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2"
)

const loopWindow    = time.Second
const loopThreshold = 100 // fires per second before suppression

type Trigger struct {
	Priority    int
	Pattern     string // original glob pattern (for display / delete lookup)
	re          *regexp2.Regexp
	Action      string
	fireCount   int
	windowStart time.Time
}

type Store struct {
	mu       sync.RWMutex
	triggers []*Trigger
}

func New() *Store { return &Store{} }

func (s *Store) compile(pattern, compiled, action string, priority int) error {
	re, err := regexp2.Compile(compiled, regexp2.None)
	if err != nil {
		return fmt.Errorf("invalid trigger pattern %q: %w", pattern, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.triggers {
		if t.Pattern == pattern {
			t.Action = action
			t.Priority = priority
			t.re = re
			sortTriggers(s.triggers)
			return nil
		}
	}
	s.triggers = append(s.triggers, &Trigger{
		Priority: priority,
		Pattern:  pattern,
		re:       re,
		Action:   action,
	})
	sortTriggers(s.triggers)
	return nil
}

// Add registers a glob trigger. '*' matches anything; '^'/'$' anchor to line start/end.
func (s *Store) Add(pattern, action string, priority int) error {
	return s.compile(pattern, globToRegex(pattern), action, priority)
}

// AddRaw registers a trigger using a raw regexp2 pattern instead of glob syntax.
func (s *Store) AddRaw(pattern, action string, priority int) error {
	return s.compile(pattern, pattern, action, priority)
}

func (s *Store) Delete(pattern string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.triggers {
		if t.Pattern == pattern {
			s.triggers = append(s.triggers[:i], s.triggers[i+1:]...)
			return
		}
	}
}

// MatchResult holds the matched action with captures substituted.
type MatchResult struct {
	Action     string
	Pattern    string // original pattern, for diagnostics
	Suppressed bool   // true when the trigger was rate-limited
}

// Match runs all triggers against line and returns the first match.
// Captures replace $1..$N in the action; $0 is the full matched text.
// A trigger that fires more than loopThreshold times within loopWindow is
// suppressed (Suppressed=true) to break accidental infinite loops.
func (s *Store) Match(line string) (MatchResult, bool) {
	stripped := stripANSI(line)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.triggers {
		m, err := t.re.FindStringMatch(stripped)
		if err != nil || m == nil {
			continue
		}
		now := time.Now()
		if now.Sub(t.windowStart) > loopWindow {
			t.windowStart = now
			t.fireCount = 0
		}
		t.fireCount++
		if t.fireCount > loopThreshold {
			return MatchResult{Pattern: t.Pattern, Suppressed: true}, true
		}
		action := t.Action
		action = strings.ReplaceAll(action, "$0", m.String())
		for i, g := range m.Groups() {
			if i == 0 {
				continue
			}
			action = strings.ReplaceAll(action, fmt.Sprintf("$%d", i), g.String())
		}
		return MatchResult{Action: action, Pattern: t.Pattern}, true
	}
	return MatchResult{}, false
}

// All returns a snapshot of all triggers.
func (s *Store) All() []Trigger {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Trigger, len(s.triggers))
	for i, t := range s.triggers {
		out[i] = *t
	}
	return out
}

func sortTriggers(ts []*Trigger) {
	sort.Slice(ts, func(i, j int) bool {
		return ts[i].Priority > ts[j].Priority
	})
}

// globToRegex converts a glob pattern to a regexp2 pattern.
// '*' → non-greedy capture group; '^'/'$' pass through; '\*' → literal '*'; everything else is escaped.
func globToRegex(glob string) string {
	var sb strings.Builder
	runes := []rune(glob)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\\' && i+1 < len(runes) && runes[i+1] == '*' {
			sb.WriteString(`\*`)
			i++
			continue
		}
		switch r {
		case '*':
			sb.WriteString("(.*?)")
		case '^', '$':
			sb.WriteRune(r)
		case '.', '+', '?', '(', ')', '[', ']', '|', '\\', '{', '}':
			sb.WriteByte('\\')
			sb.WriteRune(r)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

var ansiRe = func() *regexp2.Regexp {
	re, _ := regexp2.Compile(`\x1b\[[0-9;]*[a-zA-Z]`, regexp2.None)
	return re
}()

func stripANSI(s string) string {
	result, _ := ansiRe.Replace(s, "", 0, -1)
	return result
}
