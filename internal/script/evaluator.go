package script

import (
	"fmt"
	"strings"
)

// Env is the interface the evaluator uses to interact with the session.
type Env interface {
	Send(text string) error
	SendRaw(text string) error
	Echo(text string)
	Bell(sound string)
	SetVariable(name, value string)
	GetVariable(name string) (string, bool)
	ExpandVars(s string) string
	ExpandAlias(input string) (string, bool)
	AddAlias(pattern, body string)
	RemoveAlias(pattern string)
	AddTrigger(pattern, action string, priority int) error
	AddRawTrigger(pattern, action string, priority int) error
	RemoveTrigger(pattern string)
	CreateList(name string)
	ListAdd(name, value string)
	ListAddPriority(name, value string, priority int)
	ListPop(name string) (string, bool)
	ListPriorities(name string) []int
	ListRemove(name, value string)
	ListClear(name string)
	ListSize(name string) int
	ListItems(name string) []string
	AddDelay(seconds float64, action string)
	AddTimer(name, action string, intervalSecs float64)
	RemoveTimer(name string)
	ReadFile(path string) error
	AppendFile(path, text string) error
	AddHighlight(pattern, color string) error
	RemoveHighlight(pattern string)
	ListAliases() string
	ListTriggers() string
	ListVariables() string
	ListHighlights() string
	AddBind(key, action string) error
	RemoveBind(key string)
	ListBinds() string

	PathLoad(cmds []string)
	PathWalk() error
	PathBack(n int) int
	PathReset()
	PathClear()
	PathOnEnd(action string)
	PathStatus() (pos, total int)

	SetGag(on bool)
	SetRepeatEnter(on bool)
	SetTrace(on bool)

	// SetGMCP turns GMCP on or off for the live connection.
	SetGMCP(on bool) error
	// SetGMCPShow chooses whether incoming GMCP messages are printed.
	SetGMCPShow(on bool)
	// AddGMCPHandler runs action whenever a GMCP message for pkg arrives.
	AddGMCPHandler(pkg, action string)
	RemoveGMCPHandler(pkg string)
	ListGMCPHandlers() string
	// SetBars sets the health-bar mode (off, me, group); BarsMode reads it.
	SetBars(mode string) error
	BarsMode() string

	WindowOpen(name string) error
	WindowClose(name string) error
	WindowWrite(name, text string) error
	CaptureLine(name string, keep bool) error

	// ScriptFileExists resolves a script path and reports whether the file is there.
	ScriptFileExists(path string) (resolved string, ok bool)
	// Defined reports whether an alias/trigger/highlight/bind/timer with this
	// key is already loaded, with a one-line description of it.
	Defined(kind, key string) (desc string, ok bool)
}

// Evaluator executes golem script.
type Evaluator struct{}

func NewEvaluator() *Evaluator { return &Evaluator{} }

// Run executes one line of direct user input.
// Script commands (alias, trigger, read, echo, …) require an @ prefix.
// Without @, the line is variable-expanded, alias-checked, then sent to the MUD.
func (e *Evaluator) Run(input string, env Env) error {
	input = strings.TrimSpace(input)
	if input == "" {
		return env.Send("")
	}
	// Backtick prefix: send the rest of the line to the server exactly as typed —
	// no semicolon splitting, no alias/variable expansion, no fastwalk.
	if strings.HasPrefix(input, "`") {
		return env.SendRaw(input[1:])
	}
	if strings.HasPrefix(input, "@") {
		body := strings.TrimSpace(input[1:])
		// @write needs the statement exactly as typed (braces and all), so it is
		// handled here, before the lexer takes the line apart.
		if f := strings.Fields(body); len(f) > 0 && strings.EqualFold(f[0], "write") {
			return e.runWrite(strings.TrimSpace(body[len(f[0]):]), env)
		}
		return e.RunBlock(body, env)
	}
	// #N command  →  repeat N { command }
	if strings.HasPrefix(input, "#") {
		rest := input[1:]
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i > 0 && i < len(rest) && (rest[i] == ' ' || rest[i] == '\t') {
			count := rest[:i]
			cmd := strings.TrimSpace(rest[i:])
			if cmd != "" {
				return e.RunBlock("repeat "+count+" { "+cmd+" }", env)
			}
		}
	}
	// Plain input: expand vars, check aliases, send.
	line := env.ExpandVars(input)
	if expanded, ok := env.ExpandAlias(line); ok {
		err := e.RunBlock(expanded, env)
		if err == errBreak {
			return nil
		}
		return err
	}
	// Support semicolon-separated commands typed directly at the prompt.
	// Each part goes through full evaluation so aliases expand correctly.
	if strings.ContainsRune(line, ';') {
		for _, part := range strings.Split(line, ";") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if err := e.RunBlock(part, env); err != nil {
				return err
			}
		}
		return nil
	}
	return env.Send(line)
}

