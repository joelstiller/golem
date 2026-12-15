package main

import (
	"context"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golem/internal/config"
	"golem/internal/mapper"
	"golem/internal/session"
	"golem/internal/telnet"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx           context.Context
	mu            sync.Mutex
	sess          *session.Session
	conn          *telnet.Conn
	logFile       *os.File
	mapper        *mapper.Mapper
	rawANSI       bool   // when true, escape sequences are shown as visible text
	startupScript string // path of the script loaded on connect, used by @reload
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	for _, sub := range []string{"scripts", "logs", "maps"} {
		os.MkdirAll(config.ExeRelPath(sub), 0o755) //nolint:errcheck
	}
	s := config.LoadSettings()
	if s.LogSessions {
		purgeOldLogs(s.LogDir, s.LogRetainDays)
	}
	for _, char := range config.LoadCharacters() {
		if char.LogSessions {
			purgeOldLogs(char.LogDir, char.LogRetainDays)
		}
	}
}

func purgeOldLogs(dir string, retainDays int) {
	if retainDays <= 0 || dir == "" {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -retainDays)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			os.Remove(filepath.Join(dir, e.Name())) //nolint:errcheck
		}
	}
}

func (a *App) GetHistory() []config.Connection {
	return config.LoadHistory()
}

func (a *App) GetSettings() config.Settings {
	return config.LoadSettings()
}

func (a *App) SaveSettings(s config.Settings) string {
	if err := config.SaveSettings(s); err != nil {
		return err.Error()
	}
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess != nil {
		sess.SetBarsDefault(s.HealthBars)
	}
	return ""
}

type connectOpts struct {
	host          string
	port          int
	ssl           bool
	label         string // used in log filename; defaults to host
	username      string
	password      string
	autoEnterGame bool
	startupScript string
	logSessions   bool
	logDir        string
	logRetainDays int
	gmcp          bool
}

