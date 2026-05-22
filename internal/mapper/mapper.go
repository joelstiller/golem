package mapper

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Room is a single location in the MUD world.
type Room struct {
	ID     int            `json:"id"`
	Name   string         `json:"name"`
	ZoneID int            `json:"zone_id"`
	Exits  map[string]int `json:"exits"` // canonical exit label → dest room ID (0 = unvisited)
}

// MobEntry records a mob's display name and its spawn room, loaded from mapgen output.
type MobEntry struct {
	Name   string `json:"name"`
	RoomID int    `json:"room_id"`
}

type mapFile struct {
	Rooms     map[int]*Room  `json:"rooms"`
	ZoneNames map[int]string `json:"zone_names"`
}

// Mapper tracks the world map as the player explores.
type Mapper struct {
	mu   sync.RWMutex
	data mapFile
	path string

	mobIndex []MobEntry // loaded from <mappath>.mobs.json, never written by the mapper

	// transient parse state
	currentID     int
	cmdQueue      []string // FIFO of pending movement commands awaiting server responses
	pendingName   string   // candidate room name (first bold/plain line after prompt)
	pendingExits  []string // exits from "Exits: ..." line
	pendingZoneID int      // zone ID parsed from prompt
}

var (
	roomIDRe = regexp.MustCompile(`RoomID:(\d+)`)
	zoneIDRe = regexp.MustCompile(`Zone:(\d+)`)
	exitsRe  = regexp.MustCompile(`(?i)^Exits:\s*(.*)`)
	ansiRE   = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
)

// canonicalDir maps player input to the exit label the server uses.
var canonicalDir = map[string]string{
	"n": "north", "north": "north",
	"s": "south", "south": "south",
	"e": "east", "east": "east",
	"w": "west", "west": "west",
	"u": "up", "up": "up",
	"d": "down", "down": "down",
}

// oppositeDir maps a canonical direction to its reverse.
var oppositeDir = map[string]string{
	"north": "south", "south": "north",
	"east": "west", "west": "east",
	"up": "down", "down": "up",
}

// specialExitPrefixes are verb prefixes for non-directional movement.
var specialExitPrefixes = []string{"enter ", "go ", "climb ", "swim ", "crawl ", "jump "}

// noMapCommands are commands that physically move the player but must NOT be
// recorded as persistent map exits. Mage portals are cast-and-gone — their
// destinations change each cast, so storing them pollutes the map with false
// cross-world shortcuts.
var noMapCommands = map[string]bool{
	"enter portal": true,
}

// isDarkName reports whether a room name is a darkness placeholder.
func isDarkName(name string) bool {
	return strings.Contains(strings.ToLower(name), "pitch black")
}

// standaloneMovementVerbs are single-word commands that move the player.
var standaloneMovementVerbs = map[string]bool{
	"leave": true,
	"exit":  true,
	"out":   true,
}

// New loads (or creates) a map stored at path.
func New(path string) *Mapper {
	m := &Mapper{
		path: path,
		data: mapFile{
			Rooms:     make(map[int]*Room),
			ZoneNames: make(map[int]string),
		},
	}
	m.load()
	m.loadMobIndex()
	return m
}

// CommandSent is called whenever the player sends a line to the server.
// Movement commands are queued so that rapid fastwalk sequences are processed
// correctly in order. All other commands queue "" so their prompts are consumed
// without dequeuing a pending movement direction.
func (m *Mapper) CommandSent(cmd string) {
	lower := strings.ToLower(strings.TrimSpace(cmd))

	if canon, ok := canonicalDir[lower]; ok {
		m.mu.Lock()
		m.cmdQueue = append(m.cmdQueue, canon)
		m.mu.Unlock()
		return
	}

	for _, pfx := range specialExitPrefixes {
		if strings.HasPrefix(lower, pfx) {
			// Treat portal casts as non-movement so they don't create map exits.
			if noMapCommands[lower] {
				break
			}
			m.mu.Lock()
			m.cmdQueue = append(m.cmdQueue, lower)
			m.mu.Unlock()
			return
		}
	}

	if standaloneMovementVerbs[lower] {
		m.mu.Lock()
		m.cmdQueue = append(m.cmdQueue, lower)
		m.mu.Unlock()
		return
	}

	// look, loot, where, save, any other command — all generate a prompt.
	// Queue "" so the prompt is consumed without stealing a movement direction.
	m.mu.Lock()
	m.cmdQueue = append(m.cmdQueue, "")
	m.mu.Unlock()
}

// Line is called with each raw (ANSI-intact) line received from the server.
func (m *Mapper) Line(line string) {
	trimmed := strings.TrimSpace(ansiRE.ReplaceAllString(line, ""))

	m.mu.Lock()
	defer m.mu.Unlock()

	if trimmed == "" {
		return
	}

	// Exits line — checked before name capture so "Exits: ..." is never
	// mistaken for a room name.
	if sub := exitsRe.FindStringSubmatch(trimmed); sub != nil {
		m.pendingExits = strings.Fields(sub[1])
		return
	}

	// Prompt: room ID signals end of room block.
	if sub := roomIDRe.FindStringSubmatch(trimmed); sub != nil {
		var id int
		fmt.Sscanf(sub[1], "%d", &id)
		if zsub := zoneIDRe.FindStringSubmatch(trimmed); zsub != nil {
			fmt.Sscanf(zsub[1], "%d", &m.pendingZoneID)
		}
		m.finalise(id)
		return
	}

	// Room name: only accept bold-formatted lines (server sends room names as
	// ESC[1m bold; mob movement messages and other output are plain text).
	if m.pendingName == "" && strings.Contains(line, "\x1b[1m") {
		m.pendingName = trimmed
	}
}

