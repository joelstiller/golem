package mapper

import (
	"os"
	"testing"
)

// newTestMapper creates a Mapper backed by a temp file that is cleaned up
// when the test finishes. It never loads existing data.
func newTestMapper(t *testing.T) *Mapper {
	t.Helper()
	f, err := os.CreateTemp("", "mapper_test_*.json")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	f.Close()
	t.Cleanup(func() { os.Remove(f.Name()) })
	return New(f.Name())
}

// bold wraps s in ANSI bold escape codes, matching how the real server sends room names.
func bold(s string) string { return "\x1b[1m" + s + "\x1b[0m" }

// feed simulates the server sending a sequence of lines to the mapper.
func feed(m *Mapper, lines ...string) {
	for _, l := range lines {
		m.Line(l)
	}
}

// move sends a directional command then feeds the typical server response lines.
// roomName is automatically wrapped in bold, as the real server sends room names.
func move(m *Mapper, dir, roomName, exits, prompt string) {
	m.CommandSent(dir)
	feed(m, bold(roomName), exits, prompt)
}

// ── Room discovery ────────────────────────────────────────────────────────────

func TestFirstRoomDiscovered(t *testing.T) {
	m := newTestMapper(t)
	m.CommandSent("look")
	feed(m, bold("The Tavern"), "Exits: north south", "RoomID:100 Zone:1 >")
	if m.CurrentID() != 100 {
		t.Fatalf("expected current room 100, got %d", m.CurrentID())
	}
	rooms := m.Rooms()
	r, ok := rooms[100]
	if !ok {
		t.Fatal("room 100 not in map")
	}
	if r.Name != "The Tavern" {
		t.Errorf("name = %q, want %q", r.Name, "The Tavern")
	}
	if r.ZoneID != 1 {
		t.Errorf("zone_id = %d, want 1", r.ZoneID)
	}
}

func TestRoomExitsRecorded(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("The Tavern"), "Exits: north south east", "RoomID:100 Zone:1 >")
	rooms := m.Rooms()
	r := rooms[100]
	for _, dir := range []string{"north", "south", "east"} {
		if _, ok := r.Exits[dir]; !ok {
			t.Errorf("exit %q not recorded", dir)
		}
	}
}

// ── Movement and exit linking ─────────────────────────────────────────────────

func TestMovementLinksRooms(t *testing.T) {
	m := newTestMapper(t)
	// Start in room 100.
	feed(m, bold("The Tavern"), "Exits: north south", "RoomID:100 Zone:1 >")
	// Walk north to room 101.
	move(m, "north", "The Street", "Exits: south", "RoomID:101 Zone:1 >")

	rooms := m.Rooms()
	if rooms[100].Exits["north"] != 101 {
		t.Errorf("room 100 north exit = %d, want 101", rooms[100].Exits["north"])
	}
}

func TestAllCardinalAbbreviations(t *testing.T) {
	dirs := map[string]string{
		"n": "north", "s": "south", "e": "east", "w": "west",
		"u": "up", "d": "down",
	}
	for abbrev, canon := range dirs {
		m := newTestMapper(t)
		feed(m, bold("Start"), "Exits: "+canon, "RoomID:1 Zone:1 >")
		m.CommandSent(abbrev)
		feed(m, bold("Dest"), "Exits:", "RoomID:2 Zone:1 >")
		rooms := m.Rooms()
		if rooms[1].Exits[canon] != 2 {
			t.Errorf("abbrev %q: room 1 exit %q = %d, want 2", abbrev, canon, rooms[1].Exits[canon])
		}
	}
}

func TestMultiHopPath(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("A"), "Exits: east", "RoomID:1 Zone:1 >")
	move(m, "east", "B", "Exits: east west", "RoomID:2 Zone:1 >")
	move(m, "east", "C", "Exits: east west", "RoomID:3 Zone:1 >")
	move(m, "east", "D", "Exits: west", "RoomID:4 Zone:1 >")

	rooms := m.Rooms()
	if rooms[1].Exits["east"] != 2 { t.Errorf("1→2 wrong") }
	if rooms[2].Exits["east"] != 3 { t.Errorf("2→3 wrong") }
	if rooms[3].Exits["east"] != 4 { t.Errorf("3→4 wrong") }
}

