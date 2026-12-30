package session

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golem/internal/mapper"
	"golem/internal/telnet"
)

// newTestSession creates a Session with nil conn/mapper for unit testing methods
// that don't touch the network.
func newTestSession() (*Session, *[]string) {
	var out []string
	s := New(nil, func(text string) { out = append(out, text) }, nil)
	return s, &out
}

// newFullSession creates a Session with a real (empty) mapper for tests that
// exercise processLine / handleLine with a mapper attached.
func newFullSession() (*Session, *[]string) {
	var out []string
	tmp := os.TempDir()
	m := mapper.New(tmp + "/golem-test-map.json")
	s := New(nil, func(text string) { out = append(out, text) }, m)
	return s, &out
}

// ── stripANSI ─────────────────────────────────────────────────────────────────

func TestStripANSI_Plain(t *testing.T) {
	got := stripANSI("hello world")
	if got != "hello world" {
		t.Errorf("got %q", got)
	}
}

func TestStripANSI_Color(t *testing.T) {
	got := stripANSI("\x1b[31mred\x1b[0m text")
	if got != "red text" {
		t.Errorf("got %q", got)
	}
}

func TestStripANSI_Multiple(t *testing.T) {
	got := stripANSI("\x1b[1m\x1b[32mbold green\x1b[0m")
	if got != "bold green" {
		t.Errorf("got %q", got)
	}
}

func TestStripANSI_Empty(t *testing.T) {
	got := stripANSI("")
	if got != "" {
		t.Errorf("got %q", got)
	}
}

// ── expandFastwalk ────────────────────────────────────────────────────────────

func TestExpandFastwalk_NoNumbers(t *testing.T) {
	got := expandFastwalk("north")
	if got != nil {
		t.Errorf("plain direction should not expand, got %v", got)
	}
}

func TestExpandFastwalk_WithCount(t *testing.T) {
	got := expandFastwalk("3n")
	if len(got) != 3 {
		t.Fatalf("expected 3 directions, got %v", got)
	}
	for _, d := range got {
		if d != "n" {
			t.Errorf("expected n, got %q", d)
		}
	}
}

func TestExpandFastwalk_Mixed(t *testing.T) {
	got := expandFastwalk("2ne")
	if len(got) != 3 {
		t.Fatalf("expected 3 (n n e), got %v", got)
	}
}

func TestExpandFastwalk_Single(t *testing.T) {
	got := expandFastwalk("1s")
	if len(got) != 1 || got[0] != "s" {
		t.Errorf("expected [s], got %v", got)
	}
}

func TestExpandFastwalk_InvalidChars(t *testing.T) {
	got := expandFastwalk("3x") // x is not a valid direction
	if got != nil {
		t.Errorf("invalid direction should return nil, got %v", got)
	}
}

func TestExpandFastwalk_CaseInsensitive(t *testing.T) {
	got := expandFastwalk("2N")
	if len(got) != 2 {
		t.Fatalf("expected 2 directions, got %v", got)
	}
}

// ── expandHome ────────────────────────────────────────────────────────────────

func TestExpandHome_NoTilde(t *testing.T) {
	got := expandHome("/absolute/path")
	if got != "/absolute/path" {
		t.Errorf("got %q", got)
	}
}

func TestExpandHome_WithTilde(t *testing.T) {
	got := expandHome("~/scripts/file.gs")
	if got == "~/scripts/file.gs" {
		t.Error("tilde should be expanded")
	}
	if strings.HasPrefix(got, "~/") {
		t.Errorf("expected tilde expansion, still has ~/, got %q", got)
	}
}

func TestExpandHome_TildeOnly(t *testing.T) {
	got := expandHome("~")
	// ~ alone should expand to home dir (empty path suffix)
	if got == "~" {
		// if UserHomeDir fails this may be unchanged, acceptable
		t.Log("tilde-only stayed as ~, UserHomeDir may have failed")
	}
}

// ── resolveScriptPath ─────────────────────────────────────────────────────────

func TestResolveScriptPath_Absolute(t *testing.T) {
	import_path := `C:\foo\path.gs`
	if filepath.Separator == '/' {
		import_path = "/foo/path.gs" // a drive-letter path is not absolute off Windows
	}
	got := resolveScriptPath(import_path)
	if got != import_path {
		t.Errorf("absolute path should be unchanged, got %q", got)
	}
}

func TestResolveScriptPath_Tilde(t *testing.T) {
	got := resolveScriptPath("~/scripts/file.gs")
	if strings.HasPrefix(got, "~/") {
		t.Errorf("tilde should be expanded, got %q", got)
	}
}

func TestResolveScriptPath_Relative(t *testing.T) {
	got := resolveScriptPath("startup.gs")
	if got == "startup.gs" {
		t.Error("relative path should be resolved to scripts/ folder")
	}
	if !strings.HasSuffix(got, "startup.gs") {
		t.Errorf("relative path should end with filename, got %q", got)
	}
}

// ── Session variable/alias/trigger methods ────────────────────────────────────

func TestSession_SetGetVariable(t *testing.T) {
	s, _ := newTestSession()
	s.SetVariable("hp", "100")
	v, ok := s.GetVariable("hp")
	if !ok || v != "100" {
		t.Errorf("expected hp=100, got %q ok=%v", v, ok)
	}
}

func TestSession_ExpandVars(t *testing.T) {
	s, _ := newTestSession()
	s.SetVariable("name", "world")
	got := s.ExpandVars("hello $name")
	if got != "hello world" {
		t.Errorf("got %q", got)
	}
}