// connectCore is the shared connection logic. Must be called under a.mu.
func (a *App) connectCore(opts connectOpts) string {
	if a.conn != nil {
		a.conn.Close()
		a.conn = nil
		a.sess = nil
	}
	if a.logFile != nil {
		a.logFile.Close()
		a.logFile = nil
	}

	tc, err := telnet.Dial(opts.host, opts.port, opts.ssl, opts.gmcp)
	if err != nil {
		return err.Error()
	}

	var logFile *os.File
	if opts.logSessions {
		logDir := opts.logDir
		if logDir == "" {
			logDir = config.ExeRelPath("logs")
		}
		os.MkdirAll(logDir, 0o755) //nolint:errcheck
		label := opts.label
		if label == "" {
			label = opts.host
		}
		stamp := time.Now().Format("2006-01-02_15-04-05")
		name := filepath.Join(logDir, fmt.Sprintf("golem-%s-%s.log", label, stamp))
		logFile, _ = os.Create(name)
	}
	a.logFile = logFile

	// One map per server, built from GMCP Room.Info as the player walks.
	a.mapper = mapper.New(mapPath(opts.host, opts.port))

	// Channels signalled by session sentinels to drive the reactive login goroutine.
	echoOffCh    := make(chan struct{}, 1) // server turned off echo (password prompt)
	nameCh       := make(chan struct{}, 1) // server showed a name/login prompt
	enterGameCh  := make(chan struct{}, 1) // server showed "Enter the game." menu
	reconnectCh  := make(chan struct{}, 1) // server showed "Reconnecting." (skips menu)
	// lineState carries ANSI SGR state across line boundaries (servers may open a
	// color before \n and close it on the next line, relying on terminal memory).
	lineState := &ansiLineState{}
	// Each side window carries its own colour state, for the same reason.
	var winMu sync.Mutex
	winStates := map[string]*ansiLineState{}

	a.conn = tc
	a.sess = session.New(tc, func(line string) {
		switch {
		case line == "\x00ECHO_OFF":
			select {
			case echoOffCh <- struct{}{}:
			default:
			}
			runtime.EventsEmit(a.ctx, "echo_off")
		case line == "\x00NAME_PROMPT":
			select {
			case nameCh <- struct{}{}:
			default:
			}
		case line == "\x00ENTER_GAME_PROMPT":
			select {
			case enterGameCh <- struct{}{}:
			default:
			}
		case line == "\x00RECONNECTING":
			select {
			case reconnectCh <- struct{}{}:
			default:
			}
		case line == "\x00ECHO_ON":
			runtime.EventsEmit(a.ctx, "echo_on")
		case strings.HasPrefix(line, "\x00BELL:"):
			runtime.EventsEmit(a.ctx, "bell", line[6:])
		case strings.HasPrefix(line, "\x00REPEAT_ENTER:"):
			runtime.EventsEmit(a.ctx, "repeat_enter", line[14:])
		case line == session.MapUpdate:
			runtime.EventsEmit(a.ctx, "map_update")
		case strings.HasPrefix(line, session.BarsPrefix):
			runtime.EventsEmit(a.ctx, "bars", line[len(session.BarsPrefix):])
		case strings.HasPrefix(line, session.WinOpenPrefix):
			runtime.EventsEmit(a.ctx, "window_open", line[len(session.WinOpenPrefix):])
		case strings.HasPrefix(line, session.WinClosePrefix):
			name := line[len(session.WinClosePrefix):]
			winMu.Lock()
			delete(winStates, name)
			winMu.Unlock()
			runtime.EventsEmit(a.ctx, "window_close", name)
		case strings.HasPrefix(line, session.WinLinePrefix):
			name, text, ok := strings.Cut(line[len(session.WinLinePrefix):], "\x00")
			if !ok {
				return
			}
			if logFile != nil {
				fmt.Fprintf(logFile, "[%s] %s\n", name, stripANSI(text))
			}
			a.mu.Lock()
			raw := a.rawANSI
			a.mu.Unlock()
			var rendered string
			if raw {
				rendered = ansiToRaw(text)
			} else {
				winMu.Lock()
				st := winStates[name]
				if st == nil {
					st = &ansiLineState{}
					winStates[name] = st
				}
				rendered = ansiToHTML(text, st)
				winMu.Unlock()
			}
			runtime.EventsEmit(a.ctx, "window_line", name, rendered)
		default:
			if logFile != nil {
				fmt.Fprintln(logFile, stripANSI(line))
			}
			a.mu.Lock()
			raw := a.rawANSI
			a.mu.Unlock()
			if raw {
				runtime.EventsEmit(a.ctx, "line", ansiToRaw(line))
			} else {
				runtime.EventsEmit(a.ctx, "line", ansiToHTML(line, lineState))
			}
		}
	}, a.mapper)
	a.sess.SetBarsDefault(config.LoadSettings().HealthBars)

	a.startupScript = opts.startupScript
	sess := a.sess
	go func() {
		if opts.startupScript != "" {
			sess.TryLoadScript(opts.startupScript)
		}
		sess.Run()
		runtime.EventsEmit(a.ctx, "disconnect", "Connection closed.")
		a.mu.Lock()
		a.conn = nil
		a.sess = nil
		if a.logFile != nil {
			a.logFile.Close()
			a.logFile = nil
		}
		a.mu.Unlock()
	}()

	// Reactive auto-login: wait for the server's name prompt, send username, then
	// wait for the password prompt (echo-off), send password.
	// Sends Enter every 2s to advance past any MOTD that requires keypress to continue.
	// On reconnect the server skips auth entirely — no name prompt means we time out cleanly.
	if opts.username != "" || opts.password != "" {
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			deadline := time.After(60 * time.Second)
		waitName:
			for {
				select {
				case <-nameCh:
					break waitName
				case <-ticker.C:
					sess.Input("") // press Enter to advance past MOTD pages
				case <-deadline:
					return // server never showed a name prompt (e.g. reconnect)
				}
			}
			if opts.username != "" {
				sess.Input(opts.username)
			}
			if opts.password == "" {
				// No stored password — user will type it manually.
				// Don't send any Enter presses (would interfere with typing).
				// Still watch for the enter-game menu so auto-enter works after manual login.
				if opts.autoEnterGame {
					select {
					case <-enterGameCh:
						sess.Input("1")
					case <-reconnectCh:
					case <-time.After(2 * time.Minute):
					}
				}
				return
			}

			select {
			case <-echoOffCh:
			case <-time.After(5 * time.Second):
				return
			}
			time.Sleep(200 * time.Millisecond)
			sess.Input(opts.password)

			// Phase 3: advance past post-login MOTD and auto-select "Enter the game."
			// Skipped if the server sends "Reconnecting." instead (reconnect path).
			if !opts.autoEnterGame {
				return
			}
			ticker2 := time.NewTicker(2 * time.Second)
			defer ticker2.Stop()
			deadline2 := time.After(20 * time.Second)
		waitEnter:
			for {
				select {
				case <-enterGameCh:
					sess.Input("1")
					break waitEnter
				case <-reconnectCh:
					break waitEnter // already in game
				case <-ticker2.C:
					sess.Input("") // advance past "press Return" MOTD prompts
				case <-deadline2:
					break waitEnter
				}
			}
		}()
	}

	return ""
}

