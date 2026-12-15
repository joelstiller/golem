package mapper

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestMapper(t *testing.T) *Mapper {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "map.json"))
}

// The two rooms from a real Dark Castle session.
var (
	stonewitch = Info{Num: 3014, Visible: true, Name: "Stonewitch", Zone: "the City of Sorpigal", ZoneNum: 29,
		Terrain: "city", Exits: map[string]int{"e": 3015, "n": 3001, "s": 3063, "u": 1017, "w": 3013}}
	indicaWay = Info{Num: 3063, Visible: true, Name: "Indica Way", Zone: "the City of Sorpigal", ZoneNum: 29,
		Terrain: "city", Exits: map[string]int{"e": 3034, "n": 3014, "s": 3064, "w": 3005}}
)

func TestRoomInfo_RecordsRoomAndExitDestinations(t *testing.T) {
	m := newTestMapper(t)
	if !m.RoomInfo(stonewitch) {
		t.Error("a new room should report a change")
	}
	if got := m.CurrentID(); got != 3014 {
		t.Errorf("current = %d, want 3014", got)
	}
	r := m.Rooms()[3014]
	if r == nil {
		t.Fatal("room 3014 not recorded")
	}
	if r.Name != "Stonewitch" || r.ZoneID != 29 || r.Terrain != "city" {
		t.Errorf("room = %+v", r)
	}
	want := map[string]int{"east": 3015, "north": 3001, "south": 3063, "up": 1017, "west": 3013}
	if len(r.Exits) != len(want) {
		t.Fatalf("exits = %v, want %v", r.Exits, want)
	}
	for dir, dest := range want {
		if r.Exits[dir] != dest {
			t.Errorf("exit %s = %d, want %d", dir, r.Exits[dir], dest)
		}
	}
}

// Rooms we have only seen as an exit destination are not invented.
func TestRoomInfo_OnlyVisitedRoomsExist(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(stonewitch)
	if n := len(m.Rooms()); n != 1 {
		t.Errorf("%d rooms recorded, want 1", n)
	}
	m.RoomInfo(indicaWay)
	rooms := m.Rooms()
	if len(rooms) != 2 || rooms[3014].Exits["south"] != 3063 || rooms[3063].Exits["north"] != 3014 {
		t.Errorf("rooms not linked both ways: %+v %+v", rooms[3014], rooms[3063])
	}
}

func TestRoomInfo_SameRoomAgainIsNoChange(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(stonewitch)
	if m.RoomInfo(stonewitch) {
		t.Error("identical info reported a change")
	}
}

// In the dark the server sends only the number: we follow the player but do
// not create or blank out the room.
func TestRoomInfo_DarkRoomMovesWithoutTouchingTheMap(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(stonewitch)
	if !m.RoomInfo(Info{Num: 9000}) {
		t.Error("moving into a dark room should report a change")
	}
	if got := m.CurrentID(); got != 9000 {
		t.Errorf("current = %d, want 9000", got)
	}
	if _, ok := m.Rooms()[9000]; ok {
		t.Error("a room we could not see was added to the map")
	}
	m.RoomInfo(Info{Num: 3014})
	if r := m.Rooms()[3014]; r.Name != "Stonewitch" || len(r.Exits) != 5 {
		t.Errorf("known room damaged by a dark visit: %+v", r)
	}
}

// A closed secret door drops out of the exit list; the passage is kept.
func TestRoomInfo_UnlistedExitIsKept(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(stonewitch)
	shut := stonewitch
	shut.Exits = map[string]int{"e": 3015, "n": 3001, "s": 3063, "w": 3013}
	m.RoomInfo(shut)
	if got := m.Rooms()[3014].Exits["up"]; got != 1017 {
		t.Errorf("up exit = %d, want 1017 kept", got)
	}
}

func TestRoomInfo_ChangedDestinationAndNameAreUpdated(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(stonewitch)
	changed := stonewitch
	changed.Name = "Stonewitch Road"
	changed.Exits = map[string]int{"e": 4000}
	if !m.RoomInfo(changed) {
		t.Error("changed room reported no change")
	}
	r := m.Rooms()[3014]
	if r.Name != "Stonewitch Road" || r.Exits["east"] != 4000 {
		t.Errorf("room = %+v", r)
	}
}