func TestSession_AddRemoveAlias(t *testing.T) {
	s, _ := newTestSession()
	s.AddAlias("n", "north")
	_, ok := s.ExpandAlias("n")
	if !ok {
		t.Error("expected alias n to exist")
	}
	s.RemoveAlias("n")
	_, ok = s.ExpandAlias("n")
	if ok {
		t.Error("expected alias n to be removed")
	}
}

func TestSession_ListAliases_None(t *testing.T) {
	s, _ := newTestSession()
	got := s.ListAliases()
	if !strings.Contains(got, "none") {
		t.Errorf("expected 'none' in output, got %q", got)
	}
}

func TestSession_ListAliases_Some(t *testing.T) {
	s, _ := newTestSession()
	s.AddAlias("n", "north")
	got := s.ListAliases()
	if !strings.Contains(got, "n") {
		t.Errorf("expected alias in output, got %q", got)
	}
}

func TestSession_AddRemoveTrigger(t *testing.T) {
	s, _ := newTestSession()
	err := s.AddTrigger("You * damage", "echo ouch", 0)
	if err != nil {
		t.Fatalf("AddTrigger error: %v", err)
	}
	s.RemoveTrigger("You * damage")
}

func TestSession_AddRawTrigger(t *testing.T) {
	s, _ := newTestSession()
	err := s.AddRawTrigger(`^You deal \d+`, "echo ouch", 0)
	if err != nil {
		t.Fatalf("AddRawTrigger error: %v", err)
	}
}

func TestSession_ListTriggers_None(t *testing.T) {
	s, _ := newTestSession()
	got := s.ListTriggers()
	if !strings.Contains(got, "none") {
		t.Errorf("expected 'none', got %q", got)
	}
}

func TestSession_ListTriggers_Some(t *testing.T) {
	s, _ := newTestSession()
	s.AddTrigger("You * damage", "echo ouch", 0)
	got := s.ListTriggers()
	if !strings.Contains(got, "You * damage") {
		t.Errorf("expected trigger in output, got %q", got)
	}
}

func TestSession_AddRemoveHighlight(t *testing.T) {
	s, _ := newTestSession()
	err := s.AddHighlight("You *", "red")
	if err != nil {
		t.Fatalf("AddHighlight error: %v", err)
	}
	s.RemoveHighlight("You *")
}

func TestSession_ListHighlights_None(t *testing.T) {
	s, _ := newTestSession()
	got := s.ListHighlights()
	if !strings.Contains(got, "none") {
		t.Errorf("expected 'none', got %q", got)
	}
}

func TestSession_ListHighlights_Some(t *testing.T) {
	s, _ := newTestSession()
	s.AddHighlight("You *", "red")
	got := s.ListHighlights()
	if !strings.Contains(got, "You *") {
		t.Errorf("expected highlight in output, got %q", got)
	}
}

func TestSession_ListVariables_None(t *testing.T) {
	s, _ := newTestSession()
	got := s.ListVariables()
	if !strings.Contains(got, "none") {
		t.Errorf("expected 'none', got %q", got)
	}
}

func TestSession_ListVariables_Some(t *testing.T) {
	s, _ := newTestSession()
	s.SetVariable("hp", "100")
	got := s.ListVariables()
	if !strings.Contains(got, "hp") {
		t.Errorf("expected hp in output, got %q", got)
	}
}

// ── List operations ───────────────────────────────────────────────────────────

func TestSession_ListOps(t *testing.T) {
	s, _ := newTestSession()
	s.CreateList("dirs")
	s.ListAdd("dirs", "north")
	s.ListAdd("dirs", "south")
	if s.ListSize("dirs") != 2 {
		t.Errorf("expected size 2, got %d", s.ListSize("dirs"))
	}
	items := s.ListItems("dirs")
	if len(items) != 2 || items[0] != "north" {
		t.Errorf("unexpected items: %v", items)
	}
	s.ListRemove("dirs", "north")
	if s.ListSize("dirs") != 1 {
		t.Errorf("expected size 1 after remove, got %d", s.ListSize("dirs"))
	}
	s.ListClear("dirs")
	if s.ListSize("dirs") != 0 {
		t.Error("expected empty list after clear")
	}
}

// ── Path operations ───────────────────────────────────────────────────────────

func TestSession_PathLoadStatus(t *testing.T) {
	s, _ := newTestSession()
	s.PathLoad([]string{"north", "south", "east"})
	pos, total := s.PathStatus()
	if pos != 0 || total != 3 {
		t.Errorf("expected 0/3, got %d/%d", pos, total)
	}
}

func TestSession_PathReset(t *testing.T) {
	s, _ := newTestSession()
	s.PathLoad([]string{"north", "south"})
	s.pathPos = 2
	s.PathReset()
	pos, _ := s.PathStatus()
	if pos != 0 {
		t.Errorf("expected pos=0, got %d", pos)
	}
}

func TestSession_PathClear(t *testing.T) {
	s, _ := newTestSession()
	s.PathLoad([]string{"north"})
	s.PathClear()
	_, total := s.PathStatus()
	if total != 0 {
		t.Errorf("expected total=0 after clear, got %d", total)
	}
}

func TestSession_PathOnEnd(t *testing.T) {
	s, _ := newTestSession()
	s.PathOnEnd("echo done")
	if s.pathEndAction != "echo done" {
		t.Errorf("expected echo done, got %q", s.pathEndAction)
	}
}

// ── Bind operations ───────────────────────────────────────────────────────────