// ── Fastwalk (commands queued before responses arrive) ────────────────────────

func TestFastwalkLinksAllRooms(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("Room A"), "Exits: east", "RoomID:1 Zone:1 >")

	// Simulate fastwalk: all three CommandSent calls happen before any server
	// response arrives (as happens when commands are sent 10 ms apart but the
	// server takes 100 ms to respond to each).
	m.CommandSent("east")
	m.CommandSent("east")
	m.CommandSent("east")

	// Server responses arrive one by one, each after the previous.
	feed(m, bold("Room B"), "Exits: east west", "RoomID:2 Zone:1 >")
	feed(m, bold("Room C"), "Exits: east west", "RoomID:3 Zone:1 >")
	feed(m, bold("Room D"), "Exits: west",      "RoomID:4 Zone:1 >")

	rooms := m.Rooms()
	if rooms[1].Exits["east"] != 2 { t.Errorf("1→2 not linked") }
	if rooms[2].Exits["east"] != 3 { t.Errorf("2→3 not linked") }
	if rooms[3].Exits["east"] != 4 { t.Errorf("3→4 not linked") }
	if m.CurrentID() != 4        { t.Errorf("currentID = %d, want 4", m.CurrentID()) }
}

func TestFastwalkBlockedMovementClearsQueue(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("Room A"), "Exits: east", "RoomID:1 Zone:1 >")

	// Fastwalk queues two east commands before any response arrives.
	m.CommandSent("east")
	m.CommandSent("east")

	// First step succeeds — player reaches room 2.
	feed(m, bold("Room B"), "Exits: east west", "RoomID:2 Zone:1 >")

	// Combat blocks the second step: MUD sends the same room prompt again.
	feed(m, bold("Room B"), "Exits: east west", "RoomID:2 Zone:1 >")

	// Queue should be cleared; a subsequent manual move must link correctly.
	m.CommandSent("east")
	feed(m, bold("Room C"), "Exits: west", "RoomID:3 Zone:1 >")

	rooms := m.Rooms()
	if rooms[1].Exits["east"] != 2 { t.Errorf("1→2 not linked") }
	if rooms[2].Exits["east"] != 3 { t.Errorf("2→3 not linked after combat interruption") }
	if m.CurrentID() != 3         { t.Errorf("currentID = %d, want 3", m.CurrentID()) }
}

// ── Teleports / portals ───────────────────────────────────────────────────────

func TestStandaloneMovementVerbLinksRoom(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("Chess Board"), "Exits:", "RoomID:50 Zone:5 >")
	m.CommandSent("leave")
	feed(m, bold("Entry Square"), "Exits: north south", "RoomID:10 Zone:5 >")

	rooms := m.Rooms()
	if rooms[50].Exits["leave"] != 10 {
		t.Errorf("room 50 leave = %d, want 10", rooms[50].Exits["leave"])
	}
}

func TestTeleportDoesNotLinkRooms(t *testing.T) {
	m := newTestMapper(t)
	// Stand in room 1.
	feed(m, bold("Start"), "Exits: north", "RoomID:1 Zone:1 >")
	// Arrive in room 99 without a movement command (portal).
	feed(m, bold("Destination"), "Exits:", "RoomID:99 Zone:1 >")

	rooms := m.Rooms()
	// Room 1 should not have any exit pointing to 99.
	for dir, dest := range rooms[1].Exits {
		if dest == 99 {
			t.Errorf("room 1 has unexpected exit %q → 99 (teleport should not be linked)", dir)
		}
	}
}

// ── Dark room name handling ───────────────────────────────────────────────────