func TestRoomInfo_ZoneZeroIsARealZone(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(Info{Num: 5, Visible: true, Name: "The Void", Zone: "Limbo", ZoneNum: 0, Exits: map[string]int{}})
	if r := m.Rooms()[5]; r == nil || r.ZoneID != 0 {
		t.Fatalf("room = %+v", r)
	}
	if got := m.ZoneNames()[0]; got != "Limbo" {
		t.Errorf("zone 0 name = %q, want Limbo", got)
	}
}

func TestRoomInfo_IgnoresMissingNumber(t *testing.T) {
	m := newTestMapper(t)
	if m.RoomInfo(Info{Num: 0, Visible: true, Name: "x"}) || len(m.Rooms()) != 0 || m.CurrentID() != 0 {
		t.Error("a message with no room number changed the map")
	}
}

// ── Zone names ───────────────────────────────────────────────────────────────

func TestZoneNames_ServerNameUntilThePlayerRenames(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(stonewitch)
	if got := m.ZoneNames()[29]; got != "the City of Sorpigal" {
		t.Errorf("zone name = %q", got)
	}
	m.SetZoneName(29, "Home")
	if got := m.ZoneNames()[29]; got != "Home" {
		t.Errorf("after rename = %q, want Home", got)
	}
	m.RoomInfo(indicaWay) // the server's name must not win it back
	if got := m.ZoneNames()[29]; got != "Home" {
		t.Errorf("after another room = %q, want Home", got)
	}
	m.SetZoneName(29, "")
	if got := m.ZoneNames()[29]; got != "the City of Sorpigal" {
		t.Errorf("after clearing = %q, want the server's name", got)
	}
}

// ── Persistence ──────────────────────────────────────────────────────────────

func TestPersistedAndReloaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "maps", "map.json") // directory is created on save
	m1 := New(path)
	m1.RoomInfo(stonewitch)
	m1.RoomInfo(indicaWay)
	m1.SetZoneName(29, "Home")

	m2 := New(path)
	rooms := m2.Rooms()
	if len(rooms) != 2 || rooms[3014].Name != "Stonewitch" || rooms[3063].Exits["north"] != 3014 {
		t.Errorf("reloaded rooms = %+v", rooms)
	}
	if got := m2.ZoneNames()[29]; got != "Home" {
		t.Errorf("reloaded zone name = %q", got)
	}
	if got := m2.CurrentID(); got != 0 {
		t.Errorf("current after reload = %d, want 0 until the server says", got)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Error("temp file left behind")
	}
}