func TestSession_AddBind_Valid(t *testing.T) {
	s, _ := newTestSession()
	err := s.AddBind("kp1", "north")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSession_AddBind_Invalid(t *testing.T) {
	s, _ := newTestSession()
	err := s.AddBind("invalid_key", "north")
	if err == nil {
		t.Error("expected error for invalid key")
	}
}

func TestSession_RemoveBind(t *testing.T) {
	s, _ := newTestSession()
	s.AddBind("kp1", "north")
	s.RemoveBind("kp1")
}

func TestSession_ListBinds_None(t *testing.T) {
	s, _ := newTestSession()
	got := s.ListBinds()
	if !strings.Contains(got, "none") {
		t.Errorf("expected 'none', got %q", got)
	}
}

func TestSession_ListBinds_Some(t *testing.T) {
	s, _ := newTestSession()
	s.AddBind("kp1", "north")
	got := s.ListBinds()
	if !strings.Contains(got, "kp1") {
		t.Errorf("expected kp1 in output, got %q", got)
	}
}

// ── SetGag / SetRepeatEnter / SetTrace ────────────────────────────────────────

func TestSession_SetGag(t *testing.T) {
	s, _ := newTestSession()
	s.SetGag(true)
	if !s.gag {
		t.Error("expected gag=true")
	}
	s.SetGag(false)
	if s.gag {
		t.Error("expected gag=false")
	}
}

func TestSession_SetRepeatEnter(t *testing.T) {
	s, out := newTestSession()
	s.SetRepeatEnter(true)
	if !s.repeatEnter {
		t.Error("expected repeatEnter=true")
	}
	hasOn := false
	for _, o := range *out {
		if strings.Contains(o, "on") {
			hasOn = true
		}
	}
	if !hasOn {
		t.Error("expected output for repeat enter on")
	}
}

func TestSession_SetTrace(t *testing.T) {
	s, _ := newTestSession()
	s.SetTrace(true)
	if !s.trace {
		t.Error("expected trace=true")
	}
	s.SetTrace(false)
	if s.trace {
		t.Error("expected trace=false")
	}
}

// ── Reset ─────────────────────────────────────────────────────────────────────

func TestSession_Reset(t *testing.T) {
	s, _ := newTestSession()
	s.AddAlias("n", "north")
	s.SetVariable("hp", "100")
	s.SetGag(true)
	s.Reset()
	if s.gag {
		t.Error("expected gag=false after reset")
	}
	if _, ok := s.GetVariable("hp"); ok {
		t.Error("expected variables cleared after reset")
	}
	if _, ok := s.ExpandAlias("n"); ok {
		t.Error("expected aliases cleared after reset")
	}
}

func TestSession_Reset_ClearsRepeatEnter(t *testing.T) {
	s, out := newTestSession()
	s.repeatEnter = true
	s.Reset()
	if s.repeatEnter {
		t.Error("expected repeatEnter=false after reset")
	}
	_ = out
}

// ── Echo / Bell ───────────────────────────────────────────────────────────────

func TestSession_Mapper(t *testing.T) {
	s, _ := newTestSession()
	m := s.Mapper()
	if m != nil {
		t.Error("expected nil mapper (none passed to New)")
	}
}

// ── processLine / handleLine (require non-nil mapper) ────────────────────────

func TestProcessLine_OutputsLine(t *testing.T) {
	s, out := newFullSession()
	s.processLine("You have arrived.")
	if len(*out) == 0 {
		t.Error("expected line to be output")
	}
}

func TestProcessLine_GagSuppresses(t *testing.T) {
	s, out := newFullSession()
	s.gag = true
	s.processLine("You have arrived.")
	for _, o := range *out {
		if o == "You have arrived." {
			t.Error("gagged line should not appear in output")
		}
	}
}

func TestProcessLine_PasswordDetection(t *testing.T) {
	s, out := newFullSession()
	s.processLine("Enter Password:")
	found := false
	for _, o := range *out {
		if strings.Contains(o, "ECHO_OFF") {
			found = true
		}
	}
	if !found {
		t.Error("expected ECHO_OFF signal on password prompt")
	}
	if !s.echoOff {
		t.Error("expected echoOff=true after password prompt")
	}
}

func TestHandleLine_BlankLine(t *testing.T) {
	s, _ := newFullSession()
	s.handleLine("") // should not panic
}

func TestHandleLine_Normal(t *testing.T) {
	s, out := newFullSession()
	s.handleLine("You stand up.")
	if len(*out) == 0 {
		t.Error("expected output from handleLine")
	}
}

func TestHandleLine_ReflowBuffer(t *testing.T) {
	s, _ := newFullSession()
	line80 := strings.Repeat("a", 80)
	s.handleLine(line80)
	if s.reflowBuf == "" {
		t.Error("expected reflow buffer to hold 80-char line ending in letter")
	}
	s.handleLine("continuation")
	if s.reflowBuf != "" {
		t.Error("expected reflow buffer to be flushed after continuation")
	}
}

func TestHandleLine_BlankFlushesBuffer(t *testing.T) {
	s, out := newFullSession()
	s.reflowBuf = "buffered text"
	s.handleLine("")
	// Buffer should be flushed and output
	if s.reflowBuf != "" {
		t.Error("expected buffer flushed on blank line")
	}
	_ = out
}

// ── handlePrompt (GA/EOR/idle-terminated lines) ───────────────────────────────

// countOutput returns how many output lines exactly equal want.
func countOutput(out []string, want string) int {
	n := 0
	for _, o := range out {
		if o == want {
			n++
		}
	}
	return n
}

func TestHandlePrompt_FiresTrigger(t *testing.T) {
	s, out := newFullSession()
	if err := s.AddTrigger("*Golem:<>*", "@echo fired", 0); err != nil {
		t.Fatal(err)
	}
	s.handlePrompt("HP:7000 Golem:<> : ")
	if got := countOutput(*out, "fired"); got != 1 {
		t.Errorf("trigger fired %d times, want 1; output=%v", got, *out)
	}
}

// The reported bug: the server glues game output onto the front of its prompt
// with no \n between. The trigger must still see it.
func TestHandlePrompt_FiresTriggerOnOutputMergedIntoPrompt(t *testing.T) {
	s, out := newFullSession()
	if err := s.AddTrigger("*Dealer:*", "@echo fired", 0); err != nil {
		t.Fatal(err)
	}
	s.handlePrompt("Shadow, hand 1:  8d 4c 3h 3d = 18   Dealer:  Qc HP:7000/7000 Golem:<> : ")
	if got := countOutput(*out, "fired"); got != 1 {
		t.Errorf("trigger fired %d times, want 1; output=%v", got, *out)
	}
}

// A prompt is never a server-wrapped line, so it must bypass the 80-column
// reflow heuristic — otherwise an 80-char prompt ending in a letter or digit
// would be swallowed into reflowBuf and never reach triggers.
func TestHandlePrompt_BypassesReflowBuffer(t *testing.T) {
	s, out := newFullSession()
	prompt := strings.Repeat("a", 80) // 80 visible chars, ends in a letter
	if err := s.AddTrigger("*aaa*", "@echo fired", 0); err != nil {
		t.Fatal(err)
	}
	s.handlePrompt(prompt)
	if s.reflowBuf != "" {
		t.Errorf("prompt was captured by reflow buffer: %q", s.reflowBuf)
	}
	if got := countOutput(*out, "fired"); got != 1 {
		t.Errorf("trigger fired %d times, want 1; output=%v", got, *out)
	}
}

// A pending wrapped-line fragment must be flushed before the prompt, not merged
// into it or silently dropped.
func TestHandlePrompt_FlushesPendingReflowFragment(t *testing.T) {
	s, out := newFullSession()
	s.reflowBuf = "wrapped fragment"
	s.handlePrompt("Golem:<> : ")
	if s.reflowBuf != "" {
		t.Errorf("expected reflow buffer flushed, got %q", s.reflowBuf)
	}
	if countOutput(*out, "wrapped fragment") != 1 {
		t.Errorf("expected fragment emitted as its own line, got %v", *out)
	}
	if countOutput(*out, "Golem:<> : ") != 1 {
		t.Errorf("expected prompt emitted once, got %v", *out)
	}
}

// ── end-to-end: raw telnet bytes → trigger ────────────────────────────────────

// The regression that actually broke triggers in the field. The merged
// output+prompt line has no \n, so its only boundary is wherever TCP split it;
// the old read-boundary flush emitted each segment as its own line, and the
// trigger only ever saw torn fragments. The line must be reassembled whole.
func TestEndToEnd_PromptSplitAcrossSegmentsFiresTriggerOnce(t *testing.T) {
	client, server := net.Pipe()
	conn := telnet.Wrap(client)

	fired := make(chan string, 16)
	s := New(conn, func(text string) { fired <- text }, nil)
	if err := s.AddTrigger("*Dealer:*", "@echo fired", 0); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() { s.Run(); close(done) }()

	go func() {
		defer server.Close()
		// The split lands mid-word, inside "Dealer:" — the trigger pattern can
		// match neither half on its own.
		server.Write([]byte("Shadow, hand 1:  8d 4c = 18   Dea"))
		time.Sleep(10 * time.Millisecond)
		server.Write([]byte("ler:  Qc HP:7000 Golem:<> : "))
		server.Write([]byte{255, 249}) // IAC GA
		time.Sleep(300 * time.Millisecond)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("session did not finish")
	}
	close(fired)

	var out []string
	for text := range fired {
		out = append(out, text)
	}
	if got := countOutput(out, "fired"); got != 1 {
		t.Errorf("trigger fired %d times, want exactly 1; output=%v", got, out)
	}
}

// The full pipeline over a real telnet.Conn: game text with no trailing newline,
// terminated by IAC GA, must fire a matching trigger exactly once.
func TestEndToEnd_GATerminatedLineFiresTriggerOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		term []byte
	}{
		{"GA", []byte{255, 249}},  // IAC GA
		{"EOR", []byte{255, 239}}, // IAC EOR
		{"idle", nil},             // server just stops talking
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			conn := telnet.Wrap(client)

			fired := make(chan string, 16)
			s := New(conn, func(text string) { fired <- text }, nil)
			if err := s.AddTrigger("*Dealer:*", "@echo fired", 0); err != nil {
				t.Fatal(err)
			}

			done := make(chan struct{})
			go func() { s.Run(); close(done) }()

			go func() {
				defer server.Close()
				server.Write([]byte("Shadow, hand 1:  8d 4c = 18   Dealer:  Qc HP:7000 Golem:<> : "))
				if tc.term != nil {
					server.Write(tc.term)
				}
				// Hold the connection open past the idle window so the flush is
				// attributed to GA/EOR/idle, not to the disconnect path.
				time.Sleep(300 * time.Millisecond)
			}()

			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("session did not finish")
			}
			close(fired)

			var out []string
			for text := range fired {
				out = append(out, text)
			}
			if got := countOutput(out, "fired"); got != 1 {
				t.Errorf("trigger fired %d times, want exactly 1; output=%v", got, out)
			}
		})
	}
}