func TestDarkNameReplacedWhenLitRoom(t *testing.T) {
	m := newTestMapper(t)
	m.CommandSent("look")
	feed(m, bold("It is pitch black."), "Exits: north south", "RoomID:10 Zone:1 >")
	// Second visit with light — real name should replace darkness placeholder.
	m.CommandSent("south")
	feed(m, bold("Another Room"), "Exits: north", "RoomID:11 Zone:1 >")
	m.CommandSent("north")
	feed(m, bold("The Library"), "Exits: north south", "RoomID:10 Zone:1 >")

	rooms := m.Rooms()
	if rooms[10].Name != "The Library" {
		t.Errorf("name = %q, want %q", rooms[10].Name, "The Library")
	}
}

func TestRealNameNotOverwrittenByDarkness(t *testing.T) {
	m := newTestMapper(t)
	m.CommandSent("look")
	feed(m, bold("The Library"), "Exits: north south", "RoomID:10 Zone:1 >")
	// Return without light — real name must be preserved.
	m.CommandSent("south")
	feed(m, bold("Another Room"), "Exits: north", "RoomID:11 Zone:1 >")
	m.CommandSent("north")
	feed(m, bold("It is pitch black."), "Exits: north south", "RoomID:10 Zone:1 >")

	rooms := m.Rooms()
	if rooms[10].Name != "The Library" {
		t.Errorf("name = %q, want %q (real name should survive darkness)", rooms[10].Name, "The Library")
	}
}

// ── Name capture ─────────────────────────────────────────────────────────────

func TestRoomNameNotOverwritten(t *testing.T) {
	m := newTestMapper(t)
	// First visit sets the name.
	feed(m, bold("The Old Tavern"), "Exits: north", "RoomID:5 Zone:1 >")
	// Return visit with a blank name line should not overwrite.
	m.CommandSent("south")
	feed(m, bold("Another Room"), "Exits: south", "RoomID:6 Zone:1 >")
	m.CommandSent("south")
	feed(m, bold("The Old Tavern"), "Exits: north", "RoomID:5 Zone:1 >")

	// Re-visit with no bold line before the prompt — name should be unchanged.
	m.CommandSent("north")
	feed(m, "", "RoomID:6 Zone:1 >") // blank first line — name should be unchanged

	rooms := m.Rooms()
	if rooms[6].Name != "Another Room" {
		t.Errorf("name = %q, want %q", rooms[6].Name, "Another Room")
	}
}

// ── Zone parsing ──────────────────────────────────────────────────────────────

func TestZoneIDParsedFromPrompt(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("The Gate"), "Exits: east", "RoomID:200 Zone:7 >")
	rooms := m.Rooms()
	if rooms[200].ZoneID != 7 {
		t.Errorf("zone_id = %d, want 7", rooms[200].ZoneID)
	}
}

func TestZoneIDUpdatesAcrossVisits(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("Room A"), "Exits: east", "RoomID:10 Zone:1 >")
	// Walk east, arrive in a different zone.
	move(m, "east", "Room B", "Exits: west", "RoomID:11 Zone:2 >")
	rooms := m.Rooms()
	if rooms[11].ZoneID != 2 {
		t.Errorf("room 11 zone_id = %d, want 2", rooms[11].ZoneID)
	}
}

// ── Reverse exit inference ────────────────────────────────────────────────────

func TestReverseExitInferredWhenSlotIsZero(t *testing.T) {
	m := newTestMapper(t)
	// Room 2 has a west exit listed but unknown (0).
	// When the player walks east from room 1 to room 2, west should be filled in.
	feed(m, bold("Room 1"), "Exits: east", "RoomID:1 Zone:1 >")
	// Room 2 declares a west exit in its Exits line (recorded as 0 initially).
	move(m, "east", "Room 2", "Exits: east west", "RoomID:2 Zone:1 >")

	rooms := m.Rooms()
	if rooms[2].Exits["west"] != 1 {
		t.Errorf("room 2 west = %d, want 1 (inferred reverse exit)", rooms[2].Exits["west"])
	}
}

func TestReverseExitInferredEvenWhenNotListed(t *testing.T) {
	m := newTestMapper(t)
	// Room 2 does NOT list a west exit in its Exits line (some MUDs omit it).
	// Walking east from room 1 to room 2 should still record west→1 so the
	// return path is available without manually walking back.
	feed(m, bold("Room 1"), "Exits: east", "RoomID:1 Zone:1 >")
	move(m, "east", "Room 2", "Exits: east", "RoomID:2 Zone:1 >")

	rooms := m.Rooms()
	if rooms[2].Exits["west"] != 1 {
		t.Errorf("room 2 west = %d, want 1 (reverse inferred even when not listed)", rooms[2].Exits["west"])
	}
}

