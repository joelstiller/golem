package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golem/internal/alias"
	"golem/internal/gmcp"
	"golem/internal/highlight"
	"golem/internal/keybind"
	"golem/internal/mapper"
	"golem/internal/script"
	"golem/internal/telnet"
	"golem/internal/timer"
	"golem/internal/trigger"
	"golem/internal/variable"
)

// OutputFunc is called to display text to the user.
type OutputFunc func(text string)

var ansiStripRE = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func stripANSI(s string) string { return ansiStripRE.ReplaceAllString(s, "") }

// Session holds all state for a single MUD connection.
type Session struct {
	conn       *telnet.Conn
	output     OutputFunc
	aliases    *alias.Store
	triggers   *trigger.Store
	highlights *highlight.Store
	variables  *variable.Store
	timers     *timer.Manager
	binds      *keybind.Store
	gmcpDisp   *gmcp.Dispatcher
	eval       *script.Evaluator
	mapper     *mapper.Mapper
	echoOff       bool // combined: true = input should be masked
	serverEchoOff bool // true while server holds echo via IAC WILL ECHO

	pathCmds      []string
	pathPos       int
	pathEndAction string

	gag         bool
	repeatEnter bool
	trace       bool
	gmcpShow    atomic.Bool // print incoming GMCP messages; off unless `gmcp show`
	gmcpScript  gmcpState   // received GMCP data and script handlers (gmcp.go)
	bars        barsState   // health bars drawn from GMCP vitals (bars.go)

	reflowBuf string // raw fragment buffered when server hard-wraps mid-word at col 80

	// Output routing. s.output is always s.emit; sink is the caller's OutputFunc.
	// While a server line is being processed its output is held, so a trigger can
	// redirect the line to a window (see CaptureLine) before anything is shown.
	sink    OutputFunc
	outMu   sync.Mutex // guards holding/held — timers emit from their own goroutines
	holding bool
	held    []string
	// Blank server lines are not shown until the next thing is. The server puts
	// one in front of each message, so if that message is then moved to a window
	// the blank goes with it instead of being left behind in the main terminal.
	blanks []string

	inLine     bool   // a server line is being processed (capture is valid)
	capWin     string // window the current line was captured to, "" = none
	capKeep    bool   // captured line also stays in the main terminal
	hidePrompt bool   // previous line was moved to a window; hide the prompt after it
}

// Sentinel prefixes for window messages passed through OutputFunc.
const (
	WinLinePrefix  = "\x00WIN:"      // WIN:<name>\x00<text>
	WinOpenPrefix  = "\x00WINOPEN:"  // WINOPEN:<name>
	WinClosePrefix = "\x00WINCLOSE:" // WINCLOSE:<name>
	// MapUpdate tells the UI the map or the player's place on it changed.
	MapUpdate = "\x00MAP_UPDATE"
)

var windowNameRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func checkWindowName(name string) error {
	if !windowNameRE.MatchString(name) {
		return fmt.Errorf("invalid window name %q (use letters, digits, - and _)", name)
	}
	return nil
}

func New(conn *telnet.Conn, output OutputFunc, m *mapper.Mapper) *Session {
	s := &Session{
		conn:       conn,
		sink:       output,
		aliases:    alias.New(),
		triggers:   trigger.New(),
		highlights: highlight.New(),
		variables:  variable.New(),
		timers:     timer.New(),
		binds:      keybind.New(),
		eval:       script.NewEvaluator(),
		mapper:     m,
	}
	s.output = s.emit
	s.gmcpDisp = gmcp.New(func(pkg string, payload json.RawMessage) {
		s.handleGMCP(pkg, payload)
	})
	return s
}

