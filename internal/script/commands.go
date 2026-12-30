package script

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// commaNumRE matches comma-formatted integers like "4,101,083"
var commaNumRE = regexp.MustCompile(`\d{1,3}(?:,\d{3})+`)

// errBreak is a sentinel returned by the break command to exit a loop.
var errBreak = fmt.Errorf("break")

// ── alias ─────────────────────────────────────────────────────────────────

func cmdAlias(toks []Token, e *Evaluator, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(ws) == 0 && len(bs) == 0 {
		env.Echo(env.ListAliases())
		return nil
	}
	if len(ws) == 0 {
		return fmt.Errorf("alias: missing name")
	}
	name := env.ExpandVars(ws[0])
	if len(bs) == 0 {
		env.Echo(fmt.Sprintf("[alias] %s", name))
		return nil
	}
	env.AddAlias(name, bs[0])
	env.Echo(fmt.Sprintf("[alias] %s defined", name))
	return nil
}

func cmdUnalias(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 {
		return fmt.Errorf("unalias: missing name")
	}
	env.RemoveAlias(env.ExpandVars(ws[0]))
	return nil
}

// ── trigger ───────────────────────────────────────────────────────────────

// trigger { pattern } { body } [priority]
// trigger regex { pattern } { body } [priority]
func cmdTrigger(toks []Token, env Env) error {
	bs := allBlocks(toks)
	ws := wordsBeforeBlock(toks)
	if len(bs) == 0 {
		env.Echo(env.ListTriggers())
		return nil
	}
	isRegex := len(ws) > 0 && strings.ToLower(ws[0]) == "regex"
	if len(bs) < 2 {
		return fmt.Errorf("trigger: need {pattern} {body}")
	}
	pattern := env.ExpandVars(bs[0])
	action := bs[1]
	priority := 0
	if afterWs := wordsAfterBlocks(toks); len(afterWs) > 0 {
		if p, err := strconv.Atoi(afterWs[0]); err == nil {
			priority = p
		}
	}
	if isRegex {
		if err := env.AddRawTrigger(pattern, action, priority); err != nil {
			return fmt.Errorf("trigger regex: %w", err)
		}
		env.Echo(fmt.Sprintf("[trigger/regex] %s", pattern))
	} else {
		if err := env.AddTrigger(pattern, action, priority); err != nil {
			return fmt.Errorf("trigger: %w", err)
		}
		env.Echo(fmt.Sprintf("[trigger] %s", pattern))
	}
	return nil
}

func cmdUntrigger(toks []Token, env Env) error {
	bs := allBlocks(toks)
	ws := wordsBeforeBlock(toks)
	var pattern string
	if len(bs) > 0 {
		pattern = bs[0]
	} else if len(ws) > 0 {
		pattern = strings.Join(ws, " ")
	} else {
		return fmt.Errorf("untrigger: missing pattern")
	}
	env.RemoveTrigger(env.ExpandVars(pattern))
	return nil
}

// ── var ───────────────────────────────────────────────────────────────────

// var name = value
// var name = { value with spaces }
// var name          → show current value
func cmdVar(toks []Token, env Env) error {
	if len(toks) == 0 {
		env.Echo(env.ListVariables())
		return nil
	}
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(ws) == 0 {
		return fmt.Errorf("var: missing name")
	}
	name := ws[0]

	// no value — just show
	if len(ws) == 1 && len(bs) == 0 {
		if v, ok := env.GetVariable(name); ok {
			env.Echo(fmt.Sprintf("[var] %s = %s", name, v))
		} else {
			env.Echo(fmt.Sprintf("[var] %s is not set", name))
		}
		return nil
	}

	var value string
	if len(bs) > 0 {
		value = env.ExpandVars(bs[0])
	} else {
		start := 1
		if len(ws) > 1 && ws[1] == "=" {
			start = 2
		}
		value = env.ExpandVars(strings.Join(ws[start:], " "))
	}
	env.SetVariable(name, value)
	return nil
}

