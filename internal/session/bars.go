package session

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// BarsPrefix is the sentinel for health-bar updates passed through OutputFunc:
// BARS:<json array of Bar>. An empty array means "show no bars".
const BarsPrefix = "\x00BARS:"

// Health-bar modes.
const (
	BarsOff   = "off"
	BarsMe    = "me"    // the player only
	BarsGroup = "group" // the player and everyone grouped with them
)

// Bar is one health bar shown across the top of the terminal.
type Bar struct {
	Name   string `json:"name"`
	HP     int64  `json:"hp"`
	MaxHP  int64  `json:"maxhp"`
	Self   bool   `json:"self"`
	Leader bool   `json:"leader"`
	Here   bool   `json:"here"` // in the same room as the player
}

// barsState is the health-bar mode and the last update sent to the UI.
type barsState struct {
	mu   sync.Mutex
	mode string // current mode; "" means off
	def  string // mode from the saved settings, restored by Reset
	last string // last JSON sent, so unchanged data is not re-sent
}

// normalizeBars maps user input to a mode, or "" if it is not one.
func normalizeBars(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", BarsOff, "none":
		return BarsOff
	case BarsMe, "self", "on":
		return BarsMe
	case BarsGroup:
		return BarsGroup
	}
	return ""
}

// SetBarsDefault applies the health-bar mode from the saved settings. It is
// also what Reset goes back to.
func (s *Session) SetBarsDefault(mode string) {
	m := normalizeBars(mode)
	if m == "" {
		m = BarsOff
	}
	s.bars.mu.Lock()
	s.bars.def, s.bars.mode = m, m
	s.bars.mu.Unlock()
	s.refreshBars()
}

// SetBars changes the health-bar mode for this session (the `bars` command).
func (s *Session) SetBars(mode string) error {
	m := normalizeBars(mode)
	if m == "" {
		return fmt.Errorf("bars: expected off, me or group, got %q", mode)
	}
	s.bars.mu.Lock()
	s.bars.mode = m
	s.bars.mu.Unlock()
	s.refreshBars()
	return nil
}

// BarsMode returns the current health-bar mode.
func (s *Session) BarsMode() string {
	s.bars.mu.Lock()
	defer s.bars.mu.Unlock()
	if s.bars.mode == "" {
		return BarsOff
	}
	return s.bars.mode
}

// resetBars puts the mode back to the saved setting.
func (s *Session) resetBars() {
	s.bars.mu.Lock()
	s.bars.mode = s.bars.def
	s.bars.mu.Unlock()
	s.refreshBars()
}

// barsPackage reports whether a GMCP package feeds the health bars.
func barsPackage(pkg string) bool {
	switch strings.ToLower(pkg) {
	case "char.vitals", "group.info", "char.name", "char.base", "char.status":
		return true
	}
	return false
}

// refreshBars rebuilds the bars from the latest GMCP data and sends them to
// the UI if they changed.
func (s *Session) refreshBars() {
	mode := s.BarsMode()

	bars := []Bar{}
	if mode != BarsOff {
		g := &s.gmcpScript
		g.mu.Lock()
		bars = buildBars(g, mode == BarsGroup)
		g.mu.Unlock()
	}
	b, err := json.Marshal(bars)
	if err != nil {
		return
	}

	s.bars.mu.Lock()
	changed := s.bars.last != string(b)
	// Nothing has been shown yet, so "no bars" is not news.
	if s.bars.last == "" && len(bars) == 0 {
		changed = false
	}
	if changed {
		s.bars.last = string(b)
	}
	s.bars.mu.Unlock()
	if changed {
		s.output(BarsPrefix + string(b))
	}
}

// clearBarsData forgets the vitals the bars are drawn from, for when GMCP is
// turned off and they would otherwise sit there frozen.
func (s *Session) clearBarsData() {
	g := &s.gmcpScript
	g.mu.Lock()
	for k := range g.data {
		switch strings.ToLower(k) {
		case "char.vitals", "group.info":
			delete(g.data, k)
		}
	}
	g.mu.Unlock()
	s.refreshBars()
}

// buildBars reads Char.Vitals (the player, updated on every change) and,
// when wanted, Group.Info (everyone grouped, updated every few seconds).
// Call with g.mu held.
func buildBars(g *gmcpState, group bool) []Bar {
	bars := []Bar{}

	selfName := ""
	for _, pkg := range []string{"Char.Name", "Char.Base", "Char.Status"} {
		if selfName = g.lookup([]string{pkg, "name"}); selfName != "" {
			break
		}
	}

	var members []any
	leader := ""
	if group {
		leader = g.lookup([]string{"Group.Info", "leader"})
		if payload, ok := g.payload("Group.Info"); ok {
			if v, ok := gmcpWalk(payload, []string{"members"}); ok {
				members, _ = v.([]any)
			}
		}
	}

	hp, okHP := gmcpInt(g, "Char.Vitals", "hp")
	maxhp, okMax := gmcpInt(g, "Char.Vitals", "maxhp")
	haveSelf := okHP && okMax
	// Without a name we cannot tell which group member is the player, so the
	// group list (which includes the player) is shown on its own.
	if haveSelf && !(selfName == "" && len(members) > 0) {
		name := selfName
		if name == "" {
			name = "You"
		}
		bars = append(bars, Bar{
			Name: name, HP: hp, MaxHP: maxhp, Self: true, Here: true,
			Leader: leader != "" && strings.EqualFold(leader, selfName),
		})
	}

	for _, m := range members {
		name := walkString(m, "name")
		if name == "" {
			continue
		}
		if haveSelf && selfName != "" && strings.EqualFold(name, selfName) {
			continue // already shown from Char.Vitals, which is fresher
		}
		mhp, _ := toInt(walkValue(m, "hp"))
		mmax, _ := toInt(walkValue(m, "maxhp"))
		here := true
		if v, ok := walkValue(m, "here").(bool); ok {
			here = v
		}
		bars = append(bars, Bar{
			Name: name, HP: mhp, MaxHP: mmax, Here: here,
			Self:   selfName != "" && strings.EqualFold(name, selfName),
			Leader: leader != "" && strings.EqualFold(leader, name),
		})
	}
	return bars
}

// payload returns the latest payload of a package, ignoring case.
// Call with g.mu held.
func (g *gmcpState) payload(pkg string) (any, bool) {
	if v, ok := g.data[pkg]; ok {
		return v, true
	}
	for k, v := range g.data {
		if strings.EqualFold(k, pkg) {
			return v, true
		}
	}
	return nil, false
}

func gmcpInt(g *gmcpState, pkg, field string) (int64, bool) {
	payload, ok := g.payload(pkg)
	if !ok {
		return 0, false
	}
	return toInt(walkValue(payload, field))
}

func walkValue(v any, key string) any {
	out, ok := gmcpWalk(v, []string{key})
	if !ok {
		return nil
	}
	return out
}

func walkString(v any, key string) string {
	return gmcpRender(walkValue(v, key))
}

// toInt reads a JSON number, or a number sent as a string.
func toInt(v any) (int64, bool) {
	var text string
	switch x := v.(type) {
	case json.Number:
		text = x.String()
	case string:
		text = strings.TrimSpace(x)
	default:
		return 0, false
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return n, true
	}
	if f, err := strconv.ParseFloat(text, 64); err == nil {
		return int64(f), true
	}
	return 0, false
}