// Run starts the session event loop (blocks until connection closed).
func (s *Session) Run() {
	for ev := range s.conn.Events {
		switch ev.Kind {
		case telnet.EventLine:
			if ev.Prompt {
				s.handlePrompt(ev.Line)
			} else {
				s.handleLine(ev.Line)
			}
		case telnet.EventInfo:
			s.output(ev.Line)
		case telnet.EventGMCPEnabled:
			s.conn.SendGMCP("Core.Supports.Set", []byte(`["Room 1", "Char 1", "Char.Skills 1", "Char.Items 1", "Comm.Channel 1", "Group 1"]`))
			s.output("[GMCP] enabled — requested Room, Char, Comm.Channel, Group modules")
		case telnet.EventGMCP:
			s.gmcpDisp.Dispatch(ev.Package, ev.Payload)
		case telnet.EventError:
			s.output("[connection error] " + ev.Line)
		case telnet.EventEchoOff:
			s.serverEchoOff = true
			if !s.echoOff {
				s.echoOff = true
				s.output("\x00ECHO_OFF")
			}
		case telnet.EventEchoOn:
			s.serverEchoOff = false
			if s.echoOff {
				s.echoOff = false
				s.output("\x00ECHO_ON")
			}
		}
	}
	s.output("[disconnected]")
	s.timers.StopAll()
}

// handleLine applies server-wrap reflow before passing lines downstream.
// DarkCastle hard-wraps at PAGE_WIDTH=80 visible columns. Lines of exactly 80
// visible chars that end mid-word (last char is a letter or digit) are buffered
// and prepended to the next line so triggers, mapper, and display all see the
// joined text. Blank lines and separator lines flush the buffer immediately.
func (s *Session) handleLine(raw string) {
	visible := stripANSI(raw)

	if strings.TrimSpace(visible) == "" {
		// Blank line: flush any pending fragment as its own line, then pass blank.
		if s.reflowBuf != "" {
			s.processLine(s.reflowBuf)
			s.reflowBuf = ""
		}
		s.processLine(raw)
		return
	}

	if len(visible) == 80 {
		last := visible[79]
		if (last >= 'a' && last <= 'z') || (last >= 'A' && last <= 'Z') || (last >= '0' && last <= '9') {
			s.reflowBuf += raw
			return
		}
	}

	if s.reflowBuf != "" {
		raw = s.reflowBuf + raw
		s.reflowBuf = ""
	}
	s.processLine(raw)
}

// handlePrompt processes a line the server terminated with IAC GA/EOR — or by
// falling silent to wait for input — rather than with \n. It runs the same
// pipeline as a normal line so that output the server glues onto the front of
// its prompt still reaches triggers, the mapper, and highlights.
//
// The 80-column reflow heuristic is deliberately skipped: a prompt is never a
// server-wrapped line, and an 80-char prompt ending in a letter or digit would
// otherwise be swallowed into reflowBuf and never processed at all.
func (s *Session) handlePrompt(raw string) {
	if s.reflowBuf != "" {
		s.processLine(s.reflowBuf)
		s.reflowBuf = ""
	}
	s.process(raw, true)
}

// emit is the session's output path: straight to the sink, or queued while a
// server line is still being processed.
func (s *Session) emit(text string) {
	s.outMu.Lock()
	if s.holding {
		s.held = append(s.held, text)
		s.outMu.Unlock()
		return
	}
	s.outMu.Unlock()
	s.show(text)
}

// show delivers text to the sink. Anything destined for the main terminal is
// preceded by the blank lines that were waiting on it; sentinels (window
// traffic, echo/bell signals) pass straight through and leave them waiting.
func (s *Session) show(text string) {
	if !strings.HasPrefix(text, "\x00") {
		s.outMu.Lock()
		blanks := s.blanks
		s.blanks = nil
		s.outMu.Unlock()
		for _, b := range blanks {
			s.sink(b)
		}
	}
	s.sink(text)
}

func (s *Session) processLine(line string) { s.process(line, false) }

