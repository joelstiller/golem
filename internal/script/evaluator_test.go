package script

import (
	"fmt"
	"strings"
	"testing"
)

// richMockEnv tracks state for commands that read back stored data.
type richMockEnv struct {
	sent        []string
	sentRaw     []string
	echoed      []string
	belled      []string
	vars        map[string]string
	lists       map[string][]string
	listPrio    map[string][]int
	aliases     map[string]string
	triggers    map[string]string
	highlights  map[string]string
	binds       map[string]string
	delays      []float64
	timers      map[string]float64
	removedTimers []string
	repeatEnter bool
	gag         bool
	trace       bool
	gmcpCalls   []string
	pathCmds    []string
	pathPos     int
	pathTotal   int
	pathEnd     string
	readFiles   []string
	appendFiles []string
}

func newRichEnv() *richMockEnv {
	return &richMockEnv{
		vars:       make(map[string]string),
		lists:      make(map[string][]string),
		aliases:    make(map[string]string),
		triggers:   make(map[string]string),
		highlights: make(map[string]string),
		binds:      make(map[string]string),
		timers:     make(map[string]float64),
	}
}

func (m *richMockEnv) Send(text string) error          { m.sent = append(m.sent, text); return nil }
func (m *richMockEnv) SendRaw(text string) error       { m.sentRaw = append(m.sentRaw, text); return nil }
func (m *richMockEnv) Echo(text string)                { m.echoed = append(m.echoed, text) }
func (m *richMockEnv) Bell(sound string)               { m.belled = append(m.belled, sound) }
func (m *richMockEnv) SetVariable(k, v string)         { m.vars[k] = v }
func (m *richMockEnv) GetVariable(k string) (string, bool) {
	v, ok := m.vars[k]
	return v, ok
}
func (m *richMockEnv) ExpandVars(s string) string { return s }
func (m *richMockEnv) ExpandAlias(input string) (string, bool) {
	if body, ok := m.aliases[input]; ok {
		return body, true
	}
	return "", false
}
func (m *richMockEnv) AddAlias(pattern, body string)   { m.aliases[pattern] = body }
func (m *richMockEnv) RemoveAlias(pattern string)      { delete(m.aliases, pattern) }
func (m *richMockEnv) AddTrigger(pattern, action string, priority int) error {
	m.triggers[pattern] = action
	return nil
}
func (m *richMockEnv) AddRawTrigger(pattern, action string, priority int) error {
	m.triggers["raw:"+pattern] = action
	return nil
}
func (m *richMockEnv) RemoveTrigger(pattern string) { delete(m.triggers, pattern) }
func (m *richMockEnv) CreateList(name string)        { m.lists[name] = []string{} }
func (m *richMockEnv) ListAdd(name, value string)    { m.ListAddPriority(name, value, 1) }
func (m *richMockEnv) ListAddPriority(name, value string, priority int) {
	if m.listPrio == nil {
		m.listPrio = map[string][]int{}
	}
	// Lists seeded directly by a test have no priorities yet: treat as 1.
	for len(m.listPrio[name]) < len(m.lists[name]) {
		m.listPrio[name] = append(m.listPrio[name], 1)
	}
	at := len(m.lists[name])
	for i, p := range m.listPrio[name] {
		if p < priority {
			at = i
			break
		}
	}
	m.lists[name] = append(m.lists[name][:at], append([]string{value}, m.lists[name][at:]...)...)
	m.listPrio[name] = append(m.listPrio[name][:at], append([]int{priority}, m.listPrio[name][at:]...)...)
}
func (m *richMockEnv) ListPop(name string) (string, bool) {
	if len(m.lists[name]) == 0 {
		return "", false
	}
	v := m.lists[name][0]
	m.lists[name] = m.lists[name][1:]
	if len(m.listPrio[name]) > 0 {
		m.listPrio[name] = m.listPrio[name][1:]
	}
	return v, true
}
func (m *richMockEnv) ListPriorities(name string) []int {
	out := make([]int, len(m.lists[name]))
	for i := range out {
		out[i] = 1
		if i < len(m.listPrio[name]) {
			out[i] = m.listPrio[name][i]
		}
	}
	return out
}
func (m *richMockEnv) ListRemove(name, value string) {
	for i, v := range m.lists[name] {
		if v == value {
			m.lists[name] = append(m.lists[name][:i], m.lists[name][i+1:]...)
			if i < len(m.listPrio[name]) {
				m.listPrio[name] = append(m.listPrio[name][:i], m.listPrio[name][i+1:]...)
			}
			return
		}
	}
}
func (m *richMockEnv) ListClear(name string)          { m.lists[name] = []string{} }
func (m *richMockEnv) ListSize(name string) int       { return len(m.lists[name]) }
func (m *richMockEnv) ListItems(name string) []string {
	src := m.lists[name]
	out := make([]string, len(src))
	copy(out, src)
	return out
}
func (m *richMockEnv) AddDelay(seconds float64, action string) { m.delays = append(m.delays, seconds) }
func (m *richMockEnv) AddTimer(name, action string, intervalSecs float64) {
	m.timers[name] = intervalSecs
}
func (m *richMockEnv) RemoveTimer(name string) { m.removedTimers = append(m.removedTimers, name) }
func (m *richMockEnv) ReadFile(path string) error {
	m.readFiles = append(m.readFiles, path)
	return nil
}
func (m *richMockEnv) AppendFile(path, text string) error {
	m.appendFiles = append(m.appendFiles, path+":"+text)
	return nil
}
func (m *richMockEnv) AddHighlight(pattern, color string) error {
	m.highlights[pattern] = color
	return nil
}
func (m *richMockEnv) RemoveHighlight(pattern string) { delete(m.highlights, pattern) }
func (m *richMockEnv) ListAliases() string            { return fmt.Sprintf("%v", m.aliases) }
func (m *richMockEnv) ListTriggers() string           { return fmt.Sprintf("%v", m.triggers) }
func (m *richMockEnv) ListVariables() string          { return fmt.Sprintf("%v", m.vars) }
func (m *richMockEnv) ListHighlights() string         { return fmt.Sprintf("%v", m.highlights) }
func (m *richMockEnv) AddBind(key, action string) error {
	m.binds[key] = action
	return nil
}
func (m *richMockEnv) RemoveBind(key string) { delete(m.binds, key) }
func (m *richMockEnv) ListBinds() string     { return fmt.Sprintf("%v", m.binds) }
func (m *richMockEnv) PathLoad(cmds []string) {
	m.pathCmds = cmds
	m.pathTotal = len(cmds)
	m.pathPos = 0
}
func (m *richMockEnv) PathWalk() error {
	if m.pathPos < m.pathTotal {
		m.Send(m.pathCmds[m.pathPos])
		m.pathPos++
	}
	return nil
}
func (m *richMockEnv) PathBack(n int) int {
	if n > m.pathPos {
		n = m.pathPos
	}
	m.pathPos -= n
	return n
}
func (m *richMockEnv) PathReset()            { m.pathPos = 0 }
func (m *richMockEnv) PathClear()            { m.pathCmds = nil; m.pathTotal = 0; m.pathPos = 0 }
func (m *richMockEnv) PathOnEnd(action string) { m.pathEnd = action }
func (m *richMockEnv) PathStatus() (int, int)  { return m.pathPos, m.pathTotal }
func (m *richMockEnv) SetGag(on bool)          { m.gag = on }
func (m *richMockEnv) SetRepeatEnter(on bool)  { m.repeatEnter = on }
func (m *richMockEnv) SetTrace(on bool)        { m.trace = on }
func (m *richMockEnv) SetGMCP(on bool) error   { m.gmcpCalls = append(m.gmcpCalls, map[bool]string{true: "on", false: "off"}[on]); return nil }
func (m *richMockEnv) SetGMCPShow(on bool)     { m.gmcpCalls = append(m.gmcpCalls, map[bool]string{true: "show", false: "hide"}[on]) }
func (m *richMockEnv) SetBars(mode string) error {
	if mode != "off" && mode != "me" && mode != "group" {
		return fmt.Errorf("bars: bad mode %q", mode)
	}
	m.gmcpCalls = append(m.gmcpCalls, "bars "+mode)
	return nil
}
func (m *richMockEnv) BarsMode() string { return "me" }

