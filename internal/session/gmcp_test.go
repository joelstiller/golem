package session

import (
	"path/filepath"
	"strings"
	"testing"

	"golem/internal/mapper"
)

func lastLine(out *[]string) string {
	if len(*out) == 0 {
		return ""
	}
	return (*out)[len(*out)-1]
}

// A handler sees the fields of the message it is handling as $gmcp.<field>.
func TestGMCPHandler_RunsWithMessageFields(t *testing.T) {
	s, out := newTestSession()
	s.Input("@gmcp Comm.Channel.Text { echo [$gmcp.channel] $gmcp.talker: $gmcp.text }")
	s.handleGMCP("Comm.Channel.Text", []byte(`{"channel":"gossip","talker":"Crypt","text":"hello there"}`))
	if got, want := lastLine(out), "[gossip] Crypt: hello there"; got != want {
		t.Errorf("got %q, want %q (all output: %q)", got, want, *out)
	}
}

func TestGMCPHandler_OnlyFiresForItsPackage(t *testing.T) {
	s, out := newTestSession()
	s.Input("@gmcp Room.Info { echo room }")
	s.handleGMCP("Char.Vitals", []byte(`{"hp":10}`))
	if len(*out) != 0 {
		t.Errorf("handler fired for another package: %q", *out)
	}
}