// Connect dials the server using global settings. Returns "" on success, error on failure.
func (a *App) Connect(host string, port int, ssl bool) string {
	a.mu.Lock()
	defer a.mu.Unlock()

	conn := config.Connection{Host: host, Port: port, SSL: ssl}
	history := config.LoadHistory()
	config.SaveHistory(config.AddToHistory(history, conn))

	s := config.LoadSettings()
	return a.connectCore(connectOpts{
		host:          host,
		port:          port,
		ssl:           ssl,
		startupScript: s.StartupScript,
		logSessions:   s.LogSessions,
		logDir:        s.LogDir,
		logRetainDays: s.LogRetainDays,
		autoEnterGame: s.AutoEnterGame,
		gmcp:          !s.DisableGMCP,
	})
}

// ConnectCharacter connects using a saved character profile and auto-sends credentials.
func (a *App) ConnectCharacter(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()

	char, ok := config.FindCharacter(id)
	if !ok {
		return "character not found"
	}

	char.LastLogin = time.Now().UnixNano()
	_ = config.SaveCharacter(char)

	conn := config.Connection{Host: char.Host, Port: char.Port, SSL: char.SSL}
	history := config.LoadHistory()
	config.SaveHistory(config.AddToHistory(history, conn))

	s := config.LoadSettings()
	return a.connectCore(connectOpts{
		host:          char.Host,
		port:          char.Port,
		ssl:           char.SSL,
		label:         char.Name,
		username:      char.Username,
		password:      char.Password,
		autoEnterGame: s.AutoEnterGame,
		startupScript: char.StartupScript,
		logSessions:   char.LogSessions,
		logDir:        char.LogDir,
		logRetainDays: char.LogRetainDays,
		gmcp:          !char.DisableGMCP,
	})
}

// GetCharacters returns all saved character profiles sorted by most-recently used first.
func (a *App) GetCharacters() []config.Character {
	chars := config.LoadCharacters()
	sort.Slice(chars, func(i, j int) bool {
		return chars[i].LastLogin > chars[j].LastLogin
	})
	return chars
}

// SaveCharacter creates or updates a character profile.
func (a *App) SaveCharacter(c config.Character) string {
	if err := config.SaveCharacter(c); err != nil {
		return err.Error()
	}
	return ""
}

// DeleteCharacter removes a character profile by ID.
func (a *App) DeleteCharacter(id string) string {
	if err := config.DeleteCharacter(id); err != nil {
		return err.Error()
	}
	return ""
}