// runWrite implements `@write <statement> <file.gs>`: run the statement in the
// current session and append it, exactly as typed, to an existing script file
// so it is there next time too. The file is the last word on the line.
//
// It is deliberately cautious — in each of these cases it reports why and
// neither runs nor saves anything:
//   - the file does not exist (most likely a typo; @write never creates files)
//   - the statement redefines an alias, trigger, highlight, bind or timer that
//     is already loaded (the file would end up with two definitions)
//
// A statement that fails when run is not saved either.
func (e *Evaluator) runWrite(rest string, env Env) error {
	const usage = "write: usage: @write <statement> <file.gs>"
	const untouched = " — nothing was run or saved"
	idx := strings.LastIndexAny(rest, " \t")
	if idx < 0 {
		return fmt.Errorf(usage)
	}
	file := rest[idx+1:]
	stmt := strings.TrimSpace(rest[:idx])
	if !strings.HasSuffix(strings.ToLower(file), ".gs") {
		return fmt.Errorf("write: the last word must be the .gs file to save to, got %q%s", file, untouched)
	}
	if stmt == "" {
		return fmt.Errorf(usage)
	}
	resolved, ok := env.ScriptFileExists(file)
	if !ok {
		return fmt.Errorf("write: file does not exist: %s%s", resolved, untouched)
	}
	for _, toks := range Lex(stmt) {
		kind, key := definitionKey(toks, env)
		if kind == "" {
			continue
		}
		if existing, found := env.Defined(kind, key); found {
			return fmt.Errorf("write: that %s is already defined%s\n  %s", kind, untouched, existing)
		}
	}
	if err := e.RunBlock(stmt, env); err != nil && err != errBreak {
		return fmt.Errorf("write: not saved — %w", err)
	}
	if err := env.AppendFile(file, stmt); err != nil {
		return fmt.Errorf("write: loaded, but could not save — %w", err)
	}
	env.Echo("[write] saved to " + resolved)
	return nil
}

// definitionKey reports what a statement would define: its kind ("alias",
// "trigger", "highlight", "bind", "timer", "gmcp handler") and the key that identifies it —
// the same key the matching cmd* function stores it under. kind is "" for
// anything else, including variables, which @write lets through unchecked.
func definitionKey(toks []Token, env Env) (kind, key string) {
	if len(toks) == 0 || toks[0].Kind != TokWord {
		return "", ""
	}
	rest := toks[1:]
	ws := wordsBeforeBlock(rest)
	bs := allBlocks(rest)
	switch strings.ToLower(toks[0].Value) {
	case "alias":
		if len(ws) > 0 && len(bs) > 0 {
			return "alias", env.ExpandVars(ws[0])
		}
	case "trigger", "action":
		if len(bs) >= 2 {
			return "trigger", env.ExpandVars(bs[0])
		}
	case "highlight":
		if len(bs) >= 2 {
			return "highlight", bs[1]
		}
	case "bind":
		if len(ws) > 0 && len(bs) > 0 {
			return "bind", strings.ToLower(ws[0])
		}
	case "timer":
		if len(ws) > 0 && len(bs) > 0 {
			return "timer", ws[0]
		}
	case "gmcp":
		if len(ws) == 1 && len(bs) == 1 {
			return "gmcp handler", ws[0]
		}
	}
	return "", ""
}

// RunBlock parses and executes a multi-line block of script.
func (e *Evaluator) RunBlock(src string, env Env) error {
	stmts := Lex(src)
	for _, stmt := range stmts {
		if err := e.execStmt(stmt, env); err != nil {
			return err
		}
	}
	return nil
}

// RunAction executes a trigger/alias action body.
// errBreak at the top level is valid (means "stop this action") and is not an error.
func (e *Evaluator) RunAction(action string, env Env) error {
	err := e.RunBlock(action, env)
	if err == errBreak {
		return nil
	}
	return err
}