// ── math ──────────────────────────────────────────────────────────────────

// math varname = expression
func cmdMath(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) < 2 {
		return fmt.Errorf("math: usage: math varname = expression")
	}
	name := ws[0]
	start := 1
	if len(ws) > 1 && ws[1] == "=" {
		start = 2
	}
	expr := env.ExpandVars(strings.Join(ws[start:], " "))
	result, err := evalMath(expr)
	if err != nil {
		return fmt.Errorf("math: %w", err)
	}
	if result == math.Trunc(result) {
		env.SetVariable(name, fmt.Sprintf("%.0f", result))
	} else {
		env.SetVariable(name, fmt.Sprintf("%g", result))
	}
	return nil
}

// ── list ──────────────────────────────────────────────────────────────────

// list name create
// list name add { value } [priority]   or   list name add value
// list name pop [varname]
// list name remove { value }   or   list name remove value
// list name clear
// list name size [varname]
func cmdList(toks []Token, e *Evaluator, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(ws) == 0 {
		return fmt.Errorf("list: usage: list name create|add|pop|remove|clear|size")
	}
	name := env.ExpandVars(ws[0])
	if len(ws) == 1 {
		env.Echo(fmt.Sprintf("[list] %s: %s", name, formatList(env.ListItems(name), env.ListPriorities(name))))
		return nil
	}
	op := strings.ToLower(ws[1])
	switch op {
	case "create":
		env.CreateList(name)
	case "add":
		var val string
		if len(bs) > 0 {
			val = env.ExpandVars(bs[0])
		} else if len(ws) > 2 {
			val = env.ExpandVars(strings.Join(ws[2:], " "))
		} else {
			return fmt.Errorf("list add: missing value")
		}
		// A priority is only read after a { value } block, so an unbraced
		// value such as "list path add north 2" keeps its trailing number.
		priority := listMinPriority
		if after := wordsAfterBlocks(toks); len(bs) > 0 && len(after) > 0 {
			p, err := strconv.Atoi(env.ExpandVars(after[0]))
			if err != nil || p < listMinPriority || p > listMaxPriority {
				return fmt.Errorf("list add: priority must be a number from %d to %d, got %q",
					listMinPriority, listMaxPriority, after[0])
			}
			priority = p
		}
		env.ListAddPriority(name, val, priority)
	case "pop":
		val, ok := env.ListPop(name)
		if len(ws) > 2 {
			// An empty list stores an empty value, so a script can test for it.
			env.SetVariable(ws[2], val)
		} else if ok {
			env.Echo(fmt.Sprintf("[list] %s pop: %s", name, val))
		} else {
			env.Echo(fmt.Sprintf("[list] %s is empty", name))
		}
	case "remove":
		var val string
		if len(bs) > 0 {
			val = env.ExpandVars(bs[0])
		} else if len(ws) > 2 {
			val = env.ExpandVars(strings.Join(ws[2:], " "))
		} else {
			return fmt.Errorf("list remove: missing value")
		}
		env.ListRemove(name, val)
	case "clear":
		env.ListClear(name)
	case "size":
		size := env.ListSize(name)
		if len(ws) > 2 {
			env.SetVariable(ws[2], strconv.Itoa(size))
		} else {
			env.Echo(fmt.Sprintf("[list] %s size: %d", name, size))
		}
	default:
		return fmt.Errorf("list: unknown operation %q", op)
	}
	return nil
}

// List priorities: 1 is the default and the lowest, 99 the highest.
const (
	listMinPriority = 1
	listMaxPriority = 99
)

