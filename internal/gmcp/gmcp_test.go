package gmcp

import (
	"encoding/json"
	"testing"
)

func TestDispatch_ExactMatch(t *testing.T) {
	var got string
	d := New(nil)
	d.Register("Char", func(pkg string, _ json.RawMessage) { got = pkg })
	d.Dispatch("Char", nil)
	if got != "Char" {
		t.Errorf("expected Char, got %q", got)
	}
}

func TestDispatch_PrefixMatch(t *testing.T) {
	var got string
	d := New(nil)
	d.Register("Char", func(pkg string, _ json.RawMessage) { got = pkg })
	d.Dispatch("Char.Vitals", nil)
	if got != "Char.Vitals" {
		t.Errorf("expected Char.Vitals, got %q", got)
	}
}

func TestDispatch_ExactMatchWinsOverPrefix(t *testing.T) {
	var got string
	d := New(nil)
	d.Register("Char", func(_ string, _ json.RawMessage) { got = "prefix" })
	d.Register("Char.Vitals", func(_ string, _ json.RawMessage) { got = "exact" })
	d.Dispatch("Char.Vitals", nil)
	if got != "exact" {
		t.Errorf("expected exact match to win, got %q", got)
	}
}

func TestDispatch_Fallback(t *testing.T) {
	var got string
	d := New(func(pkg string, _ json.RawMessage) { got = "fallback:" + pkg })
	d.Register("Room", func(pkg string, _ json.RawMessage) { got = pkg })
	d.Dispatch("Unknown.Package", nil)
	if got != "fallback:Unknown.Package" {
		t.Errorf("expected fallback, got %q", got)
	}
}

func TestDispatch_NoFallback(t *testing.T) {
	d := New(nil)
	d.Dispatch("Unknown.Package", nil) // should not panic
}

func TestDispatch_Payload(t *testing.T) {
	var payload json.RawMessage
	d := New(nil)
	d.Register("Char", func(_ string, p json.RawMessage) { payload = p })
	d.Dispatch("Char", []byte(`{"hp":100}`))
	if string(payload) != `{"hp":100}` {
		t.Errorf("expected payload, got %s", payload)
	}
}

func TestDispatch_NilPayload(t *testing.T) {
	var payload json.RawMessage
	called := false
	d := New(nil)
	d.Register("Char", func(_ string, p json.RawMessage) { payload = p; called = true })
	d.Dispatch("Char", nil)
	if !called {
		t.Error("handler should be called even with nil payload")
	}
	if payload != nil {
		t.Errorf("expected nil payload, got %v", payload)
	}
}

func TestDispatch_NoPrefixConfusion(t *testing.T) {
	// "Char2" should NOT match "Char" prefix handler (requires dot separator)
	called := false
	d := New(nil)
	d.Register("Char", func(_ string, _ json.RawMessage) { called = true })
	d.Dispatch("Char2", nil)
	if called {
		t.Error("Char2 should not match Char prefix handler")
	}
}

func TestRegister_Overwrite(t *testing.T) {
	var got string
	d := New(nil)
	d.Register("Char", func(_ string, _ json.RawMessage) { got = "first" })
	d.Register("Char", func(_ string, _ json.RawMessage) { got = "second" })
	d.Dispatch("Char", nil)
	if got != "second" {
		t.Errorf("expected second handler to win, got %q", got)
	}
}
