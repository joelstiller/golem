package alias

import "testing"

func TestExpand_NoArgs(t *testing.T) {
	s := New()
	s.Set("heal", "get blue backpack; quaff blue")
	result, ok := s.Expand("heal")
	if !ok {
		t.Fatal("expected match")
	}
	if result != "get blue backpack; quaff blue" {
		t.Errorf("unexpected result: %q", result)
	}
}

func TestExpand_SingleArg(t *testing.T) {
	s := New()
	s.Set("rep", "remove $1; repair $1; wear $1")
	result, ok := s.Expand("rep shield")
	if !ok {
		t.Fatal("expected match")
	}
	if result != "remove shield; repair shield; wear shield" {
		t.Errorf("unexpected result: %q", result)
	}
}

func TestExpand_MultipleArgs(t *testing.T) {
	s := New()
	s.Set("test", "$1 and $2")
	result, ok := s.Expand("test alpha beta")
	if !ok {
		t.Fatal("expected match")
	}
	if result != "alpha and beta" {
		t.Errorf("unexpected result: %q", result)
	}
}

func TestExpand_ZeroArg(t *testing.T) {
	s := New()
	s.Set("say", "say $0")
	result, ok := s.Expand("say hello world")
	if !ok {
		t.Fatal("expected match")
	}
	if result != "say hello world" {
		t.Errorf("unexpected result: %q", result)
	}
}

func TestExpand_CaseInsensitive(t *testing.T) {
	s := New()
	s.Set("Heal", "quaff blue")
	_, ok := s.Expand("heal")
	if !ok {
		t.Error("expected case-insensitive match")
	}
	_, ok = s.Expand("HEAL")
	if !ok {
		t.Error("expected case-insensitive match for uppercase")
	}
}

func TestExpand_NoMatch(t *testing.T) {
	s := New()
	s.Set("heal", "quaff blue")
	_, ok := s.Expand("kill wolf")
	if ok {
		t.Error("expected no match")
	}
}

func TestExpand_MissingArg(t *testing.T) {
	s := New()
	s.Set("rep", "remove $1")
	result, ok := s.Expand("rep")
	if !ok {
		t.Fatal("alias with no args should still match")
	}
	// $1 should expand to empty string
	if result != "remove " {
		t.Errorf("unexpected result: %q", result)
	}
}

func TestDelete(t *testing.T) {
	s := New()
	s.Set("heal", "quaff blue")
	s.Delete("heal")
	_, ok := s.Expand("heal")
	if ok {
		t.Error("expected no match after delete")
	}
}

func TestSet_Overwrite(t *testing.T) {
	s := New()
	s.Set("heal", "quaff blue")
	s.Set("heal", "quaff red")
	result, _ := s.Expand("heal")
	if result != "quaff red" {
		t.Errorf("expected overwritten body, got %q", result)
	}
	if len(s.All()) != 1 {
		t.Errorf("expected 1 alias after overwrite, got %d", len(s.All()))
	}
}