// formatList renders a list for display. Priorities are shown only when some
// item has one above the default, so plain lists look as they always have.
func formatList(items []string, prios []int) string {
	show := false
	for _, p := range prios {
		if p > listMinPriority {
			show = true
			break
		}
	}
	if !show || len(prios) != len(items) {
		return fmt.Sprintf("%v", items)
	}
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = fmt.Sprintf("%s (%d)", it, prios[i])
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// ── foreach ───────────────────────────────────────────────────────────────

// foreach $listname itemvar { body }
func cmdForeach(toks []Token, e *Evaluator, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(ws) < 2 || len(bs) == 0 {
		return fmt.Errorf("foreach: usage: foreach $list item { body }")
	}
	// strip $ to get list name (don't scalar-expand — it's a list)
	listName := strings.TrimPrefix(ws[0], "$")
	itemVar := ws[1]
	body := bs[0]
	for _, item := range env.ListItems(listName) {
		env.SetVariable(itemVar, item)
		if err := e.RunBlock(body, env); err != nil {
			if err == errBreak {
				break
			}
			return err
		}
	}
	return nil
}

// ── repeat ────────────────────────────────────────────────────────────────

// repeat enter on|off  — toggle repeat-last-command on empty Enter
// repeat N { body }    — run body N times
func cmdRepeat(toks []Token, e *Evaluator, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)

	if len(ws) >= 1 && strings.ToLower(ws[0]) == "enter" {
		if len(ws) < 2 {
			return fmt.Errorf("repeat enter: usage: repeat enter on|off")
		}
		switch strings.ToLower(ws[1]) {
		case "on":
			env.SetRepeatEnter(true)
			env.Echo("[repeat enter] on")
		case "off":
			env.SetRepeatEnter(false)
			env.Echo("[repeat enter] off")
		default:
			return fmt.Errorf("repeat enter: expected on or off, got %q", ws[1])
		}
		return nil
	}

	if len(ws) == 0 || len(bs) == 0 {
		return fmt.Errorf("repeat: usage: repeat N { body }")
	}
	countStr := env.ExpandVars(ws[0])
	n, err := strconv.Atoi(strings.TrimSpace(countStr))
	if err != nil || n < 0 {
		return fmt.Errorf("repeat: count must be a non-negative integer, got %q", countStr)
	}
	body := bs[0]
	for i := 0; i < n; i++ {
		if err := e.RunBlock(body, env); err != nil {
			if err == errBreak {
				break
			}
			return err
		}
	}
	return nil
}

// ── if / elseif / else ────────────────────────────────────────────────────

// if cond { body } [elseif cond { body }]* [else { body }]
// 'else'/'elseif' must appear on the same line as the closing '}' (K&R style).
func cmdIf(toks []Token, e *Evaluator, env Env) error {
	return execIfChain(toks, e, env)
}

func execIfChain(toks []Token, e *Evaluator, env Env) error {
	if len(toks) == 0 {
		return fmt.Errorf("if: missing condition")
	}
	// collect condition words up to first block
	var condWords []string
	blockIdx := -1
	for i, t := range toks {
		if t.Kind == TokBlock {
			blockIdx = i
			break
		}
		condWords = append(condWords, t.Value)
	}
	if blockIdx == -1 {
		return fmt.Errorf("if: missing { body }")
	}
	cond := env.ExpandVars(strings.Join(condWords, " "))
	body := toks[blockIdx].Value
	rest := toks[blockIdx+1:]

	matched, err := evalCond(cond)
	if err != nil {
		return fmt.Errorf("if (%s): %w", cond, err)
	}
	if matched {
		return e.RunBlock(body, env)
	}
	// check for elseif / else continuation
	if len(rest) == 0 || rest[0].Kind != TokWord {
		return nil
	}
	switch strings.ToLower(rest[0].Value) {
	case "elseif":
		return execIfChain(rest[1:], e, env)
	case "else":
		if len(rest) > 1 && rest[1].Kind == TokBlock {
			return e.RunBlock(rest[1].Value, env)
		}
		return fmt.Errorf("if: else requires { body }")
	}
	return nil
}

// ── delay / timer ─────────────────────────────────────────────────────────