// ── Input ─────────────────────────────────────────────────────────────────────

func TestInput_ScriptCommand(t *testing.T) {
	s, out := newTestSession()
	s.Input("@echo hello")
	hasFired := false
	for _, o := range *out {
		if o == "hello" {
			hasFired = true
		}
	}
	if !hasFired {
		t.Errorf("expected 'hello' echoed, got %v", *out)
	}
}

func TestInput_SetsLastVar(t *testing.T) {
	s, _ := newTestSession()
	// Use @ command so Send is not called (conn is nil)
	s.Input("@echo something")
	// "_last" should NOT be set for @ commands
	if _, ok := s.GetVariable("_last"); ok {
		t.Error("expected _last not set for @ commands")
	}
}

func TestInput_EchoOff_NotSetLast(t *testing.T) {
	s, _ := newTestSession()
	s.echoOff = true
	s.Input("@echo password")
	if _, ok := s.GetVariable("_last"); ok {
		t.Error("expected _last not set when echoOff is true")
	}
}

// ── TryLoadScript ─────────────────────────────────────────────────────────────

func TestTryLoadScript_NotFound(t *testing.T) {
	s, out := newTestSession()
	s.TryLoadScript("/nonexistent/path/startup.gs")
	hasWarning := false
	for _, o := range *out {
		if strings.Contains(o, "warning") || strings.Contains(o, "could not be loaded") {
			hasWarning = true
		}
	}
	if !hasWarning {
		t.Errorf("expected warning output for missing script, got %v", *out)
	}
}