// ── Evaluator.Run ─────────────────────────────────────────────────────────────

func TestRun_Empty(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.Run("", env)
	if len(env.sent) != 1 || env.sent[0] != "" {
		t.Errorf("empty input should send empty string, got %v", env.sent)
	}
}

func TestRun_PlainInput(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.Run("north", env)
	if len(env.sent) != 1 || env.sent[0] != "north" {
		t.Errorf("expected 'north' sent, got %v", env.sent)
	}
}

func TestRun_AtPrefix(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.Run("@echo hello", env)
	if len(env.echoed) == 0 || env.echoed[0] != "hello" {
		t.Errorf("expected 'hello' echoed, got %v", env.echoed)
	}
}

func TestRun_HashRepeat(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.Run("#3 north", env)
	if len(env.sent) != 3 {
		t.Errorf("expected 3 sends, got %d", len(env.sent))
	}
}

func TestRun_HashRepeat_NoCount(t *testing.T) {
	// "#abc north" is not a repeat — sent as plain text
	env := newRichEnv()
	e := NewEvaluator()
	e.Run("#abc north", env)
	if len(env.sent) != 1 || env.sent[0] != "#abc north" {
		t.Errorf("non-numeric # should be sent as-is, got %v", env.sent)
	}
}

func TestRun_SemicolonSeparated(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.Run("north; south; east", env)
	if len(env.sent) != 3 {
		t.Errorf("expected 3 sends, got %d: %v", len(env.sent), env.sent)
	}
}

