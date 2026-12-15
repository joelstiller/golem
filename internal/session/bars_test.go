package session

import (
	"encoding/json"
	"strings"
	"testing"
)

// lastBars returns the most recent health-bar update sent to the UI.
func lastBars(t *testing.T, out *[]string) ([]Bar, bool) {
	t.Helper()
	for i := len(*out) - 1; i >= 0; i-- {
		if rest, ok := strings.CutPrefix((*out)[i], BarsPrefix); ok {
			var bars []Bar
			if err := json.Unmarshal([]byte(rest), &bars); err != nil {
				t.Fatalf("bad bars JSON %q: %v", rest, err)
			}
			return bars, true
		}
	}
	return nil, false
}

const testGroup = `{"leader":"Crypt","members":[` +
	`{"name":"Crypt","hp":900,"maxhp":1000,"position":"standing","here":true},` +
	`{"name":"Joel","hp":1,"maxhp":200,"position":"standing","here":true},` +
	`{"name":"Urizen","hp":50,"maxhp":400,"position":"sleeping","here":false}]}`

func TestBars_OffByDefault(t *testing.T) {
	s, out := newTestSession()
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200}`))
	if _, ok := lastBars(t, out); ok {
		t.Errorf("bars sent while off: %q", *out)
	}
}

func TestBars_MeShowsOnlyThePlayer(t *testing.T) {
	s, out := newTestSession()
	s.Input("@bars me")
	s.handleGMCP("Char.Name", []byte(`{"name":"Joel"}`))
	s.handleGMCP("Group.Info", []byte(testGroup))
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200,"mana":5,"maxmana":10}`))
	bars, ok := lastBars(t, out)
	if !ok || len(bars) != 1 {
		t.Fatalf("want one bar, got %+v (output %q)", bars, *out)
	}
	if want := (Bar{Name: "Joel", HP: 150, MaxHP: 200, Self: true, Here: true}); bars[0] != want {
		t.Errorf("got %+v, want %+v", bars[0], want)
	}
}

// The player's own bar comes from Char.Vitals (fresher than Group.Info) and
// the player is not listed a second time.
func TestBars_GroupListsPlayerFirstThenTheOthers(t *testing.T) {
	s, out := newTestSession()
	s.Input("@bars group")
	s.handleGMCP("Char.Name", []byte(`{"name":"Joel"}`))
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200}`))
	s.handleGMCP("Group.Info", []byte(testGroup))
	bars, _ := lastBars(t, out)
	want := []Bar{
		{Name: "Joel", HP: 150, MaxHP: 200, Self: true, Here: true},
		{Name: "Crypt", HP: 900, MaxHP: 1000, Leader: true, Here: true},
		{Name: "Urizen", HP: 50, MaxHP: 400, Here: false},
	}
	if len(bars) != len(want) {
		t.Fatalf("got %+v, want %+v", bars, want)
	}
	for i := range want {
		if bars[i] != want[i] {
			t.Errorf("bar %d: got %+v, want %+v", i, bars[i], want[i])
		}
	}
}

// Leaving the group (the server sends an empty object) drops back to one bar.
func TestBars_UngroupedShowsJustThePlayer(t *testing.T) {
	s, out := newTestSession()
	s.Input("@bars group")
	s.handleGMCP("Char.Name", []byte(`{"name":"Joel"}`))
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200}`))
	s.handleGMCP("Group.Info", []byte(testGroup))
	s.handleGMCP("Group.Info", nil)
	bars, _ := lastBars(t, out)
	if len(bars) != 1 || bars[0].Name != "Joel" {
		t.Errorf("got %+v, want just Joel", bars)
	}
}

// Until the server has told us the player's name we cannot pick them out of
// the group, so the group list is shown as it is rather than with a duplicate.
func TestBars_GroupWithoutKnownNameHasNoDuplicate(t *testing.T) {
	s, out := newTestSession()
	s.Input("@bars group")
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200}`))
	s.handleGMCP("Group.Info", []byte(testGroup))
	bars, _ := lastBars(t, out)
	if len(bars) != 3 || bars[0].Name != "Crypt" {
		t.Errorf("got %+v, want the three group members", bars)
	}
}

func TestBars_NameUnknownFallsBackToYou(t *testing.T) {
	s, out := newTestSession()
	s.Input("@bars me")
	s.handleGMCP("Char.Vitals", []byte(`{"hp":"150","maxhp":"200"}`)) // numbers as strings
	bars, _ := lastBars(t, out)
	if len(bars) != 1 || bars[0].Name != "You" || bars[0].HP != 150 || bars[0].MaxHP != 200 {
		t.Errorf("got %+v", bars)
	}
}

// Turning bars on mid-session draws from data already received, and turning
// them off tells the UI to remove them.
func TestBars_ToggleUsesExistingData(t *testing.T) {
	s, out := newTestSession()
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200}`))
	s.Input("@bars me")
	if bars, ok := lastBars(t, out); !ok || len(bars) != 1 {
		t.Fatalf("turning on did not draw a bar: %q", *out)
	}
	s.Input("@bars off")
	if bars, ok := lastBars(t, out); !ok || len(bars) != 0 {
		t.Errorf("turning off did not clear the bars: %+v", bars)
	}
}

func TestBars_UnchangedDataIsNotResent(t *testing.T) {
	s, out := newTestSession()
	s.Input("@bars me")
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200,"move":10}`))
	n := len(*out)
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":200,"move":9}`))
	if len(*out) != n {
		t.Errorf("re-sent identical bars: %q", (*out)[n:])
	}
}

// Reset goes back to the saved setting, not to whatever a script chose.
func TestBars_ResetRestoresTheSavedSetting(t *testing.T) {
	s, _ := newTestSession()
	s.SetBarsDefault("group")
	s.Input("@bars off")
	s.Reset()
	if got := s.BarsMode(); got != BarsGroup {
		t.Errorf("mode after reset = %q, want %q", got, BarsGroup)
	}
}

func TestBars_CommandReportsAndRejects(t *testing.T) {
	s, out := newTestSession()
	s.Input("@bars group")
	s.Input("@bars")
	if got := lastLine(out); got != "[bars] group" {
		t.Errorf("bars with no argument printed %q", got)
	}
	s.Input("@bars sideways")
	if got := lastLine(out); !strings.Contains(got, "expected off, me or group") {
		t.Errorf("bad mode printed %q", got)
	}
	if got := s.BarsMode(); got != BarsGroup {
		t.Errorf("bad mode changed the setting to %q", got)
	}
}