func (e *Evaluator) execStmt(toks []Token, env Env) error {
	if len(toks) == 0 {
		return nil
	}

	// bare block at statement level — execute its contents
	if toks[0].Kind == TokBlock {
		return e.RunBlock(toks[0].Value, env)
	}

	kw := strings.ToLower(toks[0].Value)
	rest := toks[1:]

	switch kw {
	case "alias":
		return cmdAlias(rest, e, env)
	case "unalias":
		return cmdUnalias(rest, env)
	case "trigger", "action":
		return cmdTrigger(rest, env)
	case "untrigger", "unaction":
		return cmdUntrigger(rest, env)
	case "highlight":
		return cmdHighlight(rest, env)
	case "unhighlight":
		return cmdUnhighlight(rest, env)
	case "var", "variable":
		return cmdVar(rest, env)
	case "math":
		return cmdMath(rest, env)
	case "list":
		return cmdList(rest, e, env)
	case "foreach":
		return cmdForeach(rest, e, env)
	case "break":
		return errBreak
	case "repeat":
		return cmdRepeat(rest, e, env)
	case "if":
		return cmdIf(rest, e, env)
	case "delay":
		return cmdDelay(rest, env)
	case "timer":
		return cmdTimer(rest, env)
	case "untimer":
		return cmdUntimer(rest, env)
	case "bell":
		sound := ""
		if len(rest) > 0 && rest[0].Kind == TokWord {
			sound = strings.ToLower(rest[0].Value)
		}
		env.Bell(sound)
		return nil
	case "echo":
		return cmdEcho(rest, env)
	case "send":
		return cmdSend(rest, env)
	case "read":
		return cmdRead(rest, env)
	case "appendfile":
		return cmdAppendFile(rest, env)
	case "bind":
		return cmdBind(rest, env)
	case "unbind":
		return cmdUnbind(rest, env)
	case "show":
		return cmdShow(rest, env)
	case "path":
		return cmdPath(rest, e, env)
	case "gag":
		return cmdGag(rest, env)
	case "trace":
		return cmdTrace(rest, env)
	case "gmcp":
		return cmdGmcp(rest, env)
	case "ungmcp":
		return cmdUngmcp(rest, env)
	case "bars":
		return cmdBars(rest, env)
	case "window":
		return cmdWindow(rest, env)
	case "unwindow":
		return cmdUnwindow(rest, env)
	case "capture":
		return cmdCapture(rest, env)
	default:
		// Not a keyword — expand vars, check aliases, then send to MUD.
		line := env.ExpandVars(joinToks(toks))
		if expanded, ok := env.ExpandAlias(line); ok {
			// errBreak from an alias means "stop this alias" — it does not
			// propagate to the block that called the alias.
			err := e.RunBlock(expanded, env)
			if err == errBreak {
				return nil
			}
			return err
		}
		return env.Send(line)
	}
}

// ── Token helpers ─────────────────────────────────────────────────────────

// joinToks reassembles tokens into a string (blocks are bare, no braces).
func joinToks(toks []Token) string {
	parts := make([]string, len(toks))
	for i, t := range toks {
		parts[i] = t.Value
	}
	return strings.Join(parts, " ")
}

// wordsBeforeBlock returns TokWord values appearing before the first TokBlock.
func wordsBeforeBlock(toks []Token) []string {
	var ws []string
	for _, t := range toks {
		if t.Kind == TokBlock {
			break
		}
		ws = append(ws, t.Value)
	}
	return ws
}

// allBlocks returns all TokBlock values in order.
func allBlocks(toks []Token) []string {
	var bs []string
	for _, t := range toks {
		if t.Kind == TokBlock {
			bs = append(bs, t.Value)
		}
	}
	return bs
}

// wordsAfterBlocks returns TokWord values that appear after the last TokBlock.
func wordsAfterBlocks(toks []Token) []string {
	lastBlock := -1
	for i, t := range toks {
		if t.Kind == TokBlock {
			lastBlock = i
		}
	}
	var ws []string
	for i := lastBlock + 1; i < len(toks); i++ {
		if toks[i].Kind == TokWord {
			ws = append(ws, toks[i].Value)
		}
	}
	return ws
}
