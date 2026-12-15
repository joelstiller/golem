package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golem/internal/mapper"
)

// gmcpHandler is a script action run whenever a matching GMCP message arrives.
type gmcpHandler struct {
	pkg    string // "Room.Info", a prefix such as "Char", or "*" for everything
	action string
}

// gmcpState holds what scripts can see of GMCP: the latest payload of every
// package received on this connection, and the handlers scripts registered.
type gmcpState struct {
	mu       sync.Mutex
	data     map[string]any // latest decoded payload, keyed by package name
	handlers []gmcpHandler
	cur      any  // payload of the message a handler is running for
	inMsg    bool // a handler is running, so cur is meaningful
}

// gmcpRefRE matches $gmcp.a.b.c and ${gmcp.a.b.c}.
var gmcpRefRE = regexp.MustCompile(`\$\{gmcp((?:\.\w+)+)\}|\$gmcp((?:\.\w+)+)`)

// matches reports whether a handler registered for want fires for package pkg:
// "*" matches everything, otherwise the name itself or any package below it
// ("Char" matches "Char.Vitals"). Case is ignored.
func gmcpMatches(want, pkg string) bool {
	if want == "*" || strings.EqualFold(want, pkg) {
		return true
	}
	return len(pkg) > len(want) && pkg[len(want)] == '.' && strings.EqualFold(pkg[:len(want)], want)
}

// decodeGMCP turns a payload into Go values. Numbers keep their exact text.
// A payload that is not valid JSON is kept as a plain string.
func decodeGMCP(payload []byte) any {
	if len(bytes.TrimSpace(payload)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return string(payload)
	}
	return v
}

// handleGMCP records an incoming message, prints it when `gmcp show` is on,
// and runs every script handler registered for it.
func (s *Session) handleGMCP(pkg string, payload []byte) {
	v := decodeGMCP(payload)

	g := &s.gmcpScript
	g.mu.Lock()
	if g.data == nil {
		g.data = make(map[string]any)
	}
	g.data[pkg] = v
	var actions []string
	for _, h := range g.handlers {
		if gmcpMatches(h.pkg, pkg) {
			actions = append(actions, h.action)
		}
	}
	g.mu.Unlock()

	if barsPackage(pkg) {
		s.refreshBars()
	}
	if s.mapper != nil && strings.EqualFold(pkg, "Room.Info") {
		if info, ok := roomInfo(v); ok && s.mapper.RoomInfo(info) {
			s.output(MapUpdate)
		}
	}
	if s.gmcpShow.Load() {
		if len(payload) > 0 {
			s.output(fmt.Sprintf("[GMCP] %s %s", pkg, payload))
		} else {
			s.output(fmt.Sprintf("[GMCP] %s", pkg))
		}
	}
	if len(actions) == 0 {
		return
	}

	g.mu.Lock()
	g.cur, g.inMsg = v, true
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.cur, g.inMsg = nil, false
		g.mu.Unlock()
	}()
	s.variables.Set("gmcp_package", pkg)
	for _, action := range actions {
		if err := s.eval.RunAction(action, s); err != nil {
			s.output(fmt.Sprintf("[gmcp error] %s: %s", pkg, err))
		}
	}
}

// roomInfo reads a decoded Room.Info payload. A room the player cannot see
// arrives as just {"num":N}.
func roomInfo(v any) (mapper.Info, bool) {
	num, ok := toInt(walkValue(v, "num"))
	if !ok || num <= 0 {
		return mapper.Info{}, false
	}
	info := mapper.Info{Num: int(num)}
	exits, hasExits := walkValue(v, "exits").(map[string]any)
	zone, hasZone := toInt(walkValue(v, "zonenum"))
	if !hasExits || !hasZone {
		return info, true
	}
	info.Visible = true
	info.ZoneNum = int(zone)
	info.Name = walkString(v, "name")
	info.Zone = walkString(v, "zone")
	info.Terrain = walkString(v, "terrain")
	info.Exits = make(map[string]int, len(exits))
	for dir, dest := range exits {
		if n, ok := toInt(dest); ok {
			info.Exits[dir] = int(n)
		}
	}
	return info, true
}

// expandGMCP replaces $gmcp.… references with GMCP data. A reference that
// points at nothing becomes empty text.
func (s *Session) expandGMCP(str string) string {
	if !strings.Contains(str, "gmcp.") {
		return str
	}
	g := &s.gmcpScript
	g.mu.Lock()
	defer g.mu.Unlock()
	return gmcpRefRE.ReplaceAllStringFunc(str, func(m string) string {
		sub := gmcpRefRE.FindStringSubmatch(m)
		path := sub[1]
		if path == "" {
			path = sub[2]
		}
		return g.lookup(strings.Split(path[1:], "."))
	})
}