// delay seconds { body }
func cmdDelay(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(ws) == 0 || len(bs) == 0 {
		return fmt.Errorf("delay: usage: delay seconds { body }")
	}
	secs, err := strconv.ParseFloat(env.ExpandVars(ws[0]), 64)
	if err != nil {
		return fmt.Errorf("delay: invalid seconds %q", ws[0])
	}
	env.AddDelay(secs, bs[0])
	return nil
}

// timer name { body } seconds
func cmdTimer(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	afterWs := wordsAfterBlocks(toks)
	if len(ws) == 0 || len(bs) == 0 || len(afterWs) == 0 {
		return fmt.Errorf("timer: usage: timer name { body } seconds")
	}
	name := ws[0]
	body := bs[0]
	secs, err := strconv.ParseFloat(env.ExpandVars(afterWs[0]), 64)
	if err != nil {
		return fmt.Errorf("timer: invalid seconds %q", afterWs[0])
	}
	env.AddTimer(name, body, secs)
	env.Echo(fmt.Sprintf("[timer] %s every %.0fs", name, secs))
	return nil
}

func cmdUntimer(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 {
		return fmt.Errorf("untimer: missing name")
	}
	env.RemoveTimer(ws[0])
	return nil
}

// ── echo / send / read / show ─────────────────────────────────────────────

func cmdEcho(toks []Token, env Env) error {
	env.Echo(env.ExpandVars(joinToks(toks)))
	return nil
}

func cmdSend(toks []Token, env Env) error {
	bs := allBlocks(toks)
	var text string
	if len(bs) > 0 {
		text = env.ExpandVars(bs[0])
	} else {
		text = env.ExpandVars(joinToks(toks))
	}
	return env.Send(text)
}

func cmdRead(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 {
		return fmt.Errorf("read: missing filename")
	}
	return env.ReadFile(env.ExpandVars(ws[0]))
}

func cmdAppendFile(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) < 2 {
		return fmt.Errorf("appendfile: usage: appendfile <path> <text>")
	}
	path := env.ExpandVars(ws[0])
	text := env.ExpandVars(strings.Join(ws[1:], " "))
	return env.AppendFile(path, text)
}

func cmdShow(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	what := ""
	if len(ws) > 0 {
		what = strings.ToLower(ws[0])
	}
	switch what {
	case "alias", "aliases":
		env.Echo(env.ListAliases())
	case "trigger", "triggers":
		env.Echo(env.ListTriggers())
	case "var", "vars", "variable", "variables":
		env.Echo(env.ListVariables())
	case "highlight", "highlights":
		env.Echo(env.ListHighlights())
	case "bind", "binds":
		env.Echo(env.ListBinds())
	case "gmcp":
		env.Echo(env.ListGMCPHandlers())
	default:
		env.Echo(env.ListAliases())
		env.Echo(env.ListTriggers())
		env.Echo(env.ListVariables())
		env.Echo(env.ListHighlights())
		env.Echo(env.ListBinds())
		env.Echo(env.ListGMCPHandlers())
	}
	return nil
}

// ── path ──────────────────────────────────────────────────────────────────