func (a *App) SendLine(text string) {
	if strings.TrimSpace(text) == "#rawansi" {
		a.mu.Lock()
		a.rawANSI = !a.rawANSI
		on := a.rawANSI
		a.mu.Unlock()
		msg := "[rawansi] off — ANSI codes rendered as colors"
		if on {
			msg = "[rawansi] on — ANSI escape sequences shown as text"
		}
		runtime.EventsEmit(a.ctx, "info", msg)
		return
	}
	// @reset — clear all script state (aliases, triggers, variables, …), load nothing.
	if strings.TrimSpace(text) == "@reset" {
		a.mu.Lock()
		sess := a.sess
		a.mu.Unlock()
		if sess == nil {
			runtime.EventsEmit(a.ctx, "info", "[reset] not connected")
			return
		}
		sess.Reset()
		runtime.EventsEmit(a.ctx, "info", "[reset] cleared all aliases, triggers, highlights, variables, binds and timers")
		return
	}
	// @reload <file> — clear all script state, then load that file instead of
	// the startup script.
	if fields := strings.Fields(text); len(fields) > 1 && fields[0] == "@reload" {
		file := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "@reload"))
		a.mu.Lock()
		sess := a.sess
		a.mu.Unlock()
		if sess == nil {
			runtime.EventsEmit(a.ctx, "info", "[reload] not connected")
			return
		}
		runtime.EventsEmit(a.ctx, "info", "[reload] loading "+file)
		if err := sess.LoadFresh(file); err != nil {
			runtime.EventsEmit(a.ctx, "info", "[reload] "+err.Error()+" — nothing was cleared")
		}
		return
	}
	if strings.TrimSpace(text) == "@reload" {
		a.mu.Lock()
		sess := a.sess
		script := a.startupScript
		a.mu.Unlock()
		if sess == nil {
			runtime.EventsEmit(a.ctx, "info", "[reload] not connected")
			return
		}
		if script == "" {
			runtime.EventsEmit(a.ctx, "info", "[reload] no startup script configured")
			return
		}
		sess.Reset()
		runtime.EventsEmit(a.ctx, "info", "[reload] reloading "+script)
		sess.TryLoadScript(script)
		return
	}
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess != nil {
		sess.Input(text)
	}
}

// SendLines sends several lines in the order given. The frontend calls are
// each handled on their own goroutine, so a walk sent as separate SendLine
// calls can reach the server out of order; one call keeps the steps in order.
func (a *App) SendLines(lines []string) {
	for _, line := range lines {
		a.SendLine(line)
	}
}

func (a *App) TriggerKey(key string) {
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess != nil {
		sess.TriggerBind(key)
	}
}

var mapNameRE = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// mapPath is where the map for a server is kept, next to the executable.
func mapPath(host string, port int) string {
	name := mapNameRE.ReplaceAllString(strings.ToLower(host), "_")
	if name == "" {
		name = "server"
	}
	return config.ExeRelPath(filepath.Join("maps", fmt.Sprintf("%s-%d.json", name, port)))
}

// GetMap returns all known rooms, zone names, and the current room ID.
func (a *App) GetMap() map[string]interface{} {
	a.mu.Lock()
	m := a.mapper
	sess := a.sess
	a.mu.Unlock()
	if m == nil {
		return map[string]interface{}{"rooms": map[int]*mapper.Room{}, "zone_names": map[int]string{}, "favorites": []int{}, "current": 0}
	}
	cur := 0
	if sess != nil {
		cur = m.CurrentID()
	}
	return map[string]interface{}{
		"rooms":      m.Rooms(),
		"zone_names": m.ZoneNames(),
		"mob_index":  m.MobIndex(),
		"favorites":  m.Favorites(),
		"current":    cur,
	}
}