// process runs one server line through the pipeline. Everything the line
// produces (trigger echoes, sentinels) is held until its trigger has run, so
// that the trigger can capture the line into a window; the line is then shown
// first, followed by the held output, exactly as if nothing had been deferred.
func (s *Session) process(line string, prompt bool) {
	display := s.highlights.Apply(line)
	gagged := s.gag
	hide := prompt && s.hidePrompt
	s.hidePrompt = false

	s.outMu.Lock()
	s.holding = true
	s.outMu.Unlock()
	s.capWin, s.capKeep, s.inLine = "", false, true

	s.runLine(line)

	s.inLine = false
	s.outMu.Lock()
	held := s.held
	s.held = nil
	s.holding = false
	s.outMu.Unlock()

	moved := s.capWin != "" && !s.capKeep
	if moved {
		// Take the blank line(s) that led into this line out with it.
		s.outMu.Lock()
		s.blanks = nil
		s.outMu.Unlock()
	}
	if s.capWin != "" {
		s.sink(WinLinePrefix + s.capWin + "\x00" + display)
		// The server follows every line with a fresh prompt. When the line itself
		// left the main terminal, that prompt would be a bare duplicate of the one
		// already on screen, so hide it (its triggers still run).
		s.hidePrompt = moved
	}
	if !gagged && !hide && !moved {
		if !prompt && strings.TrimSpace(stripANSI(display)) == "" {
			s.outMu.Lock()
			s.blanks = append(s.blanks, display)
			s.outMu.Unlock()
		} else {
			s.show(display)
		}
	}
	for _, text := range held {
		s.show(text)
	}
}

func (s *Session) runLine(line string) {
	stripped := stripANSI(line)
	if !s.echoOff {
		lower := strings.ToLower(strings.TrimSpace(stripped))
		if strings.HasSuffix(lower, "password:") || strings.HasSuffix(lower, "password: ") {
			s.echoOff = true
			s.output("\x00ECHO_OFF")
		} else if strings.HasSuffix(lower, "name:") || strings.HasSuffix(lower, "name: ") ||
			strings.Contains(lower, "for the roster") {
			s.output("\x00NAME_PROMPT")
		}
		if strings.Contains(lower, "enter the game") {
			s.output("\x00ENTER_GAME_PROMPT")
		} else if lower == "reconnecting." {
			s.output("\x00RECONNECTING")
		}
	}
	if result, matched := s.triggers.Match(line); matched {
		if result.Suppressed {
			s.output(fmt.Sprintf("[trigger loop] suppressed: %s", result.Pattern))
		} else if err := s.eval.RunAction(result.Action, s); err != nil {
			s.output(fmt.Sprintf("[trigger error] %s", err))
		}
	}
}

// Input processes a line typed by the user.
func (s *Session) Input(line string) {
	trimmed := strings.TrimSpace(line)

	// Never store passwords in $_last (echoOff = server or heuristic password prompt).
	if trimmed != "" && !strings.HasPrefix(trimmed, "@") && !s.echoOff {
		s.variables.Set("_last", trimmed)
	}
	if err := s.eval.Run(line, s); err != nil {
		s.output(fmt.Sprintf("[error] %s", err))
	}
	// If echo was masked by the text heuristic only (not IAC), restore it now.
	// This handles auto-login on servers that don't use IAC echo negotiation.
	if s.echoOff && !s.serverEchoOff {
		s.echoOff = false
		s.output("\x00ECHO_ON")
	}
}

// Mapper exposes the mapper for the app layer to query.
func (s *Session) Mapper() *mapper.Mapper { return s.mapper }

// ── script.Env implementation ─────────────────────────────────────────────

var fastwalkRE    = regexp.MustCompile(`^(?:\d*[nsewud])+$`)
var fastwalkToken = regexp.MustCompile(`(\d*)([nsewud])`)

func expandFastwalk(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !strings.ContainsAny(s, "0123456789") || !fastwalkRE.MatchString(s) {
		return nil
	}
	var dirs []string
	for _, m := range fastwalkToken.FindAllStringSubmatch(s, -1) {
		count := 1
		if m[1] != "" {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
				count = n
			}
		}
		for i := 0; i < count; i++ {
			dirs = append(dirs, m[2])
		}
	}
	return dirs
}