func TestTryLoadScript_ValidScript(t *testing.T) {
	s, out := newTestSession()
	f, err := os.CreateTemp("", "golem-test-*.gs")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString("@echo loaded")
	f.Close()
	s.TryLoadScript(f.Name())
	hasLoaded := false
	for _, o := range *out {
		if o == "loaded" {
			hasLoaded = true
		}
	}
	if !hasLoaded {
		t.Errorf("expected 'loaded' output from script, got %v", *out)
	}
}

// ── AppendFile / ReadFile ─────────────────────────────────────────────────────

func TestAppendFile_WritesContent(t *testing.T) {
	s, _ := newTestSession()
	f, err := os.CreateTemp("", "golem-append-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.Close()
	if err := s.AppendFile(f.Name(), "hello world"); err != nil {
		t.Fatalf("AppendFile error: %v", err)
	}
	data, _ := os.ReadFile(f.Name())
	if !strings.Contains(string(data), "hello world") {
		t.Errorf("expected 'hello world' in file, got %q", data)
	}
}

func TestAppendFile_BadPath(t *testing.T) {
	s, _ := newTestSession()
	err := s.AppendFile("/nonexistent/dir/file.txt", "text")
	if err == nil {
		t.Error("expected error for bad path")
	}
}

func TestReadFile_ValidScript(t *testing.T) {
	s, out := newTestSession()
	f, err := os.CreateTemp("", "golem-read-*.gs")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString("@echo from-file")
	f.Close()
	if err := s.ReadFile(f.Name()); err != nil {
		t.Fatalf("ReadFile error: %v", err)
	}
	hasOutput := false
	for _, o := range *out {
		if o == "from-file" {
			hasOutput = true
		}
	}
	if !hasOutput {
		t.Errorf("expected 'from-file' output, got %v", *out)
	}
}

func TestReadFile_NotFound(t *testing.T) {
	s, _ := newTestSession()
	err := s.ReadFile("/nonexistent/file.gs")
	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestSession_Echo(t *testing.T) {
	s, out := newTestSession()
	s.Echo("hello")
	if len(*out) == 0 || (*out)[0] != "hello" {
		t.Errorf("expected hello in output, got %v", *out)
	}
}

func TestSession_Bell(t *testing.T) {
	s, out := newTestSession()
	s.Bell("chime")
	if len(*out) == 0 || !strings.Contains((*out)[0], "chime") {
		t.Errorf("expected bell output, got %v", *out)
	}
}

// ── TriggerBind ───────────────────────────────────────────────────────────────

func TestSession_TriggerBind_NotFound(t *testing.T) {
	s, _ := newTestSession()
	s.TriggerBind("kp1") // no bind defined — should not panic
}

func TestSession_TriggerBind_Fires(t *testing.T) {
	s, out := newTestSession()
	s.AddBind("kp1", "north")
	// The action "north" is not a script command, so it will be sent to conn.Send
	// which will panic since conn is nil. Use a script command instead.
	s.binds.Set("kp1", "@echo fired")
	s.TriggerBind("kp1")
	hasFired := false
	for _, o := range *out {
		if o == "fired" {
			hasFired = true
		}
	}
	if !hasFired {
		t.Errorf("expected 'fired' in output, got %v", *out)
	}
}

// ── PathWalk ──────────────────────────────────────────────────────────────────

func TestSession_PathWalk_Empty(t *testing.T) {
	s, out := newTestSession()
	err := s.PathWalk()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// should output "end of path"
	hasMsg := false
	for _, o := range *out {
		if strings.Contains(o, "end of path") {
			hasMsg = true
		}
	}
	if !hasMsg {
		t.Errorf("expected end-of-path message, got %v", *out)
	}
}

func TestSession_PathWalk_WithEndAction(t *testing.T) {
	s, out := newTestSession()
	s.PathOnEnd("@echo done")
	err := s.PathWalk()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	hasDone := false
	for _, o := range *out {
		if o == "done" {
			hasDone = true
		}
	}
	if !hasDone {
		t.Errorf("expected 'done' output, got %v", *out)
	}
}

// ── side windows: capture / window ────────────────────────────────────────────

const clanTell = "[Lost Boy] Crypt tells the clan, 'i just wanna kill stuff'"
const testPrompt = "HP:7500/7500 - MANA:8000/8000 Golem:<> : "

func addClanTrigger(t *testing.T, s *Session, action string) {
	t.Helper()
	if err := s.AddTrigger("^[*] * tells the clan, '*'", action, 0); err != nil {
		t.Fatal(err)
	}
}

func TestCapture_MovesLineToWindow(t *testing.T) {
	s, out := newFullSession()
	addClanTrigger(t, s, "capture clan")
	s.handleLine(clanTell)
	if countOutput(*out, clanTell) != 0 {
		t.Errorf("captured line still shown in main terminal: %v", *out)
	}
	if countOutput(*out, WinLinePrefix+"clan\x00"+clanTell) != 1 {
		t.Errorf("line not delivered to window: %q", *out)
	}
}

func TestCapture_KeepCopiesLine(t *testing.T) {
	s, out := newFullSession()
	addClanTrigger(t, s, "capture clan keep")
	s.handleLine(clanTell)
	if countOutput(*out, clanTell) != 1 {
		t.Errorf("kept line missing from main terminal: %v", *out)
	}
	if countOutput(*out, WinLinePrefix+"clan\x00"+clanTell) != 1 {
		t.Errorf("line not delivered to window: %q", *out)
	}
}

// Colour codes must survive the trip to the window.
func TestCapture_PreservesANSI(t *testing.T) {
	s, out := newFullSession()
	addClanTrigger(t, s, "capture clan")
	colored := "\x1b[36m" + clanTell + "\x1b[0m"
	s.handleLine(colored)
	if countOutput(*out, WinLinePrefix+"clan\x00"+colored) != 1 {
		t.Errorf("colour lost on capture: %q", *out)
	}
}

// The prompt the server sends right after a moved line is a duplicate of the
// one already on screen; it is hidden, but only that one.
func TestCapture_HidesFollowingPromptOnly(t *testing.T) {
	s, out := newFullSession()
	addClanTrigger(t, s, "capture clan")
	s.handleLine(clanTell)
	s.handlePrompt(testPrompt)
	if countOutput(*out, testPrompt) != 0 {
		t.Errorf("prompt after captured line was shown: %v", *out)
	}
	s.handleLine("You stand up.")
	s.handlePrompt(testPrompt)
	if countOutput(*out, testPrompt) != 1 {
		t.Errorf("later prompt was hidden too: %v", *out)
	}
}

func TestCapture_KeepDoesNotHidePrompt(t *testing.T) {
	s, out := newFullSession()
	addClanTrigger(t, s, "capture clan keep")
	s.handleLine(clanTell)
	s.handlePrompt(testPrompt)
	if countOutput(*out, testPrompt) != 1 {
		t.Errorf("prompt hidden after a kept line: %v", *out)
	}
}

// A hidden prompt must still reach triggers.
func TestCapture_HiddenPromptStillFiresTriggers(t *testing.T) {
	s, out := newFullSession()
	addClanTrigger(t, s, "capture clan")
	if err := s.AddTrigger("*Golem:<>*", "@echo prompt-seen", 0); err != nil {
		t.Fatal(err)
	}
	s.handleLine(clanTell)
	s.handlePrompt(testPrompt)
	if countOutput(*out, "prompt-seen") != 1 {
		t.Errorf("trigger on hidden prompt did not fire: %v", *out)
	}
}

// Deferring the line must not reorder it behind what its own trigger prints.
func TestProcess_LineStillPrecedesTriggerOutput(t *testing.T) {
	s, out := newFullSession()
	if err := s.AddTrigger("You stand up.", "@echo after", 0); err != nil {
		t.Fatal(err)
	}
	s.handleLine("You stand up.")
	if len(*out) != 2 || (*out)[0] != "You stand up." || (*out)[1] != "after" {
		t.Errorf("got %v, want [line, after]", *out)
	}
}

func TestCapture_OutsideTriggerIsAnError(t *testing.T) {
	s, out := newFullSession()
	s.Input("@capture clan")
	if len(*out) != 1 || !strings.Contains((*out)[0], "only works inside a trigger") {
		t.Errorf("expected an error, got %v", *out)
	}
}

func TestWindow_Commands(t *testing.T) {
	s, out := newFullSession()
	s.Input("@window clan")
	s.Input("@window clan {hello there}")
	s.Input("@unwindow clan")
	want := []string{WinOpenPrefix + "clan", WinLinePrefix + "clan\x00hello there", WinClosePrefix + "clan"}
	if len(*out) != len(want) {
		t.Fatalf("got %q, want %q", *out, want)
	}
	for i := range want {
		if (*out)[i] != want[i] {
			t.Errorf("out[%d] = %q, want %q", i, (*out)[i], want[i])
		}
	}
}

func TestWindow_RejectsBadName(t *testing.T) {
	s, out := newFullSession()
	s.Input("@window bad/name hi")
	if len(*out) != 1 || !strings.Contains((*out)[0], "invalid window name") {
		t.Errorf("expected an error, got %q", *out)
	}
}

// The server sends prompt, blank line, message, prompt. Moving the message to
// a window must take the blank line with it, leaving the main terminal untouched.
func TestCapture_DropsBlankLineBeforeMovedLine(t *testing.T) {
	s, out := newFullSession()
	addClanTrigger(t, s, "capture clan")
	s.handlePrompt(testPrompt)
	s.handleLine("")
	s.handleLine(clanTell)
	s.handlePrompt(testPrompt)
	want := []string{testPrompt, WinLinePrefix + "clan\x00" + clanTell}
	if len(*out) != len(want) || (*out)[0] != want[0] || (*out)[1] != want[1] {
		t.Errorf("got %q, want %q", *out, want)
	}
}

// Blank lines in front of ordinary output must still appear, in order.
func TestBlankLine_ShownBeforeNormalLine(t *testing.T) {
	s, out := newFullSession()
	s.handlePrompt(testPrompt)
	s.handleLine("")
	s.handleLine("You stand up.")
	want := []string{testPrompt, "", "You stand up."}
	if len(*out) != 3 || (*out)[1] != "" || (*out)[2] != want[2] {
		t.Errorf("got %q, want %q", *out, want)
	}
}

// A waiting blank line is shown ahead of local output such as an echo.
func TestBlankLine_FlushedByEcho(t *testing.T) {
	s, out := newFullSession()
	s.handleLine("")
	s.Input("@echo hi")
	if len(*out) != 2 || (*out)[0] != "" || (*out)[1] != "hi" {
		t.Errorf("got %q, want [\"\" \"hi\"]", *out)
	}
}

// ── LoadFresh (@reload <file>) ────────────────────────────────────────────────

func TestLoadFresh_ReplacesScriptState(t *testing.T) {
	s, _ := newFullSession()
	s.AddAlias("old", "north")
	path := filepath.Join(t.TempDir(), "fresh.gs")
	if err := os.WriteFile(path, []byte("alias new { south }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.LoadFresh(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ExpandAlias("old"); ok {
		t.Error("old alias survived LoadFresh")
	}
	if _, ok := s.ExpandAlias("new"); !ok {
		t.Error("alias from the new file was not loaded")
	}
}

// A mistyped filename must not wipe what is already loaded.
func TestLoadFresh_MissingFileClearsNothing(t *testing.T) {
	s, _ := newFullSession()
	s.AddAlias("old", "north")
	if err := s.LoadFresh(filepath.Join(t.TempDir(), "nope.gs")); err == nil {
		t.Fatal("expected an error for a missing file")
	}
	if _, ok := s.ExpandAlias("old"); !ok {
		t.Error("existing alias was cleared even though the file could not be read")
	}
}

// ── @write ────────────────────────────────────────────────────────────────────

func TestWrite_LoadsAndAppendsStatement(t *testing.T) {
	s, out := newFullSession()
	path := filepath.Join(t.TempDir(), "combat.gs")
	// Existing file whose last line has no trailing newline.
	if err := os.WriteFile(path, []byte("alias a { north }"), 0o644); err != nil {
		t.Fatal(err)
	}
	stmt := "trigger { ^You are hungry. } { eat $food } 5"
	s.Input("@write " + stmt + " " + path)

	if all := s.triggers.All(); len(all) != 1 || all[0].Pattern != "^You are hungry." || all[0].Priority != 5 {
		t.Errorf("trigger not loaded into the session: %+v", all)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "alias a { north }\n" + stmt + "\n"
	if string(data) != want {
		t.Errorf("file = %q, want %q", data, want)
	}
	if countOutput(*out, "[write] saved to "+path) != 1 {
		t.Errorf("no confirmation: %q", *out)
	}
}

// Forgetting the file name must not run the command or write to a stray file.
func TestWrite_RequiresGsFile(t *testing.T) {
	s, out := newFullSession()
	s.Input("@write alias k { kill $1 }")
	if _, ok := s.ExpandAlias("k orc"); ok {
		t.Error("statement ran even though no file was given")
	}
	if len(*out) != 1 || !strings.Contains((*out)[0], "must be the .gs file") {
		t.Errorf("expected an error, got %q", *out)
	}
}

// A statement that errors is not saved.
func TestWrite_FailedStatementNotSaved(t *testing.T) {
	s, _ := newFullSession()
	path := writeTarget(t, "")
	s.Input("@write trigger regex { ( } { north } " + path)
	if got := readFile(t, path); got != "" {
		t.Errorf("file was written for a statement that failed: %q", got)
	}
}

func writeTarget(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "combat.gs")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A file that does not exist is most likely a typo: warn, run nothing, and
// above all do not create it.
func TestWrite_MissingFileDoesNothing(t *testing.T) {
	s, out := newFullSession()
	path := filepath.Join(t.TempDir(), "typo.gs")
	s.Input("@write alias k { kill $1 } " + path)
	if _, err := os.Stat(path); err == nil {
		t.Error("@write created a file that did not exist")
	}
	if _, ok := s.ExpandAlias("k orc"); ok {
		t.Error("statement ran even though the file does not exist")
	}
	if len(*out) != 1 || !strings.Contains((*out)[0], "file does not exist: "+path) {
		t.Errorf("expected a warning naming the path, got %q", *out)
	}
}

// Redefining something already loaded is refused: the existing definition is
// shown, the session keeps it, and the file is untouched.
func TestWrite_RefusesExistingDefinition(t *testing.T) {
	for _, tc := range []struct {
		name, setup, stmt, shows string
	}{
		{"trigger", "trigger { ^You are hungry. } { eat bread } 5", "trigger { ^You are hungry. } { eat meat }", "eat bread"},
		{"regex trigger", "trigger regex { ^([a-z]+) arrives } { wave }", "trigger regex { ^([a-z]+) arrives } { bow }", "wave"},
		{"alias", "alias k { kill $1 }", "alias K { kick $1 }", "kill $1"},
		{"highlight", "highlight { cyan } { Crypt }", "highlight { red } { Crypt }", "cyan"},
		{"bind", "bind f5 { north }", "bind F5 { south }", "north"},
		{"timer", "timer tick { look } 600", "timer tick { score } 600", "tick"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, out := newFullSession()
			defer s.timers.StopAll()
			path := writeTarget(t, "// mine\n")
			if err := s.eval.RunBlock(tc.setup, s); err != nil {
				t.Fatal(err)
			}
			*out = nil
			s.Input("@write " + tc.stmt + " " + path)

			if len(*out) != 1 || !strings.Contains((*out)[0], "already defined") || !strings.Contains((*out)[0], tc.shows) {
				t.Errorf("expected a refusal showing the existing definition, got %q", *out)
			}
			if got := readFile(t, path); got != "// mine\n" {
				t.Errorf("file was modified: %q", got)
			}
			if _, still := s.Defined(strings.Fields(tc.name)[len(strings.Fields(tc.name))-1], definitionKeyFor(tc.name)); !still {
				t.Errorf("existing %s is gone", tc.name)
			}
		})
	}
}

func definitionKeyFor(name string) string {
	return map[string]string{
		"trigger": "^You are hungry.", "regex trigger": "^([a-z]+) arrives", "alias": "k",
		"highlight": "Crypt", "bind": "f5", "timer": "tick",
	}[name]
}

// The original trigger body must survive a refused @write.
func TestWrite_RefusalKeepsOriginalBody(t *testing.T) {
	s, _ := newFullSession()
	path := writeTarget(t, "")
	s.AddAlias("k", "kill $1")
	s.Input("@write alias k { kick $1 } " + path)
	if got, _ := s.ExpandAlias("k orc"); got != "kill orc" {
		t.Errorf("alias was replaced: %q", got)
	}
}

// Variables are exempt from the conflict check.
func TestWrite_VariableOverwriteAllowed(t *testing.T) {
	s, _ := newFullSession()
	path := writeTarget(t, "")
	s.SetVariable("target", "rat")
	s.Input("@write var target = orc " + path)
	if v, _ := s.GetVariable("target"); v != "orc" {
		t.Errorf("variable = %q, want orc", v)
	}
	if got := readFile(t, path); got != "var target = orc\n" {
		t.Errorf("file = %q", got)
	}
}

// ── gmcp show / hide ──────────────────────────────────────────────────────────

// GMCP messages are hidden unless the player asks to see them.
func TestGMCP_MessagesHiddenUntilShown(t *testing.T) {
	client, server := net.Pipe()
	conn := telnet.Wrap(client)

	var mu sync.Mutex
	var out []string
	s := New(conn, func(text string) { mu.Lock(); out = append(out, text); mu.Unlock() }, nil)
	done := make(chan struct{})
	go func() { s.Run(); close(done) }()

	msg := func(body string) []byte {
		return append(append([]byte{255, 250, 201}, body...), 255, 240) // IAC SB GMCP … IAC SE
	}
	go func() {
		defer server.Close()
		server.Write(msg(`Room.Info {"num":1}`))
		time.Sleep(150 * time.Millisecond)
		s.SetGMCPShow(true)
		server.Write(msg(`Room.Info {"num":2}`))
		time.Sleep(150 * time.Millisecond)
		s.SetGMCPShow(false)
		server.Write(msg(`Room.Info {"num":3}`))
		time.Sleep(150 * time.Millisecond)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("session did not finish")
	}

	mu.Lock()
	got := strings.Join(out, "|")
	mu.Unlock()
	if !strings.Contains(got, `[GMCP] Room.Info {"num":2}`) {
		t.Errorf("message sent while showing is missing: %q", got)
	}
	for _, hidden := range []string{`"num":1`, `"num":3`} {
		if strings.Contains(got, hidden) {
			t.Errorf("message %s was printed while hidden: %q", hidden, got)
		}
	}
}

func TestGMCP_ToggleWithoutConnectionIsAnError(t *testing.T) {
	s := New(nil, func(string) {}, nil)
	if err := s.SetGMCP(true); err == nil {
		t.Error("expected an error with no connection")
	}
}

func TestSession_PathBack(t *testing.T) {
	s, _ := newTestSession()
	s.PathLoad([]string{"@echo a", "@echo b", "@echo c"})
	s.PathWalk()
	s.PathWalk()
	if got := s.PathBack(1); got != 1 {
		t.Errorf("PathBack(1) = %d, want 1", got)
	}
	if pos, _ := s.PathStatus(); pos != 1 {
		t.Errorf("position = %d, want 1", pos)
	}
	// Going back further than the start stops at the start.
	if got := s.PathBack(5); got != 1 {
		t.Errorf("PathBack(5) = %d, want 1", got)
	}
	if got := s.PathBack(1); got != 0 {
		t.Errorf("PathBack at the start = %d, want 0", got)
	}
	if pos, _ := s.PathStatus(); pos != 0 {
		t.Errorf("position = %d, want 0", pos)
	}
}

func TestSession_PathBackRepeatsTheStep(t *testing.T) {
	s, out := newTestSession()
	s.PathLoad([]string{"@echo a", "@echo b"})
	s.PathWalk()
	s.PathBack(1)
	s.PathWalk()
	s.PathWalk()
	var got []string
	for _, o := range *out {
		if o == "a" || o == "b" {
			got = append(got, o)
		}
	}
	if strings.Join(got, ",") != "a,a,b" {
		t.Errorf("steps run = %v, want a,a,b", got)
	}
}