// SetFavorite adds a room to the quick "go to" menu or takes it off. It
// returns an empty string, or the reason the room could not be added.
func (a *App) SetFavorite(roomID int, on bool) string {
	a.mu.Lock()
	m := a.mapper
	a.mu.Unlock()
	if m == nil {
		return "not connected"
	}
	if err := m.SetFavorite(roomID, on); err != nil {
		return err.Error()
	}
	return ""
}

// SetZoneName assigns a display name to a zone ID.
func (a *App) SetZoneName(zoneID int, name string) {
	a.mu.Lock()
	sess := a.sess
	a.mu.Unlock()
	if sess != nil && sess.Mapper() != nil {
		sess.Mapper().SetZoneName(zoneID, name)
	}
}

func (a *App) Disconnect() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.conn != nil {
		a.conn.Close()
	}
}

func mustHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

var ansiStripRE = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func stripANSI(s string) string { return ansiStripRE.ReplaceAllString(s, "") }

// ansiLineState carries ANSI SGR state across line boundaries.
// MUD servers often open a color before a newline and close it on the next line,
// relying on the terminal to remember the state between lines.
type ansiLineState struct {
	fg, bg string
	bold   bool
}

// ansiToHTML converts an ANSI-colored string to HTML with inline CSS spans.
// st is updated in place so callers can carry color state across line boundaries.
func ansiToHTML(raw string, st *ansiLineState) string {
	escaped := html.EscapeString(raw)

	var out strings.Builder
	openSpans := 0

	// Inherit color state from previous line.
	fg := st.fg
	bg := st.bg
	bold := st.bold

	closeAll := func() {
		for i := 0; i < openSpans; i++ {
			out.WriteString("</span>")
		}
		openSpans = 0
	}

	applyStyle := func() {
		style := ""
		if fg != "" {
			style += "color:" + fg + ";"
		}
		if bg != "" {
			style += "background:" + bg + ";"
		}
		if bold {
			style += "font-weight:bold;"
		}
		if style != "" {
			out.WriteString(`<span style="` + style + `">`)
			openSpans++
		}
	}

	// If inheriting active state from previous line, open a span immediately.
	applyStyle()

	i := 0
	for i < len(escaped) {
		// Wails html-escapes content, so look for literal ESC or already-escaped form.
		// html.EscapeString doesn't escape \x1b, so we can look for it directly.
		if escaped[i] == '\x1b' && i+1 < len(escaped) && escaped[i+1] == '[' {
			// find end of CSI sequence
			j := i + 2
			for j < len(escaped) && escaped[j] != 'm' {
				j++
			}
			if j >= len(escaped) {
				i++
				continue
			}
			seq := escaped[i+2 : j] // e.g. "0", "1;32", "38;2;255;0;0"
			i = j + 1

			closeAll()
			fg, bg, bold = processSGR(seq, fg, bg, bold)
			applyStyle()
			continue
		}
		out.WriteByte(escaped[i])
		i++
	}

	// Save state for the next line before closing spans.
	st.fg = fg
	st.bg = bg
	st.bold = bold

	closeAll()
	return out.String()
}

// ansiToRaw renders a line with ANSI escape sequences shown as visible grey text,
// so the user can inspect exactly what codes the server is sending.
func ansiToRaw(raw string) string {
	var out strings.Builder
	i := 0
	for i < len(raw) {
		if raw[i] == '\x1b' && i+1 < len(raw) && raw[i+1] == '[' {
			j := i + 2
			for j < len(raw) && (raw[j] < 'A' || raw[j] > 'Z') && (raw[j] < 'a' || raw[j] > 'z') {
				j++
			}
			if j < len(raw) {
				seq := html.EscapeString(raw[i+2 : j+1])
				out.WriteString(`<span style="color:#666;font-size:0.85em">ESC[` + seq + `</span>`)
				i = j + 1
				continue
			}
		}
		b := raw[i]
		switch b {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		default:
			out.WriteByte(b)
		}
		i++
	}
	return out.String()
}