func (s *Session) Send(text string) error {
	if dirs := expandFastwalk(text); dirs != nil {
		for _, d := range dirs {
			if s.trace {
				s.output("[→] " + d)
			}
			if err := s.conn.Send(d); err != nil {
				return err
			}
		}
		return nil
	}
	if s.trace {
		s.output("[→] " + text)
	}
	if s.mapper != nil {
		s.mapper.CommandSent(text)
	}
	return s.conn.Send(text)
}

// SendRaw sends text to the server exactly as given, bypassing fastwalk
// expansion and mapper command tracking. Used by the backtick literal prefix
// so lines containing ';' (or movement-like text) go through untouched.
func (s *Session) SendRaw(text string) error {
	if s.trace {
		s.output("[→] " + text)
	}
	return s.conn.Send(text)
}

func (s *Session) SetTrace(on bool) {
	s.trace = on
	if on {
		s.output("[trace] on")
	} else {
		s.output("[trace] off")
	}
}
func (s *Session) Echo(text string)                { s.output(text) }
func (s *Session) Bell(sound string)               { s.output("\x00BELL:" + sound) }

// WindowOpen creates an empty side window (a no-op if it already exists).
func (s *Session) WindowOpen(name string) error {
	if err := checkWindowName(name); err != nil {
		return err
	}
	s.output(WinOpenPrefix + name)
	return nil
}

// WindowClose removes a side window.
func (s *Session) WindowClose(name string) error {
	if err := checkWindowName(name); err != nil {
		return err
	}
	s.output(WinClosePrefix + name)
	return nil
}

// WindowWrite prints text to a side window, creating it if needed.
func (s *Session) WindowWrite(name, text string) error {
	if err := checkWindowName(name); err != nil {
		return err
	}
	s.output(WinLinePrefix + name + "\x00" + text)
	return nil
}

// CaptureLine redirects the server line currently being processed — colours
// and highlights intact — to a side window. With keep it is copied instead of
// moved. Only meaningful from a trigger body running on that line.
func (s *Session) CaptureLine(name string, keep bool) error {
	if err := checkWindowName(name); err != nil {
		return err
	}
	if !s.inLine {
		return fmt.Errorf("capture: only works inside a trigger, on the line that fired it")
	}
	s.capWin, s.capKeep = name, keep
	return nil
}
func (s *Session) SetVariable(name, value string)  { s.variables.Set(name, value) }
func (s *Session) GetVariable(name string) (string, bool) { return s.variables.Get(name) }
// ExpandVars expands $name variables, then $gmcp.… references. GMCP goes
// second so that text from the server is never itself searched for variables.
func (s *Session) ExpandVars(str string) string {
	return s.expandGMCP(s.variables.Expand(str))
}
func (s *Session) ExpandAlias(input string) (string, bool) { return s.aliases.Expand(input) }
func (s *Session) AddAlias(pattern, body string)   { s.aliases.Set(pattern, body) }
func (s *Session) RemoveAlias(pattern string)      { s.aliases.Delete(pattern) }

func (s *Session) AddTrigger(pattern, action string, priority int) error {
	return s.triggers.Add(pattern, action, priority)
}
func (s *Session) AddRawTrigger(pattern, action string, priority int) error {
	return s.triggers.AddRaw(pattern, action, priority)
}
func (s *Session) RemoveTrigger(pattern string) { s.triggers.Delete(pattern) }

func (s *Session) AddHighlight(pattern, color string) error {
	return s.highlights.Add(pattern, color)
}
func (s *Session) RemoveHighlight(pattern string) { s.highlights.Delete(pattern) }

// List operations — delegate to variable store.
func (s *Session) CreateList(name string)              { s.variables.CreateList(name) }
func (s *Session) ListAdd(name, value string)          { s.variables.ListAdd(name, value) }
func (s *Session) ListAddPriority(name, value string, priority int) {
	s.variables.ListAddPriority(name, value, priority)
}
func (s *Session) ListPop(name string) (string, bool) { return s.variables.ListPop(name) }
func (s *Session) ListPriorities(name string) []int    { return s.variables.ListPriorities(name) }
func (s *Session) ListRemove(name, value string)       { s.variables.ListRemove(name, value) }
func (s *Session) ListClear(name string)               { s.variables.ListClear(name) }
func (s *Session) ListSize(name string) int            { return s.variables.ListSize(name) }
func (s *Session) ListItems(name string) []string      { return s.variables.ListItems(name) }