// path load { cmd1;cmd2;... }
// path walk
// path back [n]
// path reset
// path clear
// path onend { body }
// path              → show status
func cmdPath(toks []Token, e *Evaluator, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(ws) == 0 {
		pos, total := env.PathStatus()
		env.Echo(fmt.Sprintf("[path] %d/%d steps", pos, total))
		return nil
	}
	op := strings.ToLower(ws[0])
	switch op {
	case "load":
		if len(bs) == 0 {
			return fmt.Errorf("path load: usage: path load { cmd1;cmd2;... }")
		}
		raw := env.ExpandVars(bs[0])
		var cmds []string
		for _, c := range strings.Split(raw, ";") {
			c = strings.TrimSpace(c)
			if c != "" {
				cmds = append(cmds, c)
			}
		}
		env.PathLoad(cmds)
		env.Echo(fmt.Sprintf("[path] loaded %d steps", len(cmds)))
	case "walk":
		return env.PathWalk()
	case "back":
		// Put steps back without sending anything: a step that was blocked
		// (a fight, a closed door) gets taken again by the next "path walk".
		n := 1
		if len(ws) > 1 {
			v, err := strconv.Atoi(env.ExpandVars(ws[1]))
			if err != nil || v < 1 {
				return fmt.Errorf("path back: expected a number of steps, got %q", ws[1])
			}
			n = v
		}
		if env.PathBack(n) == 0 {
			env.Echo("[path] already at the start")
		} else {
			pos, total := env.PathStatus()
			env.Echo(fmt.Sprintf("[path] back to step %d/%d", pos, total))
		}
	case "reset":
		env.PathReset()
		env.Echo("[path] reset to start")
	case "clear":
		env.PathClear()
		env.Echo("[path] cleared")
	case "onend":
		if len(bs) == 0 {
			return fmt.Errorf("path onend: usage: path onend { body }")
		}
		env.PathOnEnd(bs[0])
		env.Echo("[path] end action set")
	default:
		return fmt.Errorf("path: unknown subcommand %q (load/walk/back/reset/clear/onend)", op)
	}
	return nil
}

// ── trace ─────────────────────────────────────────────────────────────────

// trace on  — echo every outgoing command with [→] prefix
// trace off — disable
func cmdTrace(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 {
		return fmt.Errorf("trace: usage: trace on|off")
	}
	switch strings.ToLower(ws[0]) {
	case "on":
		env.SetTrace(true)
	case "off":
		env.SetTrace(false)
	default:
		return fmt.Errorf("trace: expected on or off, got %q", ws[0])
	}
	return nil
}

// ── gag ───────────────────────────────────────────────────────────────────

// gag on   — suppress server output (triggers still fire)
// gag off  — restore output
func cmdGag(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 {
		return fmt.Errorf("gag: usage: gag on|off")
	}
	switch strings.ToLower(ws[0]) {
	case "on":
		env.SetGag(true)
	case "off":
		env.SetGag(false)
	default:
		return fmt.Errorf("gag: expected on or off, got %q", ws[0])
	}
	return nil
}

// gmcp on|off            — turn GMCP on or off for this connection
// gmcp show|hide         — print (or stop printing) the GMCP messages that arrive
// gmcp Room.Info {body}  — run body whenever that GMCP message arrives
func cmdGmcp(toks []Token, env Env) error {
	const usage = "gmcp: usage: gmcp on|off|show|hide, or gmcp <Package> { action }"
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(bs) > 0 {
		if len(ws) != 1 || len(bs) != 1 {
			return fmt.Errorf(usage)
		}
		env.AddGMCPHandler(ws[0], bs[0])
		return nil
	}
	if len(ws) != 1 {
		return fmt.Errorf(usage)
	}
	switch strings.ToLower(ws[0]) {
	case "on":
		return env.SetGMCP(true)
	case "off":
		return env.SetGMCP(false)
	case "show":
		env.SetGMCPShow(true)
	case "hide":
		env.SetGMCPShow(false)
	default:
		return fmt.Errorf(usage)
	}
	return nil
}

// ungmcp Room.Info — remove the handler for that GMCP message
func cmdUngmcp(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) != 1 {
		return fmt.Errorf("ungmcp: usage: ungmcp <Package>")
	}
	env.RemoveGMCPHandler(ws[0])
	return nil
}

// bars off|me|group — health bars across the top of the terminal (needs GMCP)
// bars              — say which is set
func cmdBars(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	switch len(ws) {
	case 0:
		env.Echo("[bars] " + env.BarsMode())
		return nil
	case 1:
		return env.SetBars(ws[0])
	}
	return fmt.Errorf("bars: usage: bars off|me|group")
}

// ── window / unwindow / capture ───────────────────────────────────────────