// A map file written by the old text-based mapper still loads.
func TestLoadsOldMapFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "map.json")
	old := `{"rooms":{"3014":{"id":3014,"name":"Stonewitch","zone_id":29,"exits":{"north":3001,"enter shop":3100}}},"zone_names":{"29":"Sorpigal"}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(path)
	m.RoomInfo(stonewitch)
	r := m.Rooms()[3014]
	if r.Exits["enter shop"] != 3100 || r.Exits["south"] != 3063 {
		t.Errorf("exits = %v", r.Exits)
	}
	if got := m.ZoneNames()[29]; got != "Sorpigal" {
		t.Errorf("zone name = %q, want the player's Sorpigal", got)
	}
}

// ── Portals and other things you "enter" ─────────────────────────────────────

var (
	sea = Info{Num: 11353, Visible: true, Name: "The Sea of Dreams", Zone: "the Sea of Dreams", ZoneNum: 81,
		Exits: map[string]int{"e": 11354, "n": 11338, "s": 11368, "w": 11352}}
	beachPath = Info{Num: 18310, Visible: true, Name: "A path to the beach", Zone: "the Island Spire of Pseudaluce",
		ZoneNum: 116, Exits: map[string]int{"n": 18300}}
)

func TestEnter_RecordsWhereItLeads(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(sea)
	m.CommandSent("Enter  Spire")
	m.RoomInfo(beachPath)
	if got := m.Rooms()[11353].Exits["enter spire"]; got != 18310 {
		t.Errorf("enter spire = %d, want 18310 (exits %v)", got, m.Rooms()[11353].Exits)
	}
	// Survives a reload.
	if got := New(m.path).Rooms()[11353].Exits["enter spire"]; got != 18310 {
		t.Errorf("after reload enter spire = %d", got)
	}
}

func TestEnter_AbbreviatedCommand(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(sea)
	m.CommandSent("ent spire")
	m.RoomInfo(beachPath)
	if got := m.Rooms()[11353].Exits["enter spire"]; got != 18310 {
		t.Errorf("enter spire = %d, want 18310", got)
	}
}

// Spell portals lead somewhere different every time.
func TestEnter_PortalIsNeverRecorded(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(sea)
	m.CommandSent("enter portal")
	m.RoomInfo(beachPath)
	if len(m.Rooms()[11353].Exits) != 4 {
		t.Errorf("exits = %v", m.Rooms()[11353].Exits)
	}
}

// The enter failed and the player walked north instead.
func TestEnter_OrdinaryMoveAfterFailedEnterIsNotRecorded(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(sea)
	m.CommandSent("enter spire")
	m.CommandSent("n")
	m.RoomInfo(Info{Num: 11338, Visible: true, Name: "The Sea of Dreams", ZoneNum: 81, Exits: map[string]int{"s": 11353}})
	if len(m.Rooms()[11353].Exits) != 4 {
		t.Errorf("exits = %v", m.Rooms()[11353].Exits)
	}
	// And the stale enter does not attach to a later jump.
	m.RoomInfo(beachPath)
	if _, ok := m.Rooms()[11338].Exits["enter spire"]; ok {
		t.Error("stale enter recorded on a later room")
	}
}

func TestEnter_TooLongAgoIsNotRecorded(t *testing.T) {
	m := newTestMapper(t)
	clock := time.Unix(1000, 0)
	m.now = func() time.Time { return clock }
	m.RoomInfo(sea)
	m.CommandSent("enter spire")
	clock = clock.Add(10 * time.Second) // nothing happened; later a recall
	m.RoomInfo(beachPath)
	if len(m.Rooms()[11353].Exits) != 4 {
		t.Errorf("exits = %v", m.Rooms()[11353].Exits)
	}
}

func TestEnter_OtherCommandsAreIgnored(t *testing.T) {
	m := newTestMapper(t)
	m.RoomInfo(sea)
	for _, cmd := range []string{"e", "en", "enter", "entertain bob", "say enter spire"} {
		m.CommandSent(cmd)
		if m.enterCmd != "" {
			t.Errorf("%q was taken as an enter command (%q)", cmd, m.enterCmd)
		}
	}
}

func TestFavorites_AddRemoveAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "map.json")
	m := New(path)
	m.RoomInfo(stonewitch)
	m.RoomInfo(indicaWay)

	if err := m.SetFavorite(3014, true); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFavorite(3063, true); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFavorite(3014, true); err != nil { // adding twice is harmless
		t.Fatal(err)
	}
	if got := m.Favorites(); len(got) != 2 || got[0] != 3014 || got[1] != 3063 {
		t.Fatalf("favorites = %v", got)
	}
	if got := New(path).Favorites(); len(got) != 2 || got[0] != 3014 {
		t.Fatalf("after reload favorites = %v", got)
	}

	if err := m.SetFavorite(3014, false); err != nil {
		t.Fatal(err)
	}
	if err := m.SetFavorite(3014, false); err != nil { // removing twice is harmless
		t.Fatal(err)
	}
	if got := m.Favorites(); len(got) != 1 || got[0] != 3063 {
		t.Fatalf("after remove favorites = %v", got)
	}
}

func TestFavorites_UnknownRoomRejected(t *testing.T) {
	m := newTestMapper(t)
	if err := m.SetFavorite(9999, true); err == nil {
		t.Error("a room that is not on the map should be rejected")
	}
}

func TestFavorites_LimitedToFive(t *testing.T) {
	m := newTestMapper(t)
	for n := 1; n <= MaxFavorites+1; n++ {
		m.RoomInfo(Info{Num: n, Visible: true, Name: "Room", ZoneNum: 1, Exits: map[string]int{}})
	}
	for n := 1; n <= MaxFavorites; n++ {
		if err := m.SetFavorite(n, true); err != nil {
			t.Fatalf("favorite %d: %v", n, err)
		}
	}
	if err := m.SetFavorite(MaxFavorites+1, true); err == nil {
		t.Error("a sixth favorite should be rejected")
	}
	if got := len(m.Favorites()); got != MaxFavorites {
		t.Errorf("have %d favorites, want %d", got, MaxFavorites)
	}
	// Taking one off makes room again.
	m.SetFavorite(1, false)
	if err := m.SetFavorite(MaxFavorites+1, true); err != nil {
		t.Errorf("after removing one: %v", err)
	}
}
