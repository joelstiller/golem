package config

import (
	"testing"
)

// ── Connection.Label ──────────────────────────────────────────────────────────

func TestLabel_Telnet(t *testing.T) {
	c := Connection{Host: "localhost", Port: 4000, SSL: false}
	got := c.Label()
	want := "telnet://localhost:4000"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLabel_SSL(t *testing.T) {
	c := Connection{Host: "example.com", Port: 443, SSL: true}
	got := c.Label()
	want := "ssl://example.com:443"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLabel_ZeroPort(t *testing.T) {
	c := Connection{Host: "mud.example.com", Port: 0}
	got := c.Label()
	want := "telnet://mud.example.com:0"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// ── AddToHistory ──────────────────────────────────────────────────────────────

func TestAddToHistory_PrependNew(t *testing.T) {
	existing := []Connection{{Host: "a", Port: 23}}
	c := Connection{Host: "b", Port: 23}
	result := AddToHistory(existing, c)
	if len(result) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(result))
	}
	if result[0].Host != "b" {
		t.Errorf("expected b first, got %s", result[0].Host)
	}
	if result[1].Host != "a" {
		t.Errorf("expected a second, got %s", result[1].Host)
	}
}

func TestAddToHistory_DeduplicatesExact(t *testing.T) {
	existing := []Connection{{Host: "a", Port: 23, SSL: false}}
	c := Connection{Host: "a", Port: 23, SSL: false}
	result := AddToHistory(existing, c)
	if len(result) != 1 {
		t.Errorf("expected 1 entry after dedup, got %d", len(result))
	}
	if result[0].Host != "a" {
		t.Errorf("expected a, got %s", result[0].Host)
	}
}

func TestAddToHistory_DifferentSSL_NotDeduped(t *testing.T) {
	existing := []Connection{{Host: "a", Port: 23, SSL: false}}
	c := Connection{Host: "a", Port: 23, SSL: true}
	result := AddToHistory(existing, c)
	if len(result) != 2 {
		t.Errorf("expected 2 entries (different SSL), got %d", len(result))
	}
}

func TestAddToHistory_DifferentPort_NotDeduped(t *testing.T) {
	existing := []Connection{{Host: "a", Port: 23}}
	c := Connection{Host: "a", Port: 24}
	result := AddToHistory(existing, c)
	if len(result) != 2 {
		t.Errorf("expected 2 entries (different port), got %d", len(result))
	}
}

func TestAddToHistory_CapsAtMaxHistory(t *testing.T) {
	var history []Connection
	for i := 0; i < maxHistory; i++ {
		history = append(history, Connection{Host: "host", Port: i})
	}
	c := Connection{Host: "new", Port: 9999}
	result := AddToHistory(history, c)
	if len(result) > maxHistory {
		t.Errorf("expected at most %d entries, got %d", maxHistory, len(result))
	}
	if result[0].Host != "new" {
		t.Errorf("expected new entry first, got %s", result[0].Host)
	}
}

func TestAddToHistory_EmptyHistory(t *testing.T) {
	c := Connection{Host: "first", Port: 4000}
	result := AddToHistory(nil, c)
	if len(result) != 1 || result[0].Host != "first" {
		t.Errorf("unexpected result: %v", result)
	}
}

func TestAddToHistory_DedupeMovesToFront(t *testing.T) {
	existing := []Connection{
		{Host: "a", Port: 1},
		{Host: "b", Port: 2},
		{Host: "c", Port: 3},
	}
	c := Connection{Host: "c", Port: 3}
	result := AddToHistory(existing, c)
	if result[0].Host != "c" {
		t.Errorf("expected c at front, got %s", result[0].Host)
	}
	if len(result) != 3 {
		t.Errorf("expected 3 entries, got %d", len(result))
	}
}

// ── Load functions (exercise no-file path) ───────────────────────────────────

func TestLoadHistory_NoFile(t *testing.T) {
	// Runs against the test binary's directory which has no connections.json;
	// expect nil (not a crash).
	history := LoadHistory()
	_ = history // nil or [] both acceptable
}

func TestLoadSettings_NoFile(t *testing.T) {
	s := LoadSettings()
	// Should return defaults when no settings file exists.
	if s.ScrollbackLimit == 0 {
		t.Error("expected defaults from LoadSettings")
	}
}

func TestLoadCharacters_NoFile(t *testing.T) {
	chars := LoadCharacters()
	_ = chars // nil is fine
}

// ── DefaultSettings ───────────────────────────────────────────────────────────

func TestDefaultSettings_Fields(t *testing.T) {
	s := DefaultSettings()
	if s.DefaultPort == 0 {
		t.Error("expected non-zero DefaultPort")
	}
	if s.ScrollbackLimit == 0 {
		t.Error("expected non-zero ScrollbackLimit")
	}
	if s.FontSize == 0 {
		t.Error("expected non-zero FontSize")
	}
	if s.BellSound == "" {
		t.Error("expected non-empty BellSound")
	}
}

// ── ExeRelPath ────────────────────────────────────────────────────────────────

func TestExeRelPath_ReturnsPath(t *testing.T) {
	got := ExeRelPath("logs")
	if got == "" {
		t.Error("expected non-empty path")
	}
	if got == "logs" {
		t.Error("expected ExeRelPath to resolve to an absolute path")
	}
}

// ── FindCharacter ─────────────────────────────────────────────────────────────

func TestFindCharacter_NotFound(t *testing.T) {
	// No characters file exists in test environment, so any lookup returns false.
	_, ok := FindCharacter("nonexistent-id")
	if ok {
		t.Error("expected not found")
	}
}

// ── SaveHistory ───────────────────────────────────────────────────────────────

func TestSaveHistory_Roundtrip(t *testing.T) {
	history := []Connection{
		{Host: "a.example.com", Port: 4000, SSL: false},
		{Host: "b.example.com", Port: 443, SSL: true},
	}
	SaveHistory(history)
	loaded := LoadHistory()
	// SaveHistory writes to the exe-relative path; may be read back if in same env.
	// At minimum it should not panic.
	_ = loaded
}

// ── SaveCharacter / DeleteCharacter / FindCharacter ──────────────────────────

func TestSaveCharacter_NewID(t *testing.T) {
	c := Character{Name: "TestHero", Host: "test.example.com", Port: 4000}
	err := SaveCharacter(c)
	if err != nil {
		t.Fatalf("SaveCharacter error: %v", err)
	}
}

func TestSaveCharacter_Upsert(t *testing.T) {
	c := Character{ID: "test-upsert-id", Name: "Hero", Host: "example.com", Port: 4000}
	SaveCharacter(c)
	c.Name = "Updated Hero"
	if err := SaveCharacter(c); err != nil {
		t.Fatalf("SaveCharacter upsert error: %v", err)
	}
	found, ok := FindCharacter("test-upsert-id")
	if !ok {
		t.Fatal("expected to find character after upsert")
	}
	if found.Name != "Updated Hero" {
		t.Errorf("expected updated name, got %q", found.Name)
	}
}

func TestDeleteCharacter(t *testing.T) {
	c := Character{ID: "test-delete-id", Name: "ToDelete", Host: "example.com", Port: 4000}
	SaveCharacter(c)
	if err := DeleteCharacter("test-delete-id"); err != nil {
		t.Fatalf("DeleteCharacter error: %v", err)
	}
	_, ok := FindCharacter("test-delete-id")
	if ok {
		t.Error("expected character to be deleted")
	}
}

// ── SaveSettings ──────────────────────────────────────────────────────────────

func TestSaveSettings_Roundtrip(t *testing.T) {
	s := DefaultSettings()
	s.FontSize = 18
	err := SaveSettings(s)
	if err != nil {
		t.Fatalf("SaveSettings error: %v", err)
	}
	loaded := LoadSettings()
	if loaded.FontSize != 18 {
		t.Errorf("expected FontSize=18, got %d", loaded.FontSize)
	}
}