func TestRun_BacktickLiteral(t *testing.T) {
	env := newRichEnv()
	env.vars["foo"] = "bar"
	e := NewEvaluator()
	e.Run("`say hi; there $foo", env)
	// Raw send: no semicolon split, no var expansion, exact text after the backtick.
	if len(env.sentRaw) != 1 || env.sentRaw[0] != "say hi; there $foo" {
		t.Errorf("expected one raw send 'say hi; there $foo', got %v", env.sentRaw)
	}
	if len(env.sent) != 0 {
		t.Errorf("backtick line should not go through normal Send, got %v", env.sent)
	}
}

func TestRunAction_BreakSuppressed(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunAction("break", env)
	if err != nil {
		t.Errorf("RunAction should suppress errBreak, got %v", err)
	}
}

// ── cmdVar ────────────────────────────────────────────────────────────────────

func TestVar_Set(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("var hp 100", env)
	if env.vars["hp"] != "100" {
		t.Errorf("expected hp=100, got %q", env.vars["hp"])
	}
}

func TestVar_SetWithEquals(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("var hp = 200", env)
	if env.vars["hp"] != "200" {
		t.Errorf("expected hp=200, got %q", env.vars["hp"])
	}
}

func TestVar_SetWithBlock(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("var name { hello world }", env)
	if env.vars["name"] != "hello world" {
		t.Errorf("expected 'hello world', got %q", env.vars["name"])
	}
}

func TestVar_Show_Set(t *testing.T) {
	env := newRichEnv()
	env.vars["hp"] = "50"
	e := NewEvaluator()
	e.RunBlock("var hp", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo output for var show")
	}
}

func TestVar_Show_NotSet(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("var unknown", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo output for unset var")
	}
}

func TestVar_ListAll(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("var", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo output for var list")
	}
}

func TestVar_MissingName(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	// "variable" alias
	err := e.RunBlock("variable", env)
	// no name but no toks — will call ListVariables
	_ = err
}

// ── cmdIf ─────────────────────────────────────────────────────────────────────

func TestIf_TrueBranch(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("if 1 { echo yes }", env)
	if len(env.echoed) == 0 || env.echoed[0] != "yes" {
		t.Errorf("expected yes echoed, got %v", env.echoed)
	}
}

func TestIf_FalseBranch(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("if 0 { echo yes }", env)
	if len(env.echoed) != 0 {
		t.Errorf("expected no echo for false condition, got %v", env.echoed)
	}
}

func TestIf_Else(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("if 0 { echo yes } else { echo no }", env)
	if len(env.echoed) == 0 || env.echoed[0] != "no" {
		t.Errorf("expected no echoed, got %v", env.echoed)
	}
}

func TestIf_NumericComparison(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("if 5 > 3 { echo big }", env)
	if len(env.echoed) == 0 || env.echoed[0] != "big" {
		t.Errorf("expected big echoed, got %v", env.echoed)
	}
}

func TestIf_MissingCondition(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	// bare "if" with no tokens → missing condition error
	err := e.RunBlock("if", env)
	if err == nil {
		t.Error("expected error for if with no condition")
	}
}

func TestIf_MissingBody(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	// condition with no body block → missing { body } error
	err := e.RunBlock("if 1 == 1", env)
	if err == nil {
		t.Error("expected error for if with no body block")
	}
}

// ── cmdEcho ───────────────────────────────────────────────────────────────────

func TestEcho_PlainText(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("echo hello world", env)
	if len(env.echoed) == 0 || env.echoed[0] != "hello world" {
		t.Errorf("expected 'hello world' echoed, got %v", env.echoed)
	}
}