func (s *Session) AddDelay(seconds float64, action string) {
	s.timers.AddDelay(time.Duration(seconds*float64(time.Second)), func(_ string) {
		if err := s.eval.RunAction(action, s); err != nil {
			s.output(fmt.Sprintf("[delay error] %s", err))
		}
	})
}

func (s *Session) AddTimer(name, action string, intervalSecs float64) {
	s.timers.AddTimer(name, time.Duration(intervalSecs*float64(time.Second)), func(_ string) {
		if err := s.eval.RunAction(action, s); err != nil {
			s.output(fmt.Sprintf("[timer error] %s", err))
		}
	})
}

func (s *Session) RemoveTimer(name string) { s.timers.RemoveTimer(name) }

func (s *Session) AddBind(key, action string) error {
	if err := keybind.ValidKey(key); err != nil {
		return err
	}
	s.binds.Set(key, action)
	return nil
}

func (s *Session) RemoveBind(key string) { s.binds.Delete(key) }

func (s *Session) PathLoad(cmds []string) { s.pathCmds = cmds; s.pathPos = 0 }
func (s *Session) PathReset()             { s.pathPos = 0 }
func (s *Session) PathClear()             { s.pathCmds = nil; s.pathPos = 0; s.pathEndAction = "" }
func (s *Session) PathOnEnd(action string) { s.pathEndAction = action }
func (s *Session) PathStatus() (int, int)  { return s.pathPos, len(s.pathCmds) }
func (s *Session) SetGag(on bool)          { s.gag = on }

// SetGMCP turns GMCP on or off for the live connection only; the saved
// setting that decides it at connect time is not touched.
func (s *Session) SetGMCP(on bool) error {
	if s.conn == nil {
		return fmt.Errorf("gmcp: not connected")
	}
	sent := s.conn.SetGMCP(on)
	switch {
	case on && sent:
		s.output("[GMCP] asking the server to turn it on")
	case on && s.conn.GMCPEnabled():
		s.output("[GMCP] already on")
	case on:
		s.output("[GMCP] already asked — the server has not answered")
	case sent:
		s.output("[GMCP] off for this session")
		s.clearBarsData()
	default:
		s.output("[GMCP] already off")
	}
	return nil
}

// SetGMCPShow chooses whether incoming GMCP messages are printed.
func (s *Session) SetGMCPShow(on bool) {
	s.gmcpShow.Store(on)
	if on {
		s.output("[GMCP] showing messages")
	} else {
		s.output("[GMCP] hiding messages")
	}
}
func (s *Session) SetRepeatEnter(on bool) {
	s.repeatEnter = on
	if on {
		s.output("\x00REPEAT_ENTER:on")
	} else {
		s.output("\x00REPEAT_ENTER:off")
	}
}

// Reset clears all script state (aliases, triggers, highlights, variables,
// binds, timers, path, and behaviour flags) without touching the live connection.
// Call this before reloading the startup script so the new file starts clean.
func (s *Session) Reset() {
	s.timers.StopAll()
	s.aliases    = alias.New()
	s.triggers   = trigger.New()
	s.highlights = highlight.New()
	s.variables  = variable.New()
	s.binds      = keybind.New()
	s.pathCmds      = nil
	s.pathPos       = 0
	s.pathEndAction = ""
	s.gag       = false
	s.trace     = false
	s.gmcpShow.Store(false)
	s.clearGMCPHandlers()
	s.resetBars()
	s.reflowBuf = ""
	s.hidePrompt = false
	s.outMu.Lock()
	s.blanks = nil
	s.outMu.Unlock()
	if s.repeatEnter {
		s.repeatEnter = false
		s.output("\x00REPEAT_ENTER:off")
	}
}

