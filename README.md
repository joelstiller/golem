# Golem

A lightweight MUD client built primarily for **[Dark Castle MUD](https://www.dcastle.org)**. Core features like auto-login, scripting, and the session logger are general-purpose, but some behaviours (login prompt detection, "Enter the game" automation) are tuned for Dark Castle and may not work as expected on other MUDs.

## Features

- ANSI color rendering
- Aliases, triggers, highlights, timers, and variables via the `.gs` scripting language
- Character profiles with reactive auto-login (name prompt → password → enter game)
- Session logging with configurable retention
- Bell sounds for alerts
- SSL/TLS connections
- Auto-mapper — builds a map from the server's GMCP room data as you walk; click a room to walk there, search for a room and walk to it, and keep up to five favorite rooms on a quick Go menu

---

## Installation

### Windows — prebuilt executable

1. Download `golem.exe` from the [Releases](../../releases) page.
2. Move it to a folder of your choice (e.g. `C:\golem\`).
3. Double-click `golem.exe` to launch it.

All data files (settings, characters, logs, scripts, maps) are stored next to the executable, so the installation is fully self-contained. Moving the folder moves everything with it.

> **Requirement:** Windows 10 or later (WebView2 runtime is included with Windows 11 and available via Windows Update on Windows 10).

---

### Linux — prebuilt binary

1. Download `golem-vX.Y.Z-linux-amd64.tar.gz` from the [Releases](../../releases) page.
2. Extract it somewhere you can write to, such as your home directory:
   ```sh
   tar xzf golem-v*-linux-amd64.tar.gz
   ```
3. Run it:
   ```sh
   cd golem-v*-linux-amd64 && ./golem
   ```

As on Windows, all data files live next to the executable.

golem uses the system GTK 3 and WebKitGTK 4.1 libraries, which most desktops already have. If it will not start, install them:

| Distro | Command |
|--------|---------|
| Linux Mint / Ubuntu / Debian | `sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0` |
| Arch / Manjaro / EndeavourOS | `sudo pacman -S gtk3 webkit2gtk-4.1` |
| Fedora | `sudo dnf install gtk3 webkit2gtk4.1` |

> **Requirement:** x86-64, Linux Mint 21+, Ubuntu 22.04+, Debian 12+, or current Arch.

---

### Linux / macOS — build from source

#### Prerequisites

- [Go 1.26+](https://go.dev/dl/)
- [Node.js 18+](https://nodejs.org/)
- [Wails v2 CLI](https://wails.io/docs/gettingstarted/installation)
- On Linux: `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`, `gcc` — and build with `wails build -tags webkit2_41`

Install the Wails CLI:

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@latest
```

#### Build

```sh
git clone https://github.com/joelstiller/golem.git
cd golem
wails build
```

The binary is written to `build/bin/golem` (or `golem.app` on macOS).

---

## Getting started

### Connecting

Enter a host and port on the launcher screen and click **Connect**, or set up a character profile (see below) and click its name to connect automatically.

### Character profiles

Click **+** on the launcher to create a character profile. Each profile stores:

- Connection details (host, port, SSL)
- Username and password for auto-login (login is fully automatic — name prompt and password prompt are detected reactively). **Passwords are stored in plaintext** in `characters.json` next to the executable — keep this file private.
- A startup script loaded automatically on connect
- Per-character session logging settings

Click a character's name to connect and log in automatically. Click the pencil icon to edit.

### Scripting

Scripts use the `.gs` extension and live in a `scripts\` folder next to the executable. Set a startup script in **Settings** to load it on every connect, or type `@read myscript.gs` while connected to load one manually.

See [SCRIPTING.md](SCRIPTING.md) for the full language reference, including aliases, triggers, timers, variables, and more.

### Keyboard shortcuts

| Key | Action |
|-----|--------|
| `Up` / `Down` | Cycle through command history |
| `Enter` | Send command |

---

## Settings

Open **Settings** (⚙) from the launcher or the **Settings** button in the menu bar while connected.

| Setting | Description |
|---------|-------------|
| Default host / port | Pre-filled values on the launcher |
| Scrollback limit | Number of lines kept in the output pane |
| Font / Font size | Terminal font and size |
| Startup script | Script loaded automatically on every connect |
| Auto enter game | Automatically select "Enter the game" after login (Dark Castle) |
| Bell sound | Default alert sound (`bell`, `ping`, `chime`, `blip`, `alert`, `none`) |
| Log sessions | Save terminal output to `.log` files |
| Log directory | Where log files are written (defaults to `logs\` next to the exe) |
| Log retention | Delete logs older than N days on startup (0 = keep forever) |

---

## VS Code syntax highlighting

A syntax highlighting extension for `.gs` script files is included in `tools/vscode-golem-gs/`.

Run the install script once from the repo root:

```powershell
.\tools\install-vscode-extension.ps1
```

This copies the extension into your VS Code extensions folder. Reload VS Code if it was already open (Ctrl+Shift+P → **Reload Window**). `.gs` files will then be highlighted with keywords, variables, blocks, and comments.

---

## Building from source (development)

```sh
# Start dev server with hot reload
wails dev

# Run Go tests
go test ./...

# Build release binary
wails build

# Build the Linux release tarball from Windows (needs Docker) → build\linux\
.\tools\build-linux.ps1
```
