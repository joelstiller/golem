package highlight

import (
	"fmt"
	"strings"
	"sync"

	"github.com/dlclark/regexp2"
)

type Highlight struct {
	Pattern string
	Color   string
	re      *regexp2.Regexp
}

type Store struct {
	mu         sync.RWMutex
	highlights []*Highlight
}

func New() *Store { return &Store{} }

// ansiNums maps color names to their ANSI numeric parameter (no escape wrapper).
var ansiNums = map[string]string{
	"black":    "30",
	"red":      "31",
	"green":    "32",
	"yellow":   "33",
	"blue":     "34",
	"magenta":  "35",
	"cyan":     "36",
	"white":    "37",
	"bblack":   "90",
	"bred":     "91",
	"bgreen":   "92",
	"byellow":  "93",
	"bblue":    "94",
	"bmagenta": "95",
	"bcyan":    "96",
	"bwhite":   "97",
}

// colorCode parses a color spec of the form "[blink] [colorname]" and returns
// a combined ANSI escape sequence. Examples: "red", "blink", "blink bred".
func colorCode(name string) string {
	parts := strings.Fields(strings.ToLower(name))
	var nums []string
	for _, p := range parts {
		if p == "blink" {
			nums = append(nums, "5")
		} else if n, ok := ansiNums[p]; ok {
			nums = append(nums, n)
		} else {
			return "" // unknown token → treat whole spec as invalid
		}
	}
	if len(nums) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(nums, ";") + "m"
}

func (s *Store) Add(pattern, color string) error {
	re, err := regexp2.Compile(globToRegex(pattern), regexp2.None)
	if err != nil {
		return fmt.Errorf("invalid highlight pattern %q: %w", pattern, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.highlights {
		if h.Pattern == pattern {
			h.Color = color
			h.re = re
			return nil
		}
	}
	s.highlights = append(s.highlights, &Highlight{Pattern: pattern, Color: color, re: re})
	return nil
}

func (s *Store) Delete(pattern string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, h := range s.highlights {
		if h.Pattern == pattern {
			s.highlights = append(s.highlights[:i], s.highlights[i+1:]...)
			return
		}
	}
}

func (s *Store) All() []Highlight {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Highlight, len(s.highlights))
	for i, h := range s.highlights {
		out[i] = *h
	}
	return out
}

// Apply injects ANSI color codes around all pattern matches in line.
// Matching runs on ANSI-stripped text; color codes are injected at the
// corresponding raw byte positions. Each highlight recomputes the
// position map so successive highlights compose correctly.
func (s *Store) Apply(line string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, h := range s.highlights {
		code := colorCode(h.Color)
		if code == "" {
			continue
		}
		line = applyOne(h.re, code, line)
	}
	return line
}

func applyOne(re *regexp2.Regexp, code, line string) string {
	stripped, posMap := stripWithMap(line)

	m, err := re.FindStringMatch(stripped)
	if err != nil || m == nil {
		return line
	}

	type span struct{ start, end int }
	var spans []span
	for m != nil {
		spans = append(spans, span{m.Index, m.Index + m.Length})
		m, _ = re.FindNextMatch(m)
	}

	// process right-to-left so earlier raw positions stay valid after injection
	for i := len(spans) - 1; i >= 0; i-- {
		sp := spans[i]
		rawEnd := endPos(posMap, line, sp.end)
		rawStart := posMap[sp.start]
		line = line[:rawEnd] + "\x1b[0m" + line[rawEnd:]
		line = line[:rawStart] + "\x1b[0m" + code + line[rawStart:]
	}
	return line
}

// stripWithMap returns the ANSI-stripped text and a slice mapping each
// character index in stripped to its byte offset in raw.
func stripWithMap(raw string) (string, []int) {
	var stripped strings.Builder
	var posMap []int
	i := 0
	for i < len(raw) {
		if raw[i] == '\x1b' && i+1 < len(raw) && raw[i+1] == '[' {
			j := i + 2
			for j < len(raw) && !isLetter(raw[j]) {
				j++
			}
			if j < len(raw) {
				j++
			}
			i = j
			continue
		}
		posMap = append(posMap, i)
		stripped.WriteByte(raw[i])
		i++
	}
	return stripped.String(), posMap
}

func isLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// endPos converts a stripped end index to a raw byte offset.
// If pos >= len(posMap) (end of string), returns len(raw).
func endPos(posMap []int, raw string, pos int) int {
	if pos >= len(posMap) {
		return len(raw)
	}
	return posMap[pos]
}

// globToRegex converts a glob pattern to a regexp2 pattern.
// '*' → non-greedy capture; '^'/'$' pass through; metacharacters are escaped.
func globToRegex(glob string) string {
	var sb strings.Builder
	for _, r := range glob {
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
