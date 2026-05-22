package variable

import (
	"testing"
)

func TestSetGet(t *testing.T) {
	s := New()
	s.Set("x", "hello")
	v, ok := s.Get("x")
	if !ok || v != "hello" {
		t.Fatalf("expected hello got=%q ok=%v", v, ok)
	}
}

func TestGet_Missing(t *testing.T) {
	s := New()
	_, ok := s.Get("nope")
	if ok {
		t.Error("expected not found")
	}
}

func TestDelete(t *testing.T) {
	s := New()
	s.Set("x", "v")
	s.Delete("x")
	_, ok := s.Get("x")
	if ok {
		t.Error("expected deleted")
	}
}

func TestDelete_Missing(t *testing.T) {
	s := New()
	s.Delete("nope") // should not panic
}

func TestExpand_Dollar(t *testing.T) {
	s := New()
	s.Set("name", "world")
	got := s.Expand("hello $name!")
	if got != "hello world!" {
		t.Errorf("got %q", got)
	}
}

func TestExpand_Braces(t *testing.T) {
	s := New()
	s.Set("hp", "100")
	got := s.Expand("HP: ${hp}")
	if got != "HP: 100" {
		t.Errorf("got %q", got)
	}
}

func TestExpand_Undefined(t *testing.T) {
	s := New()
	got := s.Expand("$undefined")
	if got != "$undefined" {
		t.Errorf("expected unchanged, got %q", got)
	}
}

func TestExpand_NoVars(t *testing.T) {
	s := New()
	got := s.Expand("plain text")
	if got != "plain text" {
		t.Errorf("got %q", got)
	}
}

func TestExpand_Multiple(t *testing.T) {
	s := New()
	s.Set("a", "foo")
	s.Set("b", "bar")
	got := s.Expand("$a and $b")
	if got != "foo and bar" {
		t.Errorf("got %q", got)
	}
}

func TestAll_Snapshot(t *testing.T) {
	s := New()
	s.Set("a", "1")
	s.Set("b", "2")
	snap := s.All()
	s.Set("a", "changed")
	if snap["a"] != "1" {
		t.Error("All() snapshot should not reflect later mutations")
	}
	if snap["b"] != "2" {
		t.Error("expected b=2")
	}
}

func TestAll_Empty(t *testing.T) {
	s := New()
	snap := s.All()
	if len(snap) != 0 {
		t.Errorf("expected empty map, got %v", snap)
	}
}

// List tests

func TestList_CreateAndAdd(t *testing.T) {
	s := New()
	s.CreateList("mylist")
	s.ListAdd("mylist", "a")
	s.ListAdd("mylist", "b")
	if s.ListSize("mylist") != 2 {
		t.Errorf("expected size 2, got %d", s.ListSize("mylist"))
	}
}

func TestList_Items_IsCopy(t *testing.T) {
	s := New()
	s.CreateList("mylist")
	s.ListAdd("mylist", "a")
	items := s.ListItems("mylist")
	items[0] = "changed"
	if s.ListItems("mylist")[0] != "a" {
		t.Error("ListItems should return a copy")
	}
}

func TestList_Clear(t *testing.T) {
	s := New()
	s.CreateList("mylist")
	s.ListAdd("mylist", "a")
	s.ListClear("mylist")
	if s.ListSize("mylist") != 0 {
		t.Error("expected empty list after clear")
	}
}

func TestList_Remove_FirstOccurrence(t *testing.T) {
	s := New()
	s.CreateList("mylist")
	s.ListAdd("mylist", "a")
	s.ListAdd("mylist", "b")
	s.ListAdd("mylist", "a")
	s.ListRemove("mylist", "a")
	items := s.ListItems("mylist")
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d: %v", len(items), items)
	}
	if items[0] != "b" || items[1] != "a" {
		t.Errorf("unexpected items: %v", items)
	}
}

func TestList_Remove_NotFound(t *testing.T) {
	s := New()
	s.CreateList("mylist")
	s.ListAdd("mylist", "a")
	s.ListRemove("mylist", "nope") // should not panic
	if s.ListSize("mylist") != 1 {
		t.Error("size should still be 1")
	}
}

func TestList_Size_UnknownList(t *testing.T) {
	s := New()
	if s.ListSize("nope") != 0 {
		t.Error("unknown list should have size 0")
	}
}

func TestList_Items_UnknownList(t *testing.T) {
	s := New()
	items := s.ListItems("nope")
	if len(items) != 0 {
		t.Errorf("unknown list should return empty slice, got %v", items)
	}
}
