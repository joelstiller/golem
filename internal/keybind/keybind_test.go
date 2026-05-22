package keybind

import (
	"testing"
)

func TestSetGet(t *testing.T) {
	s := New()
	s.Set("kp1", "north")
	a, ok := s.Get("kp1")
	if !ok || a != "north" {
		t.Fatalf("expected north, got %q ok=%v", a, ok)
	}
}

func TestSet_CaseInsensitive(t *testing.T) {
	s := New()
	s.Set("KP1", "north")
	a, ok := s.Get("kp1")
	if !ok || a != "north" {
		t.Fatalf("case-insensitive get failed: %q ok=%v", a, ok)
	}
}

func TestSet_Overwrite(t *testing.T) {
	s := New()
	s.Set("kp1", "north")
	s.Set("kp1", "south")
	a, _ := s.Get("kp1")
	if a != "south" {
		t.Errorf("expected south, got %q", a)
	}
}

func TestGet_Missing(t *testing.T) {
	s := New()
	_, ok := s.Get("kp1")
	if ok {
		t.Error("expected not found")
	}
}

func TestGet_Normalized(t *testing.T) {
	s := New()
	s.Set("kp1", "north")
	a, ok := s.Get("  KP1  ")
	if !ok || a != "north" {
		t.Errorf("expected north with whitespace/case normalization, got %q ok=%v", a, ok)
	}
}

func TestDelete(t *testing.T) {
	s := New()
	s.Set("kp1", "north")
	s.Delete("kp1")
	_, ok := s.Get("kp1")
	if ok {
		t.Error("expected deleted")
	}
}

func TestDelete_Idempotent(t *testing.T) {
	s := New()
	s.Delete("kp1") // should not panic
}

func TestAll(t *testing.T) {
	s := New()
	s.Set("kp1", "north")
	s.Set("kp2", "south")
	all := s.All()
	if len(all) != 2 {
		t.Errorf("expected 2 binds, got %d", len(all))
	}
}

func TestAll_Empty(t *testing.T) {
	s := New()
	all := s.All()
	if len(all) != 0 {
		t.Errorf("expected empty, got %v", all)
	}
}

func TestValidKey_KnownKeys(t *testing.T) {
	keys := []string{
		"kp0", "kp1", "kp2", "kp3", "kp4", "kp5", "kp6", "kp7", "kp8", "kp9",
		"kp.", "kp+", "kp-", "kp*", "kp/", "kpenter",
		"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12",
		"home", "end", "ins", "del", "printscreen",
	}
	for _, k := range keys {
		if err := ValidKey(k); err != nil {
			t.Errorf("ValidKey(%q) returned unexpected error: %v", k, err)
		}
	}
}

func TestValidKey_AltLetter(t *testing.T) {
	for _, k := range []string{"alt+a", "alt+z", "alt+A", "alt+m"} {
		if err := ValidKey(k); err != nil {
			t.Errorf("ValidKey(%q) returned unexpected error: %v", k, err)
		}
	}
}

func TestValidKey_AltDigit(t *testing.T) {
	for _, k := range []string{"alt+0", "alt+9", "alt+5"} {
		if err := ValidKey(k); err != nil {
			t.Errorf("ValidKey(%q) returned unexpected error: %v", k, err)
		}
	}
}

func TestValidKey_AltBase(t *testing.T) {
	if err := ValidKey("alt+kp1"); err != nil {
		t.Errorf("ValidKey(alt+kp1) should be valid: %v", err)
	}
}

func TestValidKey_Invalid(t *testing.T) {
	invalid := []string{"z", "unknown", "ctrl+a", "alt+!", "alt+ "}
	for _, k := range invalid {
		if err := ValidKey(k); err == nil {
			t.Errorf("ValidKey(%q) should return error", k)
		}
	}
}

func TestValidKey_CaseInsensitive(t *testing.T) {
	if err := ValidKey("KP1"); err != nil {
		t.Errorf("ValidKey(KP1) should be valid: %v", err)
	}
	if err := ValidKey("ALT+A"); err != nil {
		t.Errorf("ValidKey(ALT+A) should be valid: %v", err)
	}
	if err := ValidKey("F12"); err != nil {
		t.Errorf("ValidKey(F12) should be valid: %v", err)
	}
}
