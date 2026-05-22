package trigger

import (
	"strings"
	"testing"
)

// ── globToRegex ───────────────────────────────────────────────────────────

func TestGlobToRegex_Wildcard(t *testing.T) {
	re := globToRegex("You receive * exps.")
	// * should become (.*?)
	want := `You receive (.*?) exps\.`
	if re != want {
		t.Errorf("got %q, want %q", re, want)
	}
}

func TestGlobToRegex_Anchors(t *testing.T) {
	re := globToRegex("^* sends you sprawling.$")
	want := `^(.*?) sends you sprawling\.$`
	if re != want {
		t.Errorf("got %q, want %q", re, want)
	}
}

func TestGlobToRegex_NoWildcard(t *testing.T) {
	re := globToRegex("You stand up.")
	want := `You stand up\.`
	if re != want {
		t.Errorf("got %q, want %q", re, want)
	}
}

func TestGlobToRegex_MultipleWildcards(t *testing.T) {
	re := globToRegex("* hits * for * damage.")
	want := `(.*?) hits (.*?) for (.*?) damage\.`
	if re != want {
		t.Errorf("got %q, want %q", re, want)
	}
}

func TestGlobToRegex_EscapedStar(t *testing.T) {
	re := globToRegex(`ARGGGGG!!!! \* K I L L \*!!!!.`)
	// \* must not become a capture group
	if strings.Contains(re, "(.*?)") {
		t.Errorf("escaped star became a capture group: %q", re)
	}
}

// ── Store.Match ───────────────────────────────────────────────────────────

func TestMatch_BasicLiteral(t *testing.T) {
	s := New()
	_ = s.Add("You stand up.", "stand", 0)
	result, ok := s.Match("You stand up.")
	if !ok {
		t.Fatal("expected match")
	}
	if result.Action != "stand" {
		t.Errorf("unexpected action: %q", result.Action)
	}
}

func TestMatch_Wildcard_Capture(t *testing.T) {
	s := New()
	_ = s.Add("You receive * exps.", "got $1", 0)
	result, ok := s.Match("You receive 500 exps.")
	if !ok {
		t.Fatal("expected match")
	}
	if result.Action != "got 500" {
		t.Errorf("unexpected action: %q", result.Action)
	}
}

func TestMatch_MultipleCaptures(t *testing.T) {
	s := New()
	_ = s.Add("* hits * for * damage.", "ouch $3 from $1", 0)
	result, ok := s.Match("Goblin hits you for 42 damage.")
	if !ok {
		t.Fatal("expected match")
	}
	if result.Action != "ouch 42 from Goblin" {
		t.Errorf("unexpected action: %q", result.Action)
	}
}

func TestMatch_NoMatch(t *testing.T) {
	s := New()
	_ = s.Add("You stand up.", "stand", 0)
	_, ok := s.Match("You sit down.")
	if ok {
		t.Error("expected no match")
	}
}

func TestMatch_Priority(t *testing.T) {
	s := New()
	_ = s.Add("* hits you.", "low priority", 0)
	_ = s.Add("* hits you.", "high priority", 10)
	result, ok := s.Match("Goblin hits you.")
	if !ok {
		t.Fatal("expected match")
	}
	if result.Action != "high priority" {
		t.Errorf("expected high priority trigger, got %q", result.Action)
	}
}

func TestMatch_AnchoredPattern(t *testing.T) {
	s := New()
	// Literal anchor — no wildcard, so prefix text prevents match.
	_ = s.Add("^You stand up.$", "stand", 0)
	if _, ok := s.Match("You stand up."); !ok {
		t.Error("expected anchored match")
	}
	if _, ok := s.Match("prefix You stand up."); ok {
		t.Error("expected no match when ^ anchor blocks leading text")
	}
}

func TestDelete(t *testing.T) {
	s := New()
	_ = s.Add("You stand up.", "stand", 0)
	s.Delete("You stand up.")
	_, ok := s.Match("You stand up.")
	if ok {
		t.Error("expected no match after delete")
	}
}

func TestAddRaw_Matches(t *testing.T) {
	s := New()
	err := s.AddRaw(`^You deal \d+ damage`, "echo hit", 0)
	if err != nil {
		t.Fatalf("AddRaw error: %v", err)
	}
	r, ok := s.Match("You deal 42 damage")
	if !ok {
		t.Error("expected raw regex to match")
	}
	if r.Action != "echo hit" {
		t.Errorf("expected action 'echo hit', got %q", r.Action)
	}
}

func TestAddRaw_InvalidRegex(t *testing.T) {
	s := New()
	err := s.AddRaw(`[invalid`, "echo hit", 0)
	if err == nil {
		t.Error("expected error for invalid regex")
	}
}

func TestAll_Empty(t *testing.T) {
	s := New()
	all := s.All()
	if len(all) != 0 {
		t.Errorf("expected empty, got %d", len(all))
	}
}

func TestAll_ReturnsCopy(t *testing.T) {
	s := New()
	s.Add("pattern", "action", 0)
	all := s.All()
	if len(all) != 1 {
		t.Fatalf("expected 1 trigger, got %d", len(all))
	}
	// Mutating the returned slice should not affect the store
	all[0].Action = "mutated"
	all2 := s.All()
	if all2[0].Action == "mutated" {
		t.Error("All() should return a snapshot, not a live view")
	}
}

func TestAll_Priority(t *testing.T) {
	s := New()
	s.Add("low", "action1", 1)
	s.Add("high", "action2", 10)
	all := s.All()
	if len(all) != 2 {
		t.Fatalf("expected 2 triggers, got %d", len(all))
	}
}
