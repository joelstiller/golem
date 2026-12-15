package mapper

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Room is a single location in the MUD world.
type Room struct {
	ID      int            `json:"id"`
	Name    string         `json:"name"`
	ZoneID  int            `json:"zone_id"`
	Exits   map[string]int `json:"exits"` // canonical exit label → dest room ID (0 = unknown)
	Terrain string         `json:"terrain,omitempty"`
}

// MobEntry records a mob's display name and its spawn room, loaded from mapgen output.
type MobEntry struct {
	Name   string `json:"name"`
	RoomID int    `json:"room_id"`
}

type mapFile struct {
	Rooms     map[int]*Room  `json:"rooms"`
	ZoneNames map[int]string `json:"zone_names"` // names the player gave zones
	// ServerZones are the zone names the server reported; a player's own
	// name for a zone wins over these.
	ServerZones map[int]string `json:"server_zone_names,omitempty"`
	// Favorites are the rooms on the player's quick "go to" menu, in the
	// order they were added.
	Favorites []int `json:"favorites,omitempty"`
}

// MaxFavorites is how many rooms the quick "go to" menu holds.
const MaxFavorites = 5

// Mapper tracks the world map as the player explores. Rooms come from the
// server's GMCP Room.Info messages, which carry the room number and where each
// exit leads, so nothing is guessed from the text.
type Mapper struct {
	mu   sync.RWMutex
	data mapFile
	path string

	mobIndex []MobEntry // loaded from <mappath>.mobs.json, never written by the mapper

	currentID int

	// An "enter <thing>" the player just sent, waiting to see where it leads.
	enterCmd  string
	enterFrom int
	enterAt   time.Time
	now       func() time.Time
}

// enterWindow is how long after an "enter" command a room change is still
// taken to be its result.
const enterWindow = 3 * time.Second

// CommandSent is told every line the player sends. Portals and other things
// you "enter" are not among a room's exits in Room.Info, so they are learned
// by watching: the command is remembered, and if the player then lands in a
// room that no ordinary exit leads to, it is recorded as an exit of that name.
//
// "enter portal" is never recorded: that is how spell portals are entered,
// and those vanish and lead somewhere different each time.
func (m *Mapper) CommandSent(cmd string) {
	fields := strings.Fields(strings.ToLower(cmd))
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(fields) < 2 || len(fields[0]) < 3 || !strings.HasPrefix("enter", fields[0]) {
		return
	}
	label := "enter " + strings.Join(fields[1:], " ")
	if label == "enter portal" || m.currentID == 0 {
		m.enterCmd = ""
		return
	}
	m.enterCmd, m.enterFrom, m.enterAt = label, m.currentID, m.now()
}

// linkEntered records a pending "enter" as an exit from the room it was typed
// in to the room the player arrived in. Call with m.mu held, before currentID
// is updated. Reports whether the map changed.
func (m *Mapper) linkEntered(newID int) bool {
	cmd, from := m.enterCmd, m.enterFrom
	m.enterCmd = ""
	if cmd == "" || from != m.currentID || newID == from || m.now().Sub(m.enterAt) > enterWindow {
		return false
	}
	room := m.data.Rooms[from]
	if room == nil {
		return false
	}
	// If an ordinary exit leads there, the player most likely just walked.
	for dir, dest := range room.Exits {
		if dest == newID && dir != cmd {
			return false
		}
	}
	if room.Exits[cmd] == newID {
		return false
	}
	room.Exits[cmd] = newID
	return true
}

// Info is one GMCP Room.Info message.
type Info struct {
	Num int
	// Visible is false when the server sent only the room number because the
	// player cannot see (dark room, blind, asleep). The rest is then empty.
	Visible bool
	Name    string
	Zone    string // the server's name for the zone
	ZoneNum int
	Terrain string
	Exits   map[string]int // n/e/s/w/u/d (or full names) → destination room number
}

// canonicalDir maps the server's exit keys to the labels the map stores.
var canonicalDir = map[string]string{
	"n": "north", "north": "north",
	"s": "south", "south": "south",
	"e": "east", "east": "east",
	"w": "west", "west": "west",
	"u": "up", "up": "up",
	"d": "down", "down": "down",
}

// New loads (or creates) a map stored at path.
func New(path string) *Mapper {
	m := &Mapper{
		path: path,
		now:  time.Now,
		data: mapFile{
			Rooms:       make(map[int]*Room),
			ZoneNames:   make(map[int]string),
			ServerZones: make(map[int]string),
		},
	}
	m.load()
	m.loadMobIndex()
	return m
}

