# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Golem is a MUD (Multi-User Dungeon) client desktop application built with **Go** and **Wails** (Go + web UI framework). The backend is Go; the frontend is vanilla JavaScript with Vite. The two layers communicate via Wails IPC.

## Build & Run Commands

```powershell
# Install frontend deps and start dev server (hot-reload, opens app window)
wails dev

# Build production binary
wails build

# Frontend only (inside frontend/)
npm install
npm run build

# Run all Go tests
go test ./...

# Run tests for a specific package
go test ./internal/script/...
go test ./internal/trigger/...

# Run a single test by name
go test ./internal/script/... -run TestLexer
```

## Architecture

### Backend (`/`)
- **main.go** — Wails entry point; embeds `frontend/dist` into the binary
- **app.go** — `App` struct exposing all IPC methods to the frontend: `Connect`, `Disconnect`, `SendLine`, `GetSettings`, `SaveSettings`, `GetHistory`, `SaveHistory`

### Internal packages (`internal/`)
| Package | Role |
|---------|------|
| `telnet` | Raw TCP/SSL connection, IAC negotiation, MCCP2 compression, GMCP |
| `session` | Main event loop; pipes telnet events through aliases → triggers → highlights → timers → variables |
| `script` | Lexer + evaluator for the `.gs` scripting language (alias, trigger, var, math, if/else, timer, delay, bell, echo, send, read) |
| `alias` | Pattern matching with positional arg substitution ($1–$9, $0) |
| `trigger` | Glob-to-regex conversion, priority ordering, capture group support |
| `highlight` | Color-highlight rules applied to output lines |
| `timer` | Repeating and one-shot scheduled actions |
| `variable` | User variables with `$name` expansion |
| `gmcp` | Generic MUD Communication Protocol dispatcher |
| `config` | JSON persistence for settings and command history (stored next to the executable) |

### Frontend (`frontend/`)
- **src/main.js** — single file handling: connection launcher, terminal output, input history (↑↓), settings modal, Wails IPC calls, and bell audio synthesis via Web Audio API
- **index.html** — semantic layout: launcher pane, terminal pane, settings modal
- **vite.config.js** — minimal; outputs to `dist/`

### Data flow
```
User input → frontend SendLine() → app.go SendLine() → session.Input()
  → script evaluator → telnet.Send() OR local command execution

Telnet server → telnet.Conn events → session.Run() loop
  → alias/trigger/highlight processing → Wails EventsEmit → frontend terminal display
```

## Scripting Language

The `.gs` scripting format is documented in [SCRIPTING.md](SCRIPTING.md). Key points:
- Commands: `alias`, `trigger`, `var`, `math`, `if`/`else`, `timer`, `delay`, `bell`, `echo`, `send`, `read`
- Alias args: `$1`–`$9` positional, `$0` = full arg string
- Trigger patterns use glob syntax (converted to regex internally via `dlclark/regexp2`)
- Variables expand with `$varname` syntax anywhere in scripts

## Key Dependencies

- `github.com/wailsapp/wails/v2` — desktop app framework (Go + WebView2 on Windows)
- `github.com/dlclark/regexp2` — .NET-compatible regex for trigger patterns
