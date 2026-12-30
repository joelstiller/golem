package script

import (
	"testing"
)

// ── mock Env ──────────────────────────────────────────────────────────────

type mockEnv struct {
	sent []string
	vars map[string]string
}

func newMockEnv() *mockEnv { return &mockEnv{vars: map[string]string{}} }

func (m *mockEnv) Send(text string) error          { m.sent = append(m.sent, text); return nil }
func (m *mockEnv) SendRaw(text string) error       { m.sent = append(m.sent, text); return nil }
func (m *mockEnv) Echo(text string)                {}
func (m *mockEnv) Bell(sound string)               {}
func (m *mockEnv) SetVariable(k, v string)         { m.vars[k] = v }
func (m *mockEnv) GetVariable(k string) (string, bool) {
	v, ok := m.vars[k]
	return v, ok
}
func (m *mockEnv) ExpandVars(s string) string { return s }
func (m *mockEnv) ExpandAlias(input string) (string, bool) { return "", false }
func (m *mockEnv) AddAlias(pattern, body string)            {}
func (m *mockEnv) RemoveAlias(pattern string)               {}
func (m *mockEnv) AddTrigger(pattern, action string, priority int) error    { return nil }
func (m *mockEnv) AddRawTrigger(pattern, action string, priority int) error { return nil }
func (m *mockEnv) RemoveTrigger(pattern string)                             {}
func (m *mockEnv) CreateList(name string)                                {}
func (m *mockEnv) ListAdd(name, value string)                            {}
func (m *mockEnv) ListAddPriority(name, value string, priority int)      {}
func (m *mockEnv) ListPop(name string) (string, bool)                    { return "", false }
func (m *mockEnv) ListPriorities(name string) []int                      { return nil }
func (m *mockEnv) ListRemove(name, value string)                         {}
func (m *mockEnv) ListClear(name string)                                 {}
func (m *mockEnv) ListSize(name string) int                              { return 0 }
func (m *mockEnv) ListItems(name string) []string                        { return nil }
func (m *mockEnv) AddDelay(seconds float64, action string)               {}
func (m *mockEnv) AddTimer(name, action string, intervalSecs float64)    {}
func (m *mockEnv) RemoveTimer(name string)                               {}
func (m *mockEnv) ReadFile(path string) error                            { return nil }
func (m *mockEnv) AppendFile(path, text string) error                    { return nil }
func (m *mockEnv) AddHighlight(pattern, color string) error              { return nil }
func (m *mockEnv) RemoveHighlight(pattern string)                        {}
func (m *mockEnv) ListAliases() string                                   { return "" }
func (m *mockEnv) ListTriggers() string                                  { return "" }
func (m *mockEnv) ListVariables() string                                 { return "" }
func (m *mockEnv) ListHighlights() string                                { return "" }
func (m *mockEnv) AddBind(key, action string) error                      { return nil }
func (m *mockEnv) RemoveBind(key string)                                 {}
func (m *mockEnv) ListBinds() string                                     { return "" }
func (m *mockEnv) PathLoad(cmds []string)                                {}
func (m *mockEnv) PathWalk() error                                       { return nil }
func (m *mockEnv) PathBack(n int) int                                    { return 0 }
func (m *mockEnv) PathReset()                                            {}
func (m *mockEnv) PathClear()                                            {}
func (m *mockEnv) PathOnEnd(action string)                               {}
func (m *mockEnv) PathStatus() (int, int)                                { return 0, 0 }
func (m *mockEnv) SetGag(on bool)                                        {}
func (m *mockEnv) SetRepeatEnter(on bool)                                {}
func (m *mockEnv) SetTrace(on bool)                                      {}
func (m *mockEnv) SetGMCP(on bool) error                                 { return nil }
func (m *mockEnv) SetGMCPShow(on bool)                                   {}
func (m *mockEnv) SetBars(mode string) error                             { return nil }
func (m *mockEnv) BarsMode() string                                      { return "off" }
func (m *mockEnv) AddGMCPHandler(pkg, action string)                     {}
func (m *mockEnv) RemoveGMCPHandler(pkg string)                          {}
func (m *mockEnv) ListGMCPHandlers() string                              { return "" }

// ── repeat ────────────────────────────────────────────────────────────────

func TestRepeat_SendsNTimes(t *testing.T) {
	env := newMockEnv()
	e := NewEvaluator()
	if err := e.RunBlock("repeat 3 { o use horn }", env); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(env.sent) != 3 {
		t.Fatalf("expected 3 sends, got %d: %v", len(env.sent), env.sent)
	}
	for _, s := range env.sent {
		if s != "o use horn" {
			t.Errorf("expected 'o use horn', got %q", s)
		}
	}
}