// PathBack moves the path position back n steps without sending anything, so
// a step that was blocked is taken again by the next PathWalk. It stops at
// the start of the path and returns how many steps it actually went back.
func (s *Session) PathBack(n int) int {
	if n > s.pathPos {
		n = s.pathPos
	}
	if n < 0 {
		n = 0
	}
	s.pathPos -= n
	return n
}

func (s *Session) PathWalk() error {
	if s.pathPos >= len(s.pathCmds) {
		if s.pathEndAction != "" {
			return s.eval.RunBlock(s.pathEndAction, s)
		}
		s.output("[path] end of path")
		return nil
	}
	cmd := s.pathCmds[s.pathPos]
	s.pathPos++
	return s.eval.RunBlock(cmd, s)
}

func (s *Session) ListBinds() string {
	all := s.binds.All()
	if len(all) == 0 {
		return "[binds] none defined"
	}
	var sb strings.Builder
	sb.WriteString("[binds]\n")
	for _, b := range all {
		fmt.Fprintf(&sb, "  %s → {%s}\n", b.Key, b.Action)
	}
	return strings.TrimRight(sb.String(), "\n")
}

// TriggerBind executes the action bound to key (called from the frontend keydown handler).
func (s *Session) TriggerBind(key string) {
	action, ok := s.binds.Get(key)
	if !ok {
		return
	}
	if err := s.eval.RunAction(action, s); err != nil {
		s.output(fmt.Sprintf("[bind error] %s", err))
	}
}

func (s *Session) AppendFile(path, text string) error {
	path = resolveScriptPath(path)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("appendfile: cannot open %s: %w", path, err)
	}
	defer f.Close()
	// If the file's last line has no newline, start a new one first so the
	// appended text is not glued onto the end of it.
	if data, rerr := os.ReadFile(path); rerr == nil && len(data) > 0 && data[len(data)-1] != '\n' {
		text = "\n" + text
	}
	_, err = fmt.Fprintln(f, text)
	return err
}

func (s *Session) ReadFile(path string) error {
	path = resolveScriptPath(path)
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("cannot open %s: %w", path, err)
	}
	if err := s.eval.RunBlock(string(data), s); err != nil {
		s.output(fmt.Sprintf("[script error] %s: %s", path, err))
	}
	return nil
}

// TryLoadScript loads a startup script and emits a clear warning if it cannot be found.
// Unlike ReadFile via @read, this surfaces a user-friendly message with remediation advice.
func (s *Session) TryLoadScript(path string) {
	resolved := resolveScriptPath(path)
	data, err := os.ReadFile(resolved)
	if err != nil {
		s.output(fmt.Sprintf("[warning] startup script %q could not be loaded", path))
		s.output(fmt.Sprintf("[warning] resolved path: %s", resolved))
		s.output("[warning] → check the 'Startup script' field in your character settings")
		return
	}
	if err := s.eval.RunBlock(string(data), s); err != nil {
		s.output(fmt.Sprintf("[script error] %s: %s", path, err))
	}
}

// ScriptFileExists resolves a script path the same way @read does and reports
// whether a regular file is there.
func (s *Session) ScriptFileExists(path string) (string, bool) {
	resolved := resolveScriptPath(path)
	info, err := os.Stat(resolved)
	return resolved, err == nil && !info.IsDir()
}

// Defined reports whether a definition of the given kind and key is already
// loaded, using the same identity each store uses when it replaces an entry.
func (s *Session) Defined(kind, key string) (string, bool) {
	switch kind {
	case "alias":
		for _, a := range s.aliases.All() {
			if strings.EqualFold(a.Pattern, key) {
				return fmt.Sprintf("alias %s { %s }", a.Pattern, a.Body), true
			}
		}
	case "trigger":
		for _, t := range s.triggers.All() {
			if t.Pattern == key {
				return fmt.Sprintf("trigger { %s } { %s } %d", t.Pattern, t.Action, t.Priority), true
			}
		}
	case "highlight":
		for _, h := range s.highlights.All() {
			if h.Pattern == key {
				return fmt.Sprintf("highlight { %s } { %s }", h.Color, h.Pattern), true
			}
		}
	case "bind":
		if action, ok := s.binds.Get(key); ok {
			return fmt.Sprintf("bind %s { %s }", key, action), true
		}
	case "timer":
		if s.timers.Has(key) {
			return fmt.Sprintf("timer %s (running)", key), true
		}
	case "gmcp handler":
		if h, ok := s.gmcpHandlerFor(key); ok {
			return fmt.Sprintf("gmcp %s { %s }", h.pkg, h.action), true
		}
	}
	return "", false
}

