package highlight

import (
	"strings"
	"testing"
)

// ── colorCode ─────────────────────────────────────────────────────────────────

func TestColorCode_SingleColor(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"red", "\x1b[31m"},
		{"green", "\x1b[32m"},
		{"blue", "\x1b[34m"},
		{"white", "\x1b[37m"},
		{"black", "\x1b[30m"},
		{"bred", "\x1b[91m"},
		{"bgreen", "\x1b[92m"},
		{"bwhite", "\x1b[97m"},
	}
	for _, c := range cases {
		got := colorCode(c.name)
		if got != c.want {
			t.Errorf("colorCode(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestColorCode_Blink(t *testing.T) {
	got := colorCode("blink")
	if got != "\x1b[5m" {
		t.Errorf("colorCode(blink) = %q", got)
	}
}

func TestColorCode_BlinkWithColor(t *testing.T) {
	got := colorCode("blink red")
	if got != "\x1b[5;31m" {
		t.Errorf("colorCode(blink red) = %q", got)
	}
}

func TestColorCode_CaseInsensitive(t *testing.T) {
	got := colorCode("RED")
	if got != "\x1b[31m" {
		t.Errorf("colorCode(RED) = %q", got)
	}
}

func TestColorCode_Unknown(t *testing.T) {
	got := colorCode("purple")
	if got != "" {
		t.Errorf("colorCode(unknown) should return empty, got %q", got)
	}
}

func TestColorCode_Empty(t *testing.T) {
	got := colorCode("")
	if got != "" {
		t.Errorf("colorCode('') should return empty, got %q", got)
	}
}

func TestColorCode_UnknownMixed(t *testing.T) {
	got := colorCode("blink purple")
	if got != "" {
		t.Errorf("colorCode(blink purple) should return empty due to unknown token, got %q", got)
	}
}

// ── globToRegex ───────────────────────────────────────────────────────────────

func TestGlobToRegex_Wildcard(t *testing.T) {
	got := globToRegex("hello*world")
	if got != "hello(.*?)world" {
		t.Errorf("got %q", got)
	}
}

func TestGlobToRegex_Anchors(t *testing.T) {
	got := globToRegex("^start$")
	if got != "^start$" {
		t.Errorf("got %q", got)
	}
}

func TestGlobToRegex_EscapesMeta(t *testing.T) {
	got := globToRegex("a.b+c?d(e)f[g]h|i\\j{k}l")
	for _, ch := range []string{"\\.", "\\+", "\\?", "\\(", "\\)", "\\[", "\\]", "\\|", "\\\\", "\\{", "\\}"} {
		if !strings.Contains(got, ch) {
			t.Errorf("expected %q to be escaped in %q", ch, got)
		}
	}
}

func TestGlobToRegex_PlainText(t *testing.T) {
	got := globToRegex("hello world")
	if got != "hello world" {
		t.Errorf("got %q", got)
	}
}

func TestGlobToRegex_MultipleWildcards(t *testing.T) {
	got := globToRegex("*a*b*")
	if got != "(.*?)a(.*?)b(.*?)" {
		t.Errorf("got %q", got)
	}
}

// ── Store.Add / All / Delete ──────────────────────────────────────────────────

func TestAdd_NewPattern(t *testing.T) {
	s := New()
	if err := s.Add("hello*", "red"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	all := s.All()
	if len(all) != 1 {
		t.Fatalf("expected 1 highlight, got %d", len(all))
	}
	if all[0].Pattern != "hello*" || all[0].Color != "red" {
		t.Errorf("unexpected highlight: %+v", all[0])
	}
}

func TestAdd_UpdateExisting(t *testing.T) {
	s := New()
	s.Add("hello*", "red")
	s.Add("hello*", "blue")
	all := s.All()
	if len(all) != 1 {
		t.Fatalf("expected 1 highlight after update, got %d", len(all))
	}
	if all[0].Color != "blue" {
		t.Errorf("expected blue, got %q", all[0].Color)
	}
}

func TestDelete_Existing(t *testing.T) {
	s := New()
	s.Add("hello*", "red")
	s.Delete("hello*")
	if len(s.All()) != 0 {
		t.Error("expected empty after delete")
	}
}

func TestDelete_NotFound(t *testing.T) {
	s := New()
	s.Delete("nope") // should not panic
}

func TestAll_Snapshot(t *testing.T) {
	s := New()
	s.Add("a*", "red")
	snap := s.All()
	s.Add("b*", "blue")
	if len(snap) != 1 {
		t.Error("All() should return a snapshot, not a live slice")
	}
}

// ── Store.Apply ───────────────────────────────────────────────────────────────

func TestApply_NoHighlights(t *testing.T) {
	s := New()
	line := "hello world"
	got := s.Apply(line)
	if got != line {
		t.Errorf("expected unchanged, got %q", got)
	}
}

func TestApply_MatchesPlainText(t *testing.T) {
	s := New()
	s.Add("world", "red")
	got := s.Apply("hello world")
	if !strings.Contains(got, "\x1b[31m") {
		t.Errorf("expected ANSI red code in output, got %q", got)
	}
	if !strings.Contains(got, "world") {
		t.Errorf("expected 'world' to still be in output, got %q", got)
	}
}

func TestApply_InvalidColor_Skipped(t *testing.T) {
	s := New()
	s.Add("world", "unknowncolor")
	got := s.Apply("hello world")
	if got != "hello world" {
		t.Errorf("invalid color should skip highlight, got %q", got)
	}
}

func TestApply_WildcardPattern(t *testing.T) {
	s := New()
	s.Add("hel*", "green")
	got := s.Apply("hello world")
	if !strings.Contains(got, "\x1b[32m") {
		t.Errorf("expected green ANSI code, got %q", got)
	}
}

func TestApply_NoMatch(t *testing.T) {
	s := New()
	s.Add("xyz*", "red")
	line := "hello world"
	got := s.Apply(line)
	if got != line {
		t.Errorf("expected unchanged when no match, got %q", got)
	}
}

func TestApply_ANSIStrippedMatching(t *testing.T) {
	// Pattern should match against ANSI-stripped text
	s := New()
	s.Add("world", "blue")
	// Input has existing ANSI codes around "hello"
	got := s.Apply("\x1b[32mhello\x1b[0m world")
	if !strings.Contains(got, "\x1b[34m") {
		t.Errorf("expected blue code for 'world' match in ANSI-prefixed line, got %q", got)
	}
}

// ── stripWithMap ─────────────────────────────────────────────────────────────

func TestStripWithMap_PlainText(t *testing.T) {
	stripped, posMap := stripWithMap("hello")
	if stripped != "hello" {
		t.Errorf("got %q", stripped)
	}
	if len(posMap) != 5 {
		t.Errorf("expected 5 positions, got %d", len(posMap))
	}
}

func TestStripWithMap_ANSICodes(t *testing.T) {
	raw := "\x1b[31mred\x1b[0m"
	stripped, posMap := stripWithMap(raw)
	if stripped != "red" {
		t.Errorf("expected 'red', got %q", stripped)
	}
	if len(posMap) != 3 {
		t.Errorf("expected 3 positions for 'red', got %d", len(posMap))
	}
}

func TestStripWithMap_Empty(t *testing.T) {
	stripped, posMap := stripWithMap("")
	if stripped != "" || len(posMap) != 0 {
		t.Errorf("unexpected output for empty string")
	}
}