func TestRepeat_ZeroTimes(t *testing.T) {
	env := newMockEnv()
	e := NewEvaluator()
	if err := e.RunBlock("repeat 0 { o use horn }", env); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(env.sent) != 0 {
		t.Errorf("expected 0 sends, got %d", len(env.sent))
	}
}

func TestRepeat_InvalidCount(t *testing.T) {
	env := newMockEnv()
	e := NewEvaluator()
	if err := e.RunBlock("repeat bad { o use horn }", env); err == nil {
		t.Error("expected error for non-integer count")
	}
}

func TestRepeat_MissingBlock(t *testing.T) {
	env := newMockEnv()
	e := NewEvaluator()
	if err := e.RunBlock("repeat 3", env); err == nil {
		t.Error("expected error for missing body block")
	}
}

// ── Math evaluator ────────────────────────────────────────────────────────

func TestEvalMath_Basic(t *testing.T) {
	cases := []struct {
		expr   string
		expect float64
	}{
		{"1 + 2", 3},
		{"10 - 4", 6},
		{"3 * 4", 12},
		{"10 / 4", 2.5},
		{"10 % 3", 1},
		{"2 + 3 * 4", 14},    // precedence
		{"(2 + 3) * 4", 20},  // parens
		{"-5 + 10", 5},       // unary minus
		{"100 / 10 / 2", 5},  // left-assoc
	}
	for _, c := range cases {
		got, err := evalMath(c.expr)
		if err != nil {
			t.Errorf("evalMath(%q) error: %v", c.expr, err)
			continue
		}
		if got != c.expect {
			t.Errorf("evalMath(%q) = %v, want %v", c.expr, got, c.expect)
		}
	}
}

func TestEvalMath_DivisionByZero(t *testing.T) {
	_, err := evalMath("5 / 0")
	if err == nil {
		t.Error("expected error for division by zero")
	}
}

func TestEvalMath_Invalid(t *testing.T) {
	_, err := evalMath("abc")
	if err == nil {
		t.Error("expected error for non-numeric input")
	}
}

// ── Condition evaluator ───────────────────────────────────────────────────

func TestEvalCond_Numeric(t *testing.T) {
	cases := []struct {
		cond   string
		expect bool
	}{
		{"5 == 5", true},
		{"5 == 6", false},
		{"5 != 6", true},
		{"5 < 10", true},
		{"10 < 5", false},
		{"10 > 5", true},
		{"5 > 10", false},
		{"5 <= 5", true},
		{"5 <= 4", false},
		{"5 >= 5", true},
		{"4 >= 5", false},
	}
	for _, c := range cases {
		got, err := evalCond(c.cond)
		if err != nil {
			t.Errorf("evalCond(%q) error: %v", c.cond, err)
			continue
		}
		if got != c.expect {
			t.Errorf("evalCond(%q) = %v, want %v", c.cond, got, c.expect)
		}
	}
}

func TestEvalCond_String(t *testing.T) {
	cases := []struct {
		cond   string
		expect bool
	}{
		{"hello == hello", true},
		{"hello == world", false},
		{"hello != world", true},
		{"hello != hello", false},
	}
	for _, c := range cases {
		got, err := evalCond(c.cond)
		if err != nil {
			t.Errorf("evalCond(%q) error: %v", c.cond, err)
			continue
		}
		if got != c.expect {
			t.Errorf("evalCond(%q) = %v, want %v", c.cond, got, c.expect)
		}
	}
}

func TestEvalCond_Truthy(t *testing.T) {
	truthy := []string{"1", "hello", "true"}
	falsy := []string{"0", "", "false"}
	for _, c := range truthy {
		got, _ := evalCond(c)
		if !got {
			t.Errorf("evalCond(%q) should be truthy", c)
		}
	}
	for _, c := range falsy {
		got, _ := evalCond(c)
		if got {
			t.Errorf("evalCond(%q) should be falsy", c)
		}
	}
}

func (m *mockEnv) WindowOpen(name string) error              { return nil }
func (m *mockEnv) WindowClose(name string) error             { return nil }
func (m *mockEnv) WindowWrite(name, text string) error       { return nil }
func (m *mockEnv) CaptureLine(name string, keep bool) error  { return nil }
func (m *mockEnv) ScriptFileExists(path string) (string, bool) { return path, true }
func (m *mockEnv) Defined(kind, key string) (string, bool)   { return "", false }