// LoadFresh clears all script state and loads path in its place. The file is
// read before anything is cleared, so a mistyped name returns an error and
// leaves the current aliases, triggers and the rest untouched.
func (s *Session) LoadFresh(path string) error {
	resolved := resolveScriptPath(path)
	data, err := os.ReadFile(resolved)
	if err != nil {
		return fmt.Errorf("cannot open %s", resolved)
	}
	s.Reset()
	if err := s.eval.RunBlock(string(data), s); err != nil {
		s.output(fmt.Sprintf("[script error] %s: %s", path, err))
	}
	return nil
}

// ── Display helpers ───────────────────────────────────────────────────────

func (s *Session) ListAliases() string {
	all := s.aliases.All()
	if len(all) == 0 {
		return "[aliases] none defined"
	}
	var sb strings.Builder
	sb.WriteString("[aliases]\n")
	for _, a := range all {
		fmt.Fprintf(&sb, "  %s → {%s}\n", a.Pattern, a.Body)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Session) ListTriggers() string {
	all := s.triggers.All()
	if len(all) == 0 {
		return "[triggers] none defined"
	}
	var sb strings.Builder
	sb.WriteString("[triggers]\n")
	for _, t := range all {
		fmt.Fprintf(&sb, "  [%d] %s → {%s}\n", t.Priority, t.Pattern, t.Action)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Session) ListHighlights() string {
	all := s.highlights.All()
	if len(all) == 0 {
		return "[highlights] none defined"
	}
	var sb strings.Builder
	sb.WriteString("[highlights]\n")
	for _, h := range all {
		fmt.Fprintf(&sb, "  %s → %s\n", h.Pattern, h.Color)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Session) ListVariables() string {
	all := s.variables.All()
	if len(all) == 0 {
		return "[variables] none defined"
	}
	var sb strings.Builder
	sb.WriteString("[variables]\n")
	for k, v := range all {
		fmt.Fprintf(&sb, "  %s = %s\n", k, v)
	}
	return strings.TrimRight(sb.String(), "\n")
}

// resolveScriptPath resolves script file paths:
//   - ~/foo        → expanded home path
//   - absolute paths → unchanged
//   - relative paths → <exe_dir>/scripts/foo, clamped to scripts/ to prevent traversal
//
// Relative paths always anchor to the scripts/ folder next to the exe so
// the install directory is self-contained (C:\golem\golem.exe + C:\golem\scripts\).
// Path traversal sequences (e.g. "../..") in relative paths are blocked — use an
// absolute path if you need to read/write outside the scripts folder.
func resolveScriptPath(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, path[2:])
		}
	} else if path == "~" {
		home, err := os.UserHomeDir()
		if err == nil {
			return home
		}
	}
	if filepath.IsAbs(path) {
		return path
	}
	exe, err := os.Executable()
	if err == nil {
		scriptsDir := filepath.Clean(filepath.Join(filepath.Dir(exe), "scripts"))
		resolved := filepath.Clean(filepath.Join(scriptsDir, path))
		// Prevent path traversal: ensure the resolved path stays inside scripts/.
		sep := string(filepath.Separator)
		if resolved != scriptsDir && !strings.HasPrefix(resolved, scriptsDir+sep) {
			return filepath.Join(scriptsDir, filepath.Base(path))
		}
		return resolved
	}
	return filepath.Clean(path)
}

func expandHome(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, path[2:])
		}
	} else if path == "~" {
		home, err := os.UserHomeDir()
		if err == nil {
			return home
		}
	}
	return path
}