// ── cmdSend ───────────────────────────────────────────────────────────────────

func TestSend_PlainText(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("send north", env)
	if len(env.sent) == 0 || env.sent[0] != "north" {
		t.Errorf("expected 'north' sent, got %v", env.sent)
	}
}

func TestSend_Block(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("send { go north }", env)
	if len(env.sent) == 0 || env.sent[0] != "go north" {
		t.Errorf("expected 'go north' sent, got %v", env.sent)
	}
}

// ── cmdAlias ──────────────────────────────────────────────────────────────────

func TestAlias_Define(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("alias n { north }", env)
	if env.aliases["n"] != "north" {
		t.Errorf("expected alias n=north, got %q", env.aliases["n"])
	}
}

func TestAlias_List(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("alias", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for alias list")
	}
}

func TestAlias_MissingName(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("alias { body }", env)
	if err == nil {
		t.Error("expected error for alias with no name")
	}
}

func TestUnalias(t *testing.T) {
	env := newRichEnv()
	env.aliases["n"] = "north"
	e := NewEvaluator()
	e.RunBlock("unalias n", env)
	if _, ok := env.aliases["n"]; ok {
		t.Error("expected alias to be removed")
	}
}

func TestUnalias_MissingName(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("unalias", env)
	if err == nil {
		t.Error("expected error for unalias with no name")
	}
}

// ── cmdTrigger ────────────────────────────────────────────────────────────────

func TestTrigger_Define(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("trigger { You see * } { echo match }", env)
	if _, ok := env.triggers["You see *"]; !ok {
		t.Errorf("expected trigger to be added, triggers=%v", env.triggers)
	}
}

func TestTrigger_List(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("trigger", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for trigger list")
	}
}

func TestTrigger_MissingBody(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("trigger { pattern }", env)
	if err == nil {
		t.Error("expected error for trigger with only one block")
	}
}

func TestTrigger_Regex(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("trigger regex { ^You see } { echo match }", env)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := env.triggers["raw:^You see"]; !ok {
		t.Errorf("expected raw trigger, triggers=%v", env.triggers)
	}
}

func TestUntrigger_ByBlock(t *testing.T) {
	env := newRichEnv()
	env.triggers["pattern"] = "body"
	e := NewEvaluator()
	e.RunBlock("untrigger { pattern }", env)
	if _, ok := env.triggers["pattern"]; ok {
		t.Error("expected trigger to be removed")
	}
}

func TestUntrigger_MissingPattern(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("untrigger", env)
	if err == nil {
		t.Error("expected error for untrigger with no pattern")
	}
}

// ── cmdList ───────────────────────────────────────────────────────────────────

func TestList_Create(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("list items create", env)
	if _, ok := env.lists["items"]; !ok {
		t.Error("expected list to be created")
	}
}

func TestList_Add(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("list items create", env)
	e.RunBlock("list items add { sword }", env)
	if len(env.lists["items"]) != 1 || env.lists["items"][0] != "sword" {
		t.Errorf("expected [sword], got %v", env.lists["items"])
	}
}

func TestList_Remove(t *testing.T) {
	env := newRichEnv()
	env.lists["items"] = []string{"sword", "shield"}
	e := NewEvaluator()
	e.RunBlock("list items remove { sword }", env)
	if len(env.lists["items"]) != 1 || env.lists["items"][0] != "shield" {
		t.Errorf("expected [shield], got %v", env.lists["items"])
	}
}

func TestList_Clear(t *testing.T) {
	env := newRichEnv()
	env.lists["items"] = []string{"sword", "shield"}
	e := NewEvaluator()
	e.RunBlock("list items clear", env)
	if len(env.lists["items"]) != 0 {
		t.Errorf("expected empty list, got %v", env.lists["items"])
	}
}

func TestList_Size_Echo(t *testing.T) {
	env := newRichEnv()
	env.lists["items"] = []string{"a", "b", "c"}
	e := NewEvaluator()
	e.RunBlock("list items size", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for list size")
	}
}

func TestList_Size_ToVar(t *testing.T) {
	env := newRichEnv()
	env.lists["items"] = []string{"a", "b"}
	e := NewEvaluator()
	e.RunBlock("list items size count", env)
	if env.vars["count"] != "2" {
		t.Errorf("expected count=2, got %q", env.vars["count"])
	}
}

func TestList_Show(t *testing.T) {
	env := newRichEnv()
	env.lists["items"] = []string{"a"}
	e := NewEvaluator()
	e.RunBlock("list items", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for list show")
	}
}