// lookup resolves a dotted path. Inside a handler it is tried first against
// the message being handled ($gmcp.text). Otherwise the front of the path names
// a package and the rest walks into its latest payload
// ($gmcp.Char.Vitals.hp). Call with g.mu held.
func (g *gmcpState) lookup(path []string) string {
	if g.inMsg {
		if v, ok := gmcpWalk(g.cur, path); ok {
			return gmcpRender(v)
		}
	}
	// Longest package name first, so "Char.Status" wins over "Char".
	for n := len(path); n >= 1; n-- {
		name := strings.Join(path[:n], ".")
		payload, ok := g.data[name]
		if !ok {
			for k, v := range g.data {
				if strings.EqualFold(k, name) {
					payload, ok = v, true
					break
				}
			}
		}
		if !ok {
			continue
		}
		if v, found := gmcpWalk(payload, path[n:]); found {
			return gmcpRender(v)
		}
		return ""
	}
	return ""
}

// gmcpWalk follows keys into decoded JSON. Objects are indexed by field name
// (exact, then ignoring case); arrays by position starting at 1, and "count"
// gives an array's length.
func gmcpWalk(v any, keys []string) (any, bool) {
	for _, key := range keys {
		switch node := v.(type) {
		case map[string]any:
			next, ok := node[key]
			if !ok {
				for k, val := range node {
					if strings.EqualFold(k, key) {
						next, ok = val, true
						break
					}
				}
			}
			if !ok {
				return nil, false
			}
			v = next
		case []any:
			if strings.EqualFold(key, "count") {
				v = json.Number(strconv.Itoa(len(node)))
				continue
			}
			i, err := strconv.Atoi(key)
			if err != nil || i < 1 || i > len(node) {
				return nil, false
			}
			v = node[i-1]
		default:
			return nil, false
		}
	}
	return v, true
}

// gmcpRender turns a decoded value into script text: strings and numbers as
// they are, true/false for booleans, and JSON for objects and arrays.
func gmcpRender(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// AddGMCPHandler registers (or replaces) the action run for a GMCP package.
func (s *Session) AddGMCPHandler(pkg, action string) {
	g := &s.gmcpScript
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, h := range g.handlers {
		if strings.EqualFold(h.pkg, pkg) {
			g.handlers[i] = gmcpHandler{pkg, action}
			return
		}
	}
	g.handlers = append(g.handlers, gmcpHandler{pkg, action})
}

// RemoveGMCPHandler removes the handler registered for exactly this package.
func (s *Session) RemoveGMCPHandler(pkg string) {
	g := &s.gmcpScript
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, h := range g.handlers {
		if strings.EqualFold(h.pkg, pkg) {
			g.handlers = append(g.handlers[:i], g.handlers[i+1:]...)
			return
		}
	}
}

// gmcpHandlerFor returns the action registered for exactly this package.
func (s *Session) gmcpHandlerFor(pkg string) (gmcpHandler, bool) {
	g := &s.gmcpScript
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, h := range g.handlers {
		if strings.EqualFold(h.pkg, pkg) {
			return h, true
		}
	}
	return gmcpHandler{}, false
}

// clearGMCPHandlers drops every handler; received data is kept, since it
// describes the live connection rather than the loaded scripts.
func (s *Session) clearGMCPHandlers() {
	g := &s.gmcpScript
	g.mu.Lock()
	g.handlers = nil
	g.mu.Unlock()
}

// ListGMCPHandlers describes the registered handlers and which packages the
// server has sent so far, for `show gmcp`.
func (s *Session) ListGMCPHandlers() string {
	g := &s.gmcpScript
	g.mu.Lock()
	defer g.mu.Unlock()
	var sb strings.Builder
	if len(g.handlers) == 0 {
		sb.WriteString("[gmcp] no handlers defined\n")
	} else {
		sb.WriteString("[gmcp]\n")
		for _, h := range g.handlers {
			fmt.Fprintf(&sb, "  %s → {%s}\n", h.pkg, h.action)
		}
	}
	if len(g.data) > 0 {
		names := make([]string, 0, len(g.data))
		for k := range g.data {
			names = append(names, k)
		}
		sort.Strings(names)
		sb.WriteString("  received so far: " + strings.Join(names, ", "))
	} else {
		sb.WriteString("  nothing received from the server yet")
	}
	return sb.String()
}