// CurrentID returns the room ID the player is currently in (0 if unknown).
func (m *Mapper) CurrentID() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.currentID
}

// Rooms returns a copy of all known rooms for serialisation to the frontend.
func (m *Mapper) Rooms() map[int]*Room {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[int]*Room, len(m.data.Rooms))
	for id, r := range m.data.Rooms {
		cp := &Room{ID: r.ID, Name: r.Name, ZoneID: r.ZoneID, Exits: make(map[string]int, len(r.Exits))}
		for k, v := range r.Exits {
			cp.Exits[k] = v
		}
		out[id] = cp
	}
	return out
}

// ZoneNames returns a copy of all user-assigned zone names keyed by zone ID.
func (m *Mapper) ZoneNames() map[int]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[int]string, len(m.data.ZoneNames))
	for k, v := range m.data.ZoneNames {
		out[k] = v
	}
	return out
}

// MobIndex returns the mob index loaded from the companion .mobs.json file.
func (m *Mapper) MobIndex() []MobEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]MobEntry, len(m.mobIndex))
	copy(out, m.mobIndex)
	return out
}

// loadMobIndex reads <mappath>.mobs.json if it exists. Never called by save().
func (m *Mapper) loadMobIndex() {
	mobPath := strings.TrimSuffix(m.path, ".json") + ".mobs.json"
	data, err := os.ReadFile(mobPath)
	if err != nil {
		return
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var entries []MobEntry
	if json.Unmarshal(data, &entries) == nil {
		m.mobIndex = entries
	}
}

// SetZoneName assigns a display name to a zone ID, persisting the change.
func (m *Mapper) SetZoneName(zoneID int, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data.ZoneNames == nil {
		m.data.ZoneNames = make(map[int]string)
	}
	if name == "" {
		delete(m.data.ZoneNames, zoneID)
	} else {
		m.data.ZoneNames[zoneID] = name
	}
	m.save()
}

// hasPendingMovement reports whether any real movement direction is still
// waiting in the command queue.
func (m *Mapper) hasPendingMovement() bool {
	for _, c := range m.cmdQueue {
		if c != "" {
			return true
		}
	}
	return false
}

// finalise is called (under lock) when a room ID arrives in the prompt.
func (m *Mapper) finalise(newID int) {
	if newID == 0 {
		return
	}

	prevID := m.currentID

	// Dequeue the command that produced this room response.
	var cmd string
	if len(m.cmdQueue) > 0 {
		cmd, m.cmdQueue = m.cmdQueue[0], m.cmdQueue[1:]
	}

	// Ensure the room exists. Never create a new room entry if no Exits: line
	// was seen — this prevents error messages (movement blocked, etc.) from
	// creating ghost rooms with empty exits.
	room := m.data.Rooms[newID]
	if room == nil {
		if m.pendingExits == nil {
			m.currentID = newID
			m.pendingName = ""
			m.pendingZoneID = 0
			return
		}
		room = &Room{ID: newID, Exits: make(map[string]int)}
		m.data.Rooms[newID] = room
	}

	// Only store the room name when it comes from a valid room description:
	// — we moved to a new room, OR
	// — a non-movement command (look) fired with no movement pending.
	// Skip when movement was blocked (pendingName = error message) or when a
	// loot/where prompt precedes a movement (pendingName = incidental bold line).
	if m.pendingName != "" && (newID != prevID || (cmd == "" && !m.hasPendingMovement())) {
		if room.Name == "" || (isDarkName(room.Name) && !isDarkName(m.pendingName)) {
			room.Name = m.pendingName
		}
	}

	// Zone ID is always authoritative from the server.
	if m.pendingZoneID != 0 {
		room.ZoneID = m.pendingZoneID
	}

	// Merge exits: add newly seen exits without clobbering known destinations.
	for _, dir := range m.pendingExits {
		if _, known := room.Exits[dir]; !known {
			room.Exits[dir] = 0
		}
	}

	// Link previous room → this room if we moved directionally.
	if prevID != 0 && newID != prevID && cmd != "" {
		linkOK := true
		prev := m.data.Rooms[prevID]
		if prev != nil {
			_, dirKnown := prev.Exits[cmd]
			_, isCanonical := oppositeDir[cmd] // canonical dirs have an opposite
			// For canonical directions (n/s/e/w/u/d), only record if prev's
			// Exits line already listed this direction. This prevents a desynced
			// command queue from writing exits the server never said existed.
			// Special exits (leave, enter ship, etc.) are always recorded.
			if dirKnown || !isCanonical || len(prev.Exits) == 0 {
				prev.Exits[cmd] = newID
			} else {
				linkOK = false
			}
		}
		if linkOK {
			if opp, ok := oppositeDir[cmd]; ok {
				if existing := room.Exits[opp]; existing == 0 {
					room.Exits[opp] = prevID
				}
			}
		}
	}

	m.currentID = newID
	m.pendingName = ""
	m.pendingExits = nil
	m.pendingZoneID = 0

	// Blocked movement — discard remaining queued commands.
	if newID == prevID && cmd != "" {
		m.cmdQueue = m.cmdQueue[:0]
	}

	m.save()
}

func (m *Mapper) load() {
	data, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err := json.Unmarshal(data, &m.data); err != nil {
		m.data = mapFile{Rooms: make(map[int]*Room)}
		return
	}
	if m.data.Rooms == nil {
		m.data.Rooms = make(map[int]*Room)
	}
	if m.data.ZoneNames == nil {
		m.data.ZoneNames = make(map[int]string)
	}
}

func (m *Mapper) save() {
	data, err := json.MarshalIndent(m.data, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(m.path, data, 0o644) //nolint:errcheck
}