func TestList_UnknownOp(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("list items badop", env)
	if err == nil {
		t.Error("expected error for unknown list operation")
	}
}

func TestList_AddMissingValue(t *testing.T) {
	env := newRichEnv()
	env.lists["items"] = []string{}
	e := NewEvaluator()
	err := e.RunBlock("list items add", env)
	if err == nil {
		t.Error("expected error for list add without value")
	}
}

// ── cmdForeach ────────────────────────────────────────────────────────────────

func TestForeach_IteratesList(t *testing.T) {
	env := newRichEnv()
	env.lists["dirs"] = []string{"north", "south", "east"}
	e := NewEvaluator()
	e.RunBlock("foreach $dirs dir { echo dir }", env)
	if len(env.echoed) != 3 {
		t.Errorf("expected 3 echos, got %d", len(env.echoed))
	}
}

func TestForeach_Break(t *testing.T) {
	env := newRichEnv()
	env.lists["dirs"] = []string{"north", "south", "east"}
	e := NewEvaluator()
	e.RunBlock("foreach $dirs dir { break }", env)
	// break should stop after first iteration without error
}

func TestForeach_MissingArgs(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("foreach $dirs { body }", env)
	if err == nil {
		t.Error("expected error for foreach missing item var")
	}
}

// ── cmdBell ───────────────────────────────────────────────────────────────────

func TestBell_NoArg(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("bell", env)
	if len(env.belled) == 0 {
		t.Error("expected bell called")
	}
}

func TestBell_WithSound(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("bell chime", env)
	if len(env.belled) == 0 || env.belled[0] != "chime" {
		t.Errorf("expected chime, got %v", env.belled)
	}
}

// ── cmdDelay ──────────────────────────────────────────────────────────────────

func TestDelay_Registers(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("delay 1.5 { north }", env)
	if len(env.delays) == 0 || env.delays[0] != 1.5 {
		t.Errorf("expected delay 1.5, got %v", env.delays)
	}
}

func TestDelay_MissingArgs(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("delay", env)
	if err == nil {
		t.Error("expected error for delay with no args")
	}
}

func TestDelay_InvalidSeconds(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("delay abc { north }", env)
	if err == nil {
		t.Error("expected error for invalid seconds")
	}
}

// ── cmdTimer ──────────────────────────────────────────────────────────────────

func TestTimer_Define(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("timer mytimer { north } 5", env)
	if env.timers["mytimer"] != 5 {
		t.Errorf("expected timer interval 5, got %v", env.timers)
	}
}

func TestTimer_MissingArgs(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("timer mytimer { north }", env)
	if err == nil {
		t.Error("expected error for timer missing seconds")
	}
}

func TestUntimer(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("untimer mytimer", env)
	if len(env.removedTimers) == 0 || env.removedTimers[0] != "mytimer" {
		t.Errorf("expected mytimer removed, got %v", env.removedTimers)
	}
}

func TestUntimer_MissingName(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("untimer", env)
	if err == nil {
		t.Error("expected error for untimer with no name")
	}
}

// ── cmdRead ───────────────────────────────────────────────────────────────────

func TestRead_CallsEnv(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("read myfile.gs", env)
	if len(env.readFiles) == 0 || env.readFiles[0] != "myfile.gs" {
		t.Errorf("expected myfile.gs read, got %v", env.readFiles)
	}
}

func TestRead_MissingFilename(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("read", env)
	if err == nil {
		t.Error("expected error for read with no filename")
	}
}

// ── cmdShow ───────────────────────────────────────────────────────────────────

func TestShow_All(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("show", env)
	// should echo aliases, triggers, vars, highlights, binds
	if len(env.echoed) < 5 {
		t.Errorf("expected at least 5 echoes for show all, got %d", len(env.echoed))
	}
}

func TestShow_Aliases(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("show aliases", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for show aliases")
	}
}

func TestShow_Triggers(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("show triggers", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for show triggers")
	}
}

func TestShow_Variables(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("show vars", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for show vars")
	}
}

func TestShow_Highlights(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("show highlights", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for show highlights")
	}
}

func TestShow_Binds(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("show binds", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for show binds")
	}
}

// ── cmdGag / cmdTrace ─────────────────────────────────────────────────────────

func TestGag_On(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("gag on", env)
	if !env.gag {
		t.Error("expected gag=true")
	}
}

func TestGag_Off(t *testing.T) {
	env := newRichEnv()
	env.gag = true
	e := NewEvaluator()
	e.RunBlock("gag off", env)
	if env.gag {
		t.Error("expected gag=false")
	}
}