// processSGR applies a semicolon-separated SGR sequence and returns the new state.
func processSGR(seq, fg, bg string, bold bool) (string, string, bool) {
	if seq == "" || seq == "0" {
		return "", "", false
	}

	parts := strings.Split(seq, ";")
	for idx := 0; idx < len(parts); idx++ {
		code, err := strconv.Atoi(parts[idx])
		if err != nil {
			continue
		}
		switch {
		case code == 0:
			fg, bg, bold = "", "", false
		case code == 1:
			bold = true
		case code == 22:
			bold = false
		case code >= 30 && code <= 37:
			fg = ansi8[code-30]
		case code == 39:
			fg = ""
		case code >= 40 && code <= 47:
			bg = ansi8[code-40]
		case code == 49:
			bg = ""
		case code >= 90 && code <= 97:
			fg = ansi8bright[code-90]
		case code >= 100 && code <= 107:
			bg = ansi8bright[code-100]
		case code == 38 && idx+1 < len(parts):
			mode, _ := strconv.Atoi(parts[idx+1])
			if mode == 2 && idx+4 < len(parts) {
				r, _ := strconv.Atoi(parts[idx+2])
				g, _ := strconv.Atoi(parts[idx+3])
				b, _ := strconv.Atoi(parts[idx+4])
				fg = fmt.Sprintf("rgb(%d,%d,%d)", r, g, b)
				idx += 4
			} else if mode == 5 && idx+2 < len(parts) {
				n, _ := strconv.Atoi(parts[idx+2])
				fg = ansi256[n]
				idx += 2
			}
		case code == 48 && idx+1 < len(parts):
			mode, _ := strconv.Atoi(parts[idx+1])
			if mode == 2 && idx+4 < len(parts) {
				r, _ := strconv.Atoi(parts[idx+2])
				g, _ := strconv.Atoi(parts[idx+3])
				b, _ := strconv.Atoi(parts[idx+4])
				bg = fmt.Sprintf("rgb(%d,%d,%d)", r, g, b)
				idx += 4
			} else if mode == 5 && idx+2 < len(parts) {
				n, _ := strconv.Atoi(parts[idx+2])
				bg = ansi256[n]
				idx += 2
			}
		}
	}
	return fg, bg, bold
}

var ansi8 = [8]string{
	"#1a1a1a", // 30 black
	"#cc3333", // 31 red
	"#33aa33", // 32 green
	"#aaaa33", // 33 yellow
	"#3355cc", // 34 blue
	"#aa33aa", // 35 magenta
	"#33aaaa", // 36 cyan
	"#aaaaaa", // 37 white
}

var ansi8bright = [8]string{
	"#555555", // 90 bright black (dark gray)
	"#ff5555", // 91 bright red
	"#55ff55", // 92 bright green
	"#ffff55", // 93 bright yellow
	"#5555ff", // 94 bright blue
	"#ff55ff", // 95 bright magenta
	"#55ffff", // 96 bright cyan
	"#ffffff", // 97 bright white
}

// ansi256 maps xterm 256-color indices to CSS hex colors.
var ansi256 = func() [256]string {
	var t [256]string
	// 0-7: standard colors
	for i := 0; i < 8; i++ {
		t[i] = ansi8[i]
	}
	// 8-15: bright colors
	for i := 0; i < 8; i++ {
		t[i+8] = ansi8bright[i]
	}
	// 16-231: 6x6x6 color cube
	for i := 16; i < 232; i++ {
		n := i - 16
		b := n % 6
		g := (n / 6) % 6
		r := n / 36
		cv := func(v int) int {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		t[i] = fmt.Sprintf("#%02x%02x%02x", cv(r), cv(g), cv(b))
	}
	// 232-255: grayscale
	for i := 232; i < 256; i++ {
		v := 8 + (i-232)*10
		t[i] = fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
	return t
}()