// "Char" covers every Char.* message, "*" covers everything, and the package
// name is available as $gmcp_package.
func TestGMCPHandler_PrefixAndWildcard(t *testing.T) {
	s, out := newTestSession()
	s.Input("@gmcp Char { echo char:$gmcp_package }")
	s.Input("@gmcp * { echo any:$gmcp_package }")
	s.handleGMCP("Char.Vitals", []byte(`{"hp":10}`))
	s.handleGMCP("Character.Other", nil)
	got := strings.Join(*out, "|")
	want := "char:Char.Vitals|any:Char.Vitals|any:Character.Other"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The latest payload of every package stays readable from anywhere, by its
// full name — including nested fields, array items and array length.
func TestGMCPData_ReadableByFullPath(t *testing.T) {
	s, _ := newTestSession()
	s.handleGMCP("Char.Vitals", []byte(`{"hp":812,"maxhp":900,"pct":90.5,"fighting":true}`))
	s.handleGMCP("Room.Info", []byte(`{"num":3001,"name":"Temple Square","exits":{"n":3002,"e":3010}}`))
	s.handleGMCP("Group.Info", []byte(`{"leader":"Crypt","members":[{"name":"Crypt","hp":50},{"name":"Shadow","hp":70}]}`))

	cases := map[string]string{
		"$gmcp.Char.Vitals.hp":             "812",
		"$gmcp.Char.Vitals.pct":            "90.5",
		"$gmcp.Char.Vitals.fighting":       "true",
		"hp ${gmcp.Char.Vitals.hp}/900":    "hp 812/900",
		"$gmcp.Room.Info.name.":            "Temple Square.",
		"$gmcp.Room.Info.exits.e":          "3010",
		"$gmcp.Room.Info.exits":            `{"e":3010,"n":3002}`,
		"$gmcp.Group.Info.members.count":   "2",
		"$gmcp.Group.Info.members.2.name":  "Shadow",
		"$gmcp.Group.Info.members.3.name":  "",
		"$gmcp.Room.Info.nosuchfield":      "",
		"$gmcp.Never.Sent.field":           "",
		"$gmcp.room.info.NUM":              "3001",
		"cost $5 and $gmcp":                "cost $5 and $gmcp",
	}
	for in, want := range cases {
		if got := s.ExpandVars(in); got != want {
			t.Errorf("ExpandVars(%q) = %q, want %q", in, got, want)
		}
	}
}

// A newer message replaces the old one completely: a field the new message
// lacks must not linger (an exit the new room does not have, for instance).
func TestGMCPData_NewMessageReplacesOld(t *testing.T) {
	s, _ := newTestSession()
	s.handleGMCP("Room.Info", []byte(`{"num":1,"exits":{"w":2}}`))
	s.handleGMCP("Room.Info", []byte(`{"num":2,"exits":{"e":1}}`))
	if got := s.ExpandVars("$gmcp.Room.Info.exits.w"); got != "" {
		t.Errorf("stale exit survived: %q", got)
	}
}

// Text from the server must not be expanded a second time as variables.
func TestGMCPData_ServerTextIsNotReExpanded(t *testing.T) {
	s, out := newTestSession()
	s.SetVariable("target", "SECRET")
	s.Input("@gmcp Comm.Channel.Text { echo $gmcp.text }")
	s.handleGMCP("Comm.Channel.Text", []byte(`{"text":"kill $target; $gmcp.Char.Vitals.hp"}`))
	if got, want := lastLine(out), "kill $target; $gmcp.Char.Vitals.hp"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Inside a handler other packages are still reachable by full name.
func TestGMCPHandler_CanReadOtherPackages(t *testing.T) {
	s, out := newTestSession()
	s.handleGMCP("Char.Vitals", []byte(`{"hp":42}`))
	s.Input("@gmcp Room.Info { echo $gmcp.name at $gmcp.Char.Vitals.hp hp }")
	s.handleGMCP("Room.Info", []byte(`{"name":"Temple Square"}`))
	if got, want := lastLine(out), "Temple Square at 42 hp"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGMCPHandler_ReplaceRemoveAndReset(t *testing.T) {
	s, out := newTestSession()
	s.Input("@gmcp Room.Info { echo one }")
	s.Input("@gmcp room.info { echo two }")
	s.handleGMCP("Room.Info", nil)
	if got := strings.Join(*out, "|"); got != "two" {
		t.Errorf("redefinition should replace: got %q", got)
	}

	*out = nil
	s.Input("@ungmcp Room.Info")
	s.handleGMCP("Room.Info", nil)
	if len(*out) != 0 {
		t.Errorf("handler fired after ungmcp: %q", *out)
	}

	s.Input("@gmcp Room.Info { echo three }")
	s.Reset()
	*out = nil
	s.handleGMCP("Room.Info", []byte(`{"num":7}`))
	if len(*out) != 0 {
		t.Errorf("handler survived reset: %q", *out)
	}
	if got := s.ExpandVars("$gmcp.Room.Info.num"); got != "7" {
		t.Errorf("data should still be recorded after reset, got %q", got)
	}
}

func TestGMCPHandler_ErrorIsReported(t *testing.T) {
	s, out := newTestSession()
	s.Input("@gmcp Room.Info { capture nowhere }")
	s.handleGMCP("Room.Info", nil)
	if got := lastLine(out); !strings.HasPrefix(got, "[gmcp error] Room.Info:") {
		t.Errorf("got %q, want a [gmcp error] line", got)
	}
}

func TestGMCP_ShowListsHandlersAndReceivedPackages(t *testing.T) {
	s, out := newTestSession()
	s.Input("@gmcp Room.Info { echo hi }")
	s.handleGMCP("Char.Vitals", nil)
	s.handleGMCP("Room.Info", nil)
	*out = nil
	s.Input("@show gmcp")
	got := strings.Join(*out, "\n")
	for _, want := range []string{"Room.Info → {echo hi}", "received so far: Char.Vitals, Room.Info"} {
		if !strings.Contains(got, want) {
			t.Errorf("show gmcp output %q is missing %q", got, want)
		}
	}
}

func TestWrite_RefusesExistingGMCPHandler(t *testing.T) {
	s, out := newFullSession()
	path := writeTarget(t, "")
	s.Input("@gmcp Room.Info { echo one }")
	s.Input("@write gmcp Room.Info { echo two } " + path)
	if got := lastLine(out); !strings.Contains(got, "already defined") {
		t.Errorf("got %q, want a refusal", got)
	}
	if got := readFile(t, path); got != "" {
		t.Errorf("file was written: %q", got)
	}
}

// The examples in SCRIPTING.md, run for real.
func TestGMCP_DocumentedExamples(t *testing.T) {
	s, out := newTestSession()
	s.Input("@gmcp Char.Vitals { if $gmcp.hp < 200 { echo low } }")
	s.Input("@gmcp Comm.Channel.Text { window $gmcp.channel {$gmcp.talker: $gmcp.text} }")
	s.Input("@alias hp { echo $gmcp.Char.Vitals.hp of $gmcp.Char.Vitals.maxhp }")
	*out = nil

	s.handleGMCP("Char.Vitals", []byte(`{"hp":500,"maxhp":900}`))
	if len(*out) != 0 {
		t.Errorf("fired above the threshold: %q", *out)
	}
	s.handleGMCP("Char.Vitals", []byte(`{"hp":150,"maxhp":900}`))
	if got := lastLine(out); got != "low" {
		t.Errorf("got %q, want low", got)
	}

	s.handleGMCP("Comm.Channel.Text", []byte(`{"channel":"gossip","talker":"Crypt","text":"hi all"}`))
	if got, want := lastLine(out), WinLinePrefix+"gossip\x00Crypt: hi all"; got != want {
		t.Errorf("window line = %q, want %q", got, want)
	}

	s.Input("hp")
	if got, want := lastLine(out), "150 of 900"; got != want {
		t.Errorf("alias output = %q, want %q", got, want)
	}
}

// Room.Info feeds the mapper and tells the UI the map changed.
func TestGMCP_RoomInfoFeedsTheMapper(t *testing.T) {
	var out []string
	m := mapper.New(filepath.Join(t.TempDir(), "map.json"))
	s := New(nil, func(text string) { out = append(out, text) }, m)

	s.handleGMCP("Room.Info", []byte(`{"exits":{"e":3015,"n":3001,"s":3063,"u":1017,"w":3013},"name":"Stonewitch","num":3014,"terrain":"city","zone":"the City of Sorpigal","zonenum":29}`))
	if lastLine(&out) != MapUpdate {
		t.Errorf("no map update sent: %q", out)
	}
	r := m.Rooms()[3014]
	if r == nil || r.Name != "Stonewitch" || r.ZoneID != 29 || r.Exits["up"] != 1017 || len(r.Exits) != 5 {
		t.Fatalf("room = %+v", r)
	}
	if m.CurrentID() != 3014 || m.ZoneNames()[29] != "the City of Sorpigal" {
		t.Errorf("current = %d, zones = %v", m.CurrentID(), m.ZoneNames())
	}

	// Dark room: number only.
	s.handleGMCP("Room.Info", []byte(`{"num":3063}`))
	if m.CurrentID() != 3063 {
		t.Errorf("current = %d, want 3063", m.CurrentID())
	}
	if _, ok := m.Rooms()[3063]; ok {
		t.Error("dark room was added to the map")
	}

	// Nothing new: no update.
	n := len(out)
	s.handleGMCP("Room.Info", []byte(`{"num":3063}`))
	if len(out) != n {
		t.Errorf("update sent for an unchanged room: %q", out[n:])
	}
}