func TestGag_Invalid(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("gag maybe", env)
	if err == nil {
		t.Error("expected error for gag with invalid arg")
	}
}

func TestGag_MissingArg(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("gag", env)
	if err == nil {
		t.Error("expected error for gag with no arg")
	}
}

func TestTrace_On(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("trace on", env)
	if !env.trace {
		t.Error("expected trace=true")
	}
}

func TestTrace_Off(t *testing.T) {
	env := newRichEnv()
	env.trace = true
	e := NewEvaluator()
	e.RunBlock("trace off", env)
	if env.trace {
		t.Error("expected trace=false")
	}
}

func TestTrace_Invalid(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("trace maybe", env)
	if err == nil {
		t.Error("expected error for trace with invalid arg")
	}
}

// ── cmdBind / cmdUnbind ───────────────────────────────────────────────────────

func TestBind_Define(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("bind kp1 { north }", env)
	if env.binds["kp1"] != "north" {
		t.Errorf("expected bind kp1=north, got %v", env.binds)
	}
}

func TestBind_List(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("bind", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for bind list")
	}
}

func TestBind_ShowKey(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("bind kp1", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for bind show key")
	}
}

func TestUnbind(t *testing.T) {
	env := newRichEnv()
	env.binds["kp1"] = "north"
	e := NewEvaluator()
	e.RunBlock("unbind kp1", env)
	if _, ok := env.binds["kp1"]; ok {
		t.Error("expected bind to be removed")
	}
}

func TestUnbind_MissingKey(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("unbind", env)
	if err == nil {
		t.Error("expected error for unbind with no key")
	}
}

// ── cmdHighlight / cmdUnhighlight ─────────────────────────────────────────────

func TestHighlight_Define(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("highlight { red } { You * }", env)
	if env.highlights["You *"] != "red" {
		t.Errorf("expected highlight You *=red, got %v", env.highlights)
	}
}

func TestHighlight_MissingArgs(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("highlight { red }", env)
	if err == nil {
		t.Error("expected error for highlight with only one block")
	}
}

func TestUnhighlight_ByBlock(t *testing.T) {
	env := newRichEnv()
	env.highlights["You *"] = "red"
	e := NewEvaluator()
	e.RunBlock("unhighlight { You * }", env)
	if _, ok := env.highlights["You *"]; ok {
		t.Error("expected highlight to be removed")
	}
}

func TestUnhighlight_ByWord(t *testing.T) {
	env := newRichEnv()
	env.highlights["pattern"] = "red"
	e := NewEvaluator()
	e.RunBlock("unhighlight pattern", env)
	if _, ok := env.highlights["pattern"]; ok {
		t.Error("expected highlight to be removed")
	}
}

func TestUnhighlight_MissingPattern(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("unhighlight", env)
	if err == nil {
		t.Error("expected error for unhighlight with no pattern")
	}
}

// ── cmdRepeat enter ───────────────────────────────────────────────────────────

func TestRepeat_Enter_On(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("repeat enter on", env)
	if !env.repeatEnter {
		t.Error("expected repeatEnter=true")
	}
}

func TestRepeat_Enter_Off(t *testing.T) {
	env := newRichEnv()
	env.repeatEnter = true
	e := NewEvaluator()
	e.RunBlock("repeat enter off", env)
	if env.repeatEnter {
		t.Error("expected repeatEnter=false")
	}
}

func TestRepeat_Enter_MissingArg(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("repeat enter", env)
	if err == nil {
		t.Error("expected error for repeat enter with no arg")
	}
}

func TestRepeat_Enter_Invalid(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("repeat enter maybe", env)
	if err == nil {
		t.Error("expected error for repeat enter with invalid arg")
	}
}

// ── cmdPath ───────────────────────────────────────────────────────────────────

func TestPath_Load(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("path load { north;south;east }", env)
	if len(env.pathCmds) != 3 {
		t.Errorf("expected 3 path commands, got %d: %v", len(env.pathCmds), env.pathCmds)
	}
}

func TestPath_Walk(t *testing.T) {
	env := newRichEnv()
	env.pathCmds = []string{"north", "south"}
	env.pathTotal = 2
	e := NewEvaluator()
	e.RunBlock("path walk", env)
	if len(env.sent) == 0 || env.sent[0] != "north" {
		t.Errorf("expected north sent, got %v", env.sent)
	}
}