// RoomInfo records the room the player is now in. It reports whether the
// player's position or anything on the map changed.
func (m *Mapper) RoomInfo(info Info) bool {
	if info.Num <= 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	moved := m.currentID != info.Num
	dirty := moved && m.linkEntered(info.Num)
	m.currentID = info.Num
	if !info.Visible {
		// We know where we are but not what it looks like, so the room
		// itself is left alone.
		if dirty {
			m.save()
		}
		return moved
	}

	room := m.data.Rooms[info.Num]
	if room == nil {
		room = &Room{ID: info.Num, Exits: make(map[string]int)}
		m.data.Rooms[info.Num] = room
		dirty = true
	}
	if room.Exits == nil {
		room.Exits = make(map[string]int)
	}
	if info.Name != "" && room.Name != info.Name {
		room.Name, dirty = info.Name, true
	}
	if room.ZoneID != info.ZoneNum {
		room.ZoneID, dirty = info.ZoneNum, true
	}
	if info.Terrain != "" && room.Terrain != info.Terrain {
		room.Terrain, dirty = info.Terrain, true
	}
	if info.Zone != "" && m.data.ServerZones[info.ZoneNum] != info.Zone {
		m.data.ServerZones[info.ZoneNum], dirty = info.Zone, true
	}
	// Exits the server lists are set to where it says they lead. Exits it does
	// not list are kept: a closed secret door drops out of the list without
	// the passage having gone anywhere.
	for key, dest := range info.Exits {
		dir, ok := canonicalDir[strings.ToLower(key)]
		if !ok {
			dir = strings.ToLower(key)
		}
		if dest > 0 && room.Exits[dir] != dest {
			room.Exits[dir], dirty = dest, true
		}
	}

	if dirty {
		m.save()
	}
	return moved || dirty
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
		cp := &Room{ID: r.ID, Name: r.Name, ZoneID: r.ZoneID, Terrain: r.Terrain, Exits: make(map[string]int, len(r.Exits))}
		for k, v := range r.Exits {
			cp.Exits[k] = v
		}
		out[id] = cp
	}
	return out
}

// ZoneNames returns the display name of every named zone: the server's name,
// or the player's own where they set one.
func (m *Mapper) ZoneNames() map[int]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[int]string, len(m.data.ServerZones)+len(m.data.ZoneNames))
	for k, v := range m.data.ServerZones {
		out[k] = v
	}
	for k, v := range m.data.ZoneNames {
		out[k] = v
	}
	return out
}

// Favorites returns the rooms on the quick "go to" menu, oldest first.
func (m *Mapper) Favorites() []int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]int, len(m.data.Favorites))
	copy(out, m.data.Favorites)
	return out
}

// SetFavorite adds a room to the quick "go to" menu or takes it off. Adding
// fails when the room is not on the map or the menu is full.
func (m *Mapper) SetFavorite(roomID int, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := -1
	for i, id := range m.data.Favorites {
		if id == roomID {
			at = i
			break
		}
	}
	switch {
	case on && at >= 0, !on && at < 0:
		return nil
	case !on:
		m.data.Favorites = append(m.data.Favorites[:at], m.data.Favorites[at+1:]...)
	case m.data.Rooms[roomID] == nil:
		return fmt.Errorf("room #%d is not on the map", roomID)
	case len(m.data.Favorites) >= MaxFavorites:
		return fmt.Errorf("you can have at most %d favorites; remove one first", MaxFavorites)
	default:
		m.data.Favorites = append(m.data.Favorites, roomID)
	}
	m.save()
	return nil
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

// SetZoneName gives a zone the player's own name; an empty name goes back to
// the server's.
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

func (m *Mapper) load() {
	data, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err := json.Unmarshal(data, &m.data); err != nil {
		m.data = mapFile{Rooms: make(map[int]*Room), ZoneNames: make(map[int]string), ServerZones: make(map[int]string)}
		return
	}
	if m.data.ServerZones == nil {
		m.data.ServerZones = make(map[int]string)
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
	// Write beside the map and rename over it, so a crash mid-write cannot
	// leave a half-written map behind.
	os.MkdirAll(filepath.Dir(m.path), 0o755) //nolint:errcheck
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, m.path); err != nil {
		os.Remove(tmp) //nolint:errcheck
	}
}