// window clan              — open an empty side window
// window clan {some text}  — print text to it (opens it if needed)
// window clan some text    — same, without braces
func cmdWindow(toks []Token, env Env) error {
	if len(toks) == 0 || toks[0].Kind != TokWord {
		return fmt.Errorf("window: usage: window <name> [text]")
	}
	name := env.ExpandVars(toks[0].Value)
	if len(toks) == 1 {
		return env.WindowOpen(name)
	}
	return env.WindowWrite(name, env.ExpandVars(joinToks(toks[1:])))
}

// unwindow clan  — close a side window
func cmdUnwindow(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 {
		return fmt.Errorf("unwindow: missing window name")
	}
	return env.WindowClose(env.ExpandVars(ws[0]))
}

// capture clan       — move the line that fired this trigger to a window
// capture clan keep  — copy it there and leave it in the main terminal too
func cmdCapture(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 || len(ws) > 2 {
		return fmt.Errorf("capture: usage: capture <window> [keep]")
	}
	keep := false
	if len(ws) == 2 {
		if strings.ToLower(ws[1]) != "keep" {
			return fmt.Errorf("capture: expected keep, got %q", ws[1])
		}
		keep = true
	}
	return env.CaptureLine(env.ExpandVars(ws[0]), keep)
}

// ── bind / unbind ─────────────────────────────────────────────────────────

// bind kp1 { north }   — define a keybind
// bind kp1             — show that key's binding
// bind                 — show all bindings
func cmdBind(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	bs := allBlocks(toks)
	if len(ws) == 0 && len(bs) == 0 {
		env.Echo(env.ListBinds())
		return nil
	}
	if len(ws) == 0 {
		return fmt.Errorf("bind: missing key name")
	}
	key := strings.ToLower(ws[0])
	if len(bs) == 0 {
		env.Echo(fmt.Sprintf("[bind] %s", key))
		return nil
	}
	if err := env.AddBind(key, bs[0]); err != nil {
		return err
	}
	env.Echo(fmt.Sprintf("[bind] %s defined", key))
	return nil
}

func cmdUnbind(toks []Token, env Env) error {
	ws := wordsBeforeBlock(toks)
	if len(ws) == 0 {
		return fmt.Errorf("unbind: missing key name")
	}
	env.RemoveBind(strings.ToLower(ws[0]))
	return nil
}

// ── highlight / unhighlight ───────────────────────────────────────────────

// highlight { color } { pattern }
func cmdHighlight(toks []Token, env Env) error {
	bs := allBlocks(toks)
	if len(bs) < 2 {
		return fmt.Errorf("highlight: usage: highlight { color } { pattern }")
	}
	color := strings.TrimSpace(bs[0])
	pattern := bs[1]
	return env.AddHighlight(pattern, color)
}

// unhighlight { pattern }
func cmdUnhighlight(toks []Token, env Env) error {
	bs := allBlocks(toks)
	ws := wordsBeforeBlock(toks)
	var pattern string
	if len(bs) > 0 {
		pattern = bs[0]
	} else if len(ws) > 0 {
		pattern = strings.Join(ws, " ")
	} else {
		return fmt.Errorf("unhighlight: missing pattern")
	}
	env.RemoveHighlight(pattern)
	return nil
}

// ── condition evaluator ───────────────────────────────────────────────────

func evalCond(cond string) (bool, error) {
	for _, op := range []string{"<=", ">=", "!=", "==", "<", ">"} {
		idx := strings.Index(cond, op)
		if idx < 0 {
			continue
		}
		lhs := strings.TrimSpace(cond[:idx])
		rhs := strings.TrimSpace(cond[idx+len(op):])
		lf, lerr := strconv.ParseFloat(lhs, 64)
		rf, rerr := strconv.ParseFloat(rhs, 64)
		if lerr == nil && rerr == nil {
			switch op {
			case "<":
				return lf < rf, nil
			case ">":
				return lf > rf, nil
			case "<=":
				return lf <= rf, nil
			case ">=":
				return lf >= rf, nil
			case "==":
				return lf == rf, nil
			case "!=":
				return lf != rf, nil
			}
		}
		switch op {
		case "==":
			return lhs == rhs, nil
		case "!=":
			return lhs != rhs, nil
		default:
			return false, fmt.Errorf("operator %s only valid for numbers", op)
		}
	}
	return cond != "" && cond != "0" && cond != "false", nil
}