func TestPath_Reset(t *testing.T) {
	env := newRichEnv()
	env.pathPos = 5
	e := NewEvaluator()
	e.RunBlock("path reset", env)
	if env.pathPos != 0 {
		t.Errorf("expected pathPos=0, got %d", env.pathPos)
	}
}

func TestPath_Clear(t *testing.T) {
	env := newRichEnv()
	env.pathCmds = []string{"north"}
	e := NewEvaluator()
	e.RunBlock("path clear", env)
	if len(env.pathCmds) != 0 {
		t.Error("expected path cleared")
	}
}

func TestPath_OnEnd(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("path onend { echo done }", env)
	if env.pathEnd != "echo done" {
		t.Errorf("expected pathEnd='echo done', got %q", env.pathEnd)
	}
}

func TestPath_Status(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("path", env)
	if len(env.echoed) == 0 {
		t.Error("expected echo for path status")
	}
}

func TestPath_UnknownSubcmd(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("path badcmd", env)
	if err == nil {
		t.Error("expected error for unknown path subcommand")
	}
}

// ── cmdMath (extended) ────────────────────────────────────────────────────────

func TestMath_SetVar(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("math result = 3 + 4", env)
	if env.vars["result"] != "7" {
		t.Errorf("expected result=7, got %q", env.vars["result"])
	}
}

func TestMath_DecimalResult(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("math result = 1 / 3", env)
	if env.vars["result"] == "" || env.vars["result"] == "0" {
		t.Errorf("expected fractional result, got %q", env.vars["result"])
	}
}

func TestMath_MissingArgs(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("math x", env)
	if err == nil {
		t.Error("expected error for math with missing expression")
	}
}

func TestEvalMath_CommaNumbers(t *testing.T) {
	result, err := evalMath("1,000 + 2,500")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != 3500 {
		t.Errorf("expected 3500, got %v", result)
	}
}

func TestEvalMath_Round(t *testing.T) {
	result, err := evalMath("round(3.7)")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != 4 {
		t.Errorf("expected 4, got %v", result)
	}
}

func TestEvalMath_Floor(t *testing.T) {
	result, err := evalMath("floor(3.9)")
	if err != nil || result != 3 {
		t.Errorf("floor(3.9) = %v err=%v", result, err)
	}
}

func TestEvalMath_Ceil(t *testing.T) {
	result, err := evalMath("ceil(3.1)")
	if err != nil || result != 4 {
		t.Errorf("ceil(3.1) = %v err=%v", result, err)
	}
}

func TestEvalMath_ModuloByZero(t *testing.T) {
	_, err := evalMath("5 % 0")
	if err == nil {
		t.Error("expected error for modulo by zero")
	}
}

func TestEvalMath_EmptyExpr(t *testing.T) {
	_, err := evalMath("")
	if err == nil {
		t.Error("expected error for empty expression")
	}
}

// ── cmdAppendFile ─────────────────────────────────────────────────────────────

func TestAppendFile_CallsEnv(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("appendfile log.txt some text", env)
	if len(env.appendFiles) == 0 {
		t.Error("expected appendFile to be called")
	}
}

func TestAppendFile_MissingArgs(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	err := e.RunBlock("appendfile log.txt", env)
	if err == nil {
		t.Error("expected error for appendfile with only path")
	}
}

// ── BareBlock execution ───────────────────────────────────────────────────────

func TestBareBlock_Executes(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	// A bare block at statement level should execute its contents
	err := e.RunBlock("{ echo hello }", env)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(env.echoed) == 0 || env.echoed[0] != "hello" {
		t.Errorf("expected hello echoed, got %v", env.echoed)
	}
}

func (m *richMockEnv) WindowOpen(name string) error              { return nil }
func (m *richMockEnv) WindowClose(name string) error             { return nil }
func (m *richMockEnv) WindowWrite(name, text string) error       { return nil }
func (m *richMockEnv) CaptureLine(name string, keep bool) error  { return nil }
func (m *richMockEnv) ScriptFileExists(path string) (string, bool) { return path, true }
func (m *richMockEnv) Defined(kind, key string) (string, bool)   { return "", false }

func (m *richMockEnv) AddGMCPHandler(pkg, action string) { m.gmcpCalls = append(m.gmcpCalls, "add:"+pkg+":"+action) }
func (m *richMockEnv) RemoveGMCPHandler(pkg string)      { m.gmcpCalls = append(m.gmcpCalls, "remove:"+pkg) }
func (m *richMockEnv) ListGMCPHandlers() string          { return "" }