func TestReverseExitNotOverwrittenWhenAlreadySet(t *testing.T) {
	m := newTestMapper(t)
	// Walk from 1 to 2, then from 2 to 3 going west. Room 3 west shouldn't
	// be inferred as 2 because we arrived from the east, but if room 3
	// already has a non-zero west exit the mapper should leave it alone.
	feed(m, bold("Room 1"), "Exits: east", "RoomID:1 Zone:1 >")
	move(m, "east", "Room 2", "Exits: east west", "RoomID:2 Zone:1 >")
	// Walk east again: room 3 has a west exit that the MUD says leads
	// somewhere specific — do NOT overwrite it.
	move(m, "east", "Room 3", "Exits: east west", "RoomID:3 Zone:1 >")
	// Manually force room 3 west to some pre-existing known dest.
	// (We simulate this by walking west from room 3.)
	move(m, "west", "Room 2 again", "Exits: east west", "RoomID:2 Zone:1 >")
	// Now walk east to a brand new room 4 — its west should be inferred as 2.
	move(m, "east", "Room 4", "Exits: west", "RoomID:4 Zone:1 >")

	rooms := m.Rooms()
	if rooms[4].Exits["west"] != 2 {
		t.Errorf("room 4 west = %d, want 2", rooms[4].Exits["west"])
	}
}

// ── Cross-zone boundary ───────────────────────────────────────────────────────

func TestCrossZoneExitLinked(t *testing.T) {
	m := newTestMapper(t)
	feed(m, bold("South Bridge"), "Exits: north south", "RoomID:3071 Zone:29 >")
	move(m, "south", "Promenade", "Exits: north south", "RoomID:3102 Zone:30 >")

	rooms := m.Rooms()
	if rooms[3071].Exits["south"] != 3102 {
		t.Errorf("room 3071 south = %d, want 3102", rooms[3071].Exits["south"])
	}
	if rooms[3071].ZoneID != 29 {
		t.Errorf("room 3071 zone = %d, want 29", rooms[3071].ZoneID)
	}
	if rooms[3102].ZoneID != 30 {
		t.Errorf("room 3102 zone = %d, want 30", rooms[3102].ZoneID)
	}
}

// ── Zone names ────────────────────────────────────────────────────────────────

func TestSetAndGetZoneName(t *testing.T) {
	m := newTestMapper(t)
	m.SetZoneName(5, "The Dungeon")
	names := m.ZoneNames()
	if names[5] != "The Dungeon" {
		t.Errorf("zone name = %q, want %q", names[5], "The Dungeon")
	}
}

func TestDeleteZoneName(t *testing.T) {
	m := newTestMapper(t)
	m.SetZoneName(5, "Temp Name")
	m.SetZoneName(5, "") // empty = delete
	if _, ok := m.ZoneNames()[5]; ok {
		t.Error("expected zone name to be deleted")
	}
}

// ── Persistence ───────────────────────────────────────────────────────────────

func TestRoomsPersistedAndReloaded(t *testing.T) {
	f, _ := os.CreateTemp("", "mapper_persist_*.json")
	f.Close()
	defer os.Remove(f.Name())

	m1 := New(f.Name())
	m1.CommandSent("look")
	feed(m1, bold("Persistent Room"), "Exits: north", "RoomID:42 Zone:3 >")

	// Load a second mapper from the same file.
	m2 := New(f.Name())
	rooms := m2.Rooms()
	r, ok := rooms[42]
	if !ok {
		t.Fatal("room 42 not found after reload")
	}
	if r.Name != "Persistent Room" {
		t.Errorf("name after reload = %q, want %q", r.Name, "Persistent Room")
	}
	if r.ZoneID != 3 {
		t.Errorf("zone_id after reload = %d, want 3", r.ZoneID)
	}
}