// ── math expression evaluator ─────────────────────────────────────────────

func evalMath(expr string) (float64, error) {
	expr = commaNumRE.ReplaceAllStringFunc(expr, func(s string) string {
		return strings.ReplaceAll(s, ",", "")
	})
	p := &mathParser{input: strings.TrimSpace(expr)}
	v, err := p.parseExpr()
	if err != nil {
		return 0, err
	}
	return v, nil
}

type mathParser struct {
	input string
	pos   int
}

func (p *mathParser) skip() {
	for p.pos < len(p.input) && p.input[p.pos] == ' ' {
		p.pos++
	}
}

func (p *mathParser) parseExpr() (float64, error) { return p.parseAddSub() }

func (p *mathParser) parseAddSub() (float64, error) {
	lhs, err := p.parseMulDiv()
	if err != nil {
		return 0, err
	}
	for {
		p.skip()
		if p.pos >= len(p.input) {
			break
		}
		op := p.input[p.pos]
		if op != '+' && op != '-' {
			break
		}
		p.pos++
		rhs, err := p.parseMulDiv()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			lhs += rhs
		} else {
			lhs -= rhs
		}
	}
	return lhs, nil
}

func (p *mathParser) parseMulDiv() (float64, error) {
	lhs, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		p.skip()
		if p.pos >= len(p.input) {
			break
		}
		op := p.input[p.pos]
		if op != '*' && op != '/' && op != '%' {
			break
		}
		p.pos++
		rhs, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		switch op {
		case '*':
			lhs *= rhs
		case '/':
			if rhs == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			lhs /= rhs
		case '%':
			if rhs == 0 {
				return 0, fmt.Errorf("modulo by zero")
			}
			lhs = math.Mod(lhs, rhs)
		}
	}
	return lhs, nil
}

func (p *mathParser) parseUnary() (float64, error) {
	p.skip()
	if p.pos < len(p.input) && p.input[p.pos] == '-' {
		p.pos++
		v, err := p.parseAtom()
		return -v, err
	}
	return p.parseAtom()
}

func (p *mathParser) parseAtom() (float64, error) {
	p.skip()
	if p.pos >= len(p.input) {
		return 0, fmt.Errorf("unexpected end of expression")
	}
	if p.input[p.pos] == '(' {
		p.pos++
		v, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		p.skip()
		if p.pos < len(p.input) && p.input[p.pos] == ')' {
			p.pos++
		}
		return v, nil
	}
	// Named functions: round(), floor(), ceil()
	for _, fn := range []struct {
		name string
		fn   func(float64) float64
	}{
		{"round", math.Round},
		{"floor", math.Floor},
		{"ceil", math.Ceil},
	} {
		if strings.HasPrefix(p.input[p.pos:], fn.name+"(") {
			p.pos += len(fn.name) + 1
			v, err := p.parseExpr()
			if err != nil {
				return 0, err
			}
			p.skip()
			if p.pos < len(p.input) && p.input[p.pos] == ')' {
				p.pos++
			}
			return fn.fn(v), nil
		}
	}
	start := p.pos
	for p.pos < len(p.input) && (p.input[p.pos] >= '0' && p.input[p.pos] <= '9' || p.input[p.pos] == '.') {
		p.pos++
	}
	if p.pos == start {
		return 0, fmt.Errorf("expected number near %q", p.input[p.pos:])
	}
	return strconv.ParseFloat(p.input[start:p.pos], 64)
}