// ── gmcp ──────────────────────────────────────────────────────────────────────

func TestGmcp_Subcommands(t *testing.T) {
	env := newRichEnv()
	if err := NewEvaluator().RunBlock("gmcp on\ngmcp OFF\ngmcp show\ngmcp hide", env); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(env.gmcpCalls, " "); got != "on off show hide" {
		t.Errorf("got calls %q, want %q", got, "on off show hide")
	}
}

func TestGmcp_BadUsage(t *testing.T) {
	for _, src := range []string{"gmcp", "gmcp maybe", "gmcp on off"} {
		env := newRichEnv()
		if err := NewEvaluator().RunBlock(src, env); err == nil {
			t.Errorf("%q: expected a usage error", src)
		}
		if len(env.gmcpCalls) != 0 {
			t.Errorf("%q: unexpectedly changed GMCP: %v", src, env.gmcpCalls)
		}
	}
}

func TestGmcp_HandlerDefinitionAndRemoval(t *testing.T) {
	env := newRichEnv()
	if err := NewEvaluator().RunBlock("gmcp Room.Info { echo $gmcp.name }\nungmcp Room.Info", env); err != nil {
		t.Fatal(err)
	}
	want := "add:Room.Info:echo $gmcp.name|remove:Room.Info"
	if got := strings.Join(env.gmcpCalls, "|"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, src := range []string{"gmcp { echo x }", "gmcp A B { echo x }", "gmcp A { x } { y }", "ungmcp"} {
		if err := NewEvaluator().RunBlock(src, newRichEnv()); err == nil {
			t.Errorf("%q: expected a usage error", src)
		}
	}
}

func TestList_AddWithPriority(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("list q add { rest }", env)
	e.RunBlock("list q add { heal } 99", env)
	e.RunBlock("list q add { shield } 5", env)
	e.RunBlock("list q add { haste } 5", env)
	got := fmt.Sprintf("%v", env.lists["q"])
	if got != "[heal shield haste rest]" {
		t.Errorf("got %s", got)
	}
}

func TestList_AddPriorityOutOfRange(t *testing.T) {
	for _, bad := range []string{"0", "100", "-3", "high"} {
		env := newRichEnv()
		e := NewEvaluator()
		if err := e.RunBlock("list q add { heal } "+bad, env); err == nil {
			t.Errorf("priority %q: expected an error", bad)
		}
		if len(env.lists["q"]) != 0 {
			t.Errorf("priority %q: nothing should be added, got %v", bad, env.lists["q"])
		}
	}
}

func TestList_AddUnbracedKeepsTrailingNumber(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("list q add north 2", env)
	if len(env.lists["q"]) != 1 || env.lists["q"][0] != "north 2" {
		t.Errorf("got %v", env.lists["q"])
	}
}

func TestList_Pop(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("list q add { rest }", env)
	e.RunBlock("list q add { heal } 9", env)
	e.RunBlock("list q pop next", env)
	if env.vars["next"] != "heal" {
		t.Errorf("first pop: %q", env.vars["next"])
	}
	e.RunBlock("list q pop next", env)
	if env.vars["next"] != "rest" {
		t.Errorf("second pop: %q", env.vars["next"])
	}
	e.RunBlock("list q pop next", env)
	if v, ok := env.vars["next"]; !ok || v != "" {
		t.Errorf("pop on empty should store an empty value, got %q (set=%v)", v, ok)
	}
}

func TestFormatList(t *testing.T) {
	if got := formatList([]string{"a", "b"}, []int{1, 1}); got != "[a b]" {
		t.Errorf("plain list: %s", got)
	}
	if got := formatList([]string{"a", "b"}, []int{9, 1}); got != "[a (9), b (1)]" {
		t.Errorf("priority list: %s", got)
	}
}

func TestPath_Back(t *testing.T) {
	env := newRichEnv()
	e := NewEvaluator()
	e.RunBlock("path load { n;e;s }", env)
	e.RunBlock("path walk", env)
	e.RunBlock("path walk", env)
	e.RunBlock("path back", env)
	if env.pathPos != 1 {
		t.Errorf("after path back: position %d, want 1", env.pathPos)
	}
	e.RunBlock("path walk", env)
	e.RunBlock("path walk", env)
	e.RunBlock("path back 2", env)
	if env.pathPos != 1 {
		t.Errorf("after path back 2: position %d, want 1", env.pathPos)
	}
	if err := e.RunBlock("path back lots", env); err == nil {
		t.Error("expected an error for a non-numeric count")
	}
}
