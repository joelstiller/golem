import { Connect, SendLine, SendLines, Disconnect, GetSettings, SaveSettings, GetMap, SetZoneName, SetFavorite, GetCharacters, SaveCharacter, DeleteCharacter, ConnectCharacter, TriggerKey } from '../wailsjs/go/main/App.js'
import { EventsOn } from '../wailsjs/runtime/runtime.js'
import {
  DIR_ABBREV, OPPOSITE,
  parseFastwalk, bfsPath as bfsPathPure,
  buildZoneGraph, dominantDir, layoutZones, layoutRooms,
  DIR_VEC, ZONE_DIR_VEC,
} from './map-logic.js'

// ── Elements ───────────────────────────────────────────────────────
const launcher       = document.getElementById('launcher')
const terminal       = document.getElementById('terminal')
const output         = document.getElementById('output')
const inputField     = document.getElementById('input')
const connectBtn     = document.getElementById('connect-btn')
const hostField      = document.getElementById('host')
const portField      = document.getElementById('port')
const sslField       = document.getElementById('ssl')
const errorEl        = document.getElementById('connect-error')
const settingsBtn    = document.getElementById('settings-btn')
const settingsOverlay= document.getElementById('settings-overlay')
const settingsClose  = document.getElementById('settings-close')
const settingsSave   = document.getElementById('settings-save')
const settingsError  = document.getElementById('settings-error')
const sDefHost       = document.getElementById('s-defhost')
const sDefPort       = document.getElementById('s-defport')
const sScrollback    = document.getElementById('s-scrollback')
const sFont          = document.getElementById('s-font')
const sFontSize      = document.getElementById('s-fontsize')
const sAutoEnter     = document.getElementById('s-autoenter')
const sGmcp          = document.getElementById('s-gmcp')
const sBars          = document.getElementById('s-bars')
const sLog           = document.getElementById('s-log')
const sLogDir        = document.getElementById('s-logdir')
const sLogDirGroup   = document.getElementById('s-logdir-group')
const sLogRetain     = document.getElementById('s-logretain')
const sLogRetainGroup= document.getElementById('s-logretain-group')
const sStartup       = document.getElementById('s-startup')
const sBell          = document.getElementById('s-bell')
const sBellPreview   = document.getElementById('s-bell-preview')
const menuSettings   = document.getElementById('menu-settings')
const menuMap        = document.getElementById('menu-map')
const menuDisconnect = document.getElementById('menu-disconnect')
const mapOverlay     = document.getElementById('map-overlay')

// ── Character elements ────────────────────────────────────────────
const charList        = document.getElementById('char-list')
const charEmpty       = document.getElementById('char-empty')
const charNewBtn      = document.getElementById('char-new-btn')
const charOverlay     = document.getElementById('char-overlay')
const charClose       = document.getElementById('char-close')
const charModalTitle  = document.getElementById('char-modal-title')
const charName        = document.getElementById('char-name')
const charHost        = document.getElementById('char-host')
const charPort        = document.getElementById('char-port')
const charSsl         = document.getElementById('char-ssl')
const charUsername    = document.getElementById('char-username')
const charPassword    = document.getElementById('char-password')
const charPwShow      = document.getElementById('char-pw-show')
const charScript      = document.getElementById('char-script')
const charGmcp        = document.getElementById('char-gmcp')
const charLog         = document.getElementById('char-log')
const charLogDirGroup = document.getElementById('char-logdir-group')
const charLogDir      = document.getElementById('char-logdir')
const charLogRetainGroup = document.getElementById('char-logretain-group')
const charLogRetain   = document.getElementById('char-logretain')
const charDelete      = document.getElementById('char-delete')
const charError       = document.getElementById('char-error')
const charSave        = document.getElementById('char-save')

// ── Input history ─────────────────────────────────────────────────
const MAX_HISTORY = 200
const inputHistory = []
let historyIdx = -1
let savedInput = ''
let repeatEnterMode = false

function pushHistory(line) {
  if (!line) return
  if (inputHistory[inputHistory.length - 1] === line) return
  inputHistory.push(line)
  if (inputHistory.length > MAX_HISTORY) inputHistory.shift()
  historyIdx = -1
}

// ── Views ─────────────────────────────────────────────────────────
function showTerminal() {
  launcher.style.display = 'none'
  terminal.style.display = 'flex'
  output.innerHTML = ''
  autoScroll = true
  clearPanes()
  renderBars([])
  requestAnimationFrame(() => inputField.focus())
}

function showLauncher(msg) {
  terminal.style.display = 'none'
  launcher.style.display = 'flex'
  menuMap.textContent = 'Map'
  hostField.focus()
  if (msg) setError(msg)
}

function setError(msg) {
  errorEl.textContent = msg
}

// ── Smart auto-scroll ─────────────────────────────────────────────
let autoScroll = true

output.addEventListener('scroll', () => {
  autoScroll = output.scrollTop + output.clientHeight >= output.scrollHeight - 4
})

// ── Output ────────────────────────────────────────────────────────
function appendLine(html) {
  const div = document.createElement('div')
  div.className = 'line'
  div.innerHTML = html
  output.appendChild(div)
  enforceScrollback()
  if (autoScroll) output.scrollTop = output.scrollHeight
}

// ── Health bars ───────────────────────────────────────────────────
// A strip across the top of the terminal: the player, then (if wanted) their
// group. The backend builds the list from GMCP and sends it whole each time.
const barsEl = document.getElementById('bars')

function renderBars(list) {
  barsEl.replaceChildren()
  if (!Array.isArray(list) || list.length === 0) {
    barsEl.style.display = 'none'
    return
  }
  for (const b of list) {
    const pct = b.maxhp > 0 ? Math.max(0, Math.min(100, Math.round(b.hp * 100 / b.maxhp))) : 0
    const el = document.createElement('div')
    el.className = 'hbar ' + (pct > 50 ? 'hbar-ok' : pct > 25 ? 'hbar-warn' : 'hbar-low')
    if (b.self)  el.classList.add('hbar-self')
    if (!b.here) el.classList.add('hbar-away')
    el.title = `${b.name}: ${b.hp} / ${b.maxhp} hp` + (b.here ? '' : ' (not in your room)')

    const fill = document.createElement('div')
    fill.className = 'hbar-fill'
    fill.style.width = pct + '%'

    const name = document.createElement('span')
    name.className = 'hbar-name'
    name.textContent = (b.leader ? '\u2605 ' : '') + b.name

    const val = document.createElement('span')
    val.className = 'hbar-pct'
    val.textContent = pct + '%'

    el.append(fill, name, val)
    barsEl.appendChild(el)
  }
  barsEl.style.display = 'flex'
  if (autoScroll) output.scrollTop = output.scrollHeight
}

// ── Side windows ──────────────────────────────────────────────────
// Scripts route lines here with `capture <name>` / `window <name> text`.
// Panes stack vertically in a column to the right of the main terminal; the
// column only exists while at least one pane is open.
const sidePanes    = document.getElementById('side-panes')
const sideSplitter = document.getElementById('side-splitter')
const terminalBody = document.getElementById('terminal-body')
const panes = new Map()   // name → { el, body, autoScroll }

const SIDE_WIDTH_KEY = 'golem.sideWidth'
const SIDE_MIN = 180, MAIN_MIN = 260

function setSideWidth(px) {
  const max = Math.max(SIDE_MIN, terminalBody.clientWidth - MAIN_MIN)
  sidePanes.style.width = Math.min(Math.max(px, SIDE_MIN), max) + 'px'
}

function syncSideColumn() {
  const show = panes.size > 0
  const was = sidePanes.style.display !== 'none'
  sidePanes.style.display = show ? 'flex' : 'none'
  sideSplitter.style.display = show ? 'block' : 'none'
  if (show && !was) {
    const saved = parseInt(localStorage.getItem(SIDE_WIDTH_KEY))
    setSideWidth(saved || Math.round(terminalBody.clientWidth * 0.4))
  }
  // The main pane just changed width and re-wrapped; stay pinned to the bottom.
  if (show !== was && autoScroll) output.scrollTop = output.scrollHeight
}

function openPane(name) {
  let pane = panes.get(name)
  if (pane) return pane
  const el = document.createElement('div')
  el.className = 'side-pane'
  const header = document.createElement('div')
  header.className = 'side-pane-header'
  const title = document.createElement('span')
  title.className = 'side-pane-title'
  title.textContent = name
  const clearBtn = document.createElement('button')
  clearBtn.className = 'icon-btn side-pane-btn'
  clearBtn.title = 'Clear'
  clearBtn.textContent = 'clear'
  const closeBtn = document.createElement('button')
  closeBtn.className = 'icon-btn side-pane-btn'
  closeBtn.title = 'Close (reopens when a new line arrives)'
  closeBtn.textContent = '\u2715'
  header.append(title, clearBtn, closeBtn)
  const body = document.createElement('div')
  body.className = 'side-pane-body'
  el.append(header, body)
  sidePanes.appendChild(el)

  pane = { el, body, autoScroll: true }
  body.addEventListener('scroll', () => {
    pane.autoScroll = body.scrollTop + body.clientHeight >= body.scrollHeight - 4
  })
  clearBtn.addEventListener('click', () => { body.innerHTML = ''; pane.autoScroll = true })
  closeBtn.addEventListener('click', () => closePane(name))
  panes.set(name, pane)
  syncSideColumn()
  return pane
}

function closePane(name) {
  const pane = panes.get(name)
  if (!pane) return
  pane.el.remove()
  panes.delete(name)
  syncSideColumn()
}

function clearPanes() {
  for (const name of [...panes.keys()]) closePane(name)
}

function appendPaneLine(name, html) {
  const pane = openPane(name)
  const div = document.createElement('div')
  div.className = 'line'
  div.innerHTML = html
  pane.body.appendChild(div)
  const limit = currentSettings ? currentSettings.scrollback_limit : 5000
  while (pane.body.childElementCount > limit) pane.body.removeChild(pane.body.firstChild)
  if (pane.autoScroll) pane.body.scrollTop = pane.body.scrollHeight
}

// Drag the divider to resize the side column.
sideSplitter.addEventListener('mousedown', e => {
  e.preventDefault()
  document.body.classList.add('side-resizing')
  const move = ev => setSideWidth(terminalBody.getBoundingClientRect().right - ev.clientX)
  const up = () => {
    document.body.classList.remove('side-resizing')
    window.removeEventListener('mousemove', move)
    window.removeEventListener('mouseup', up)
    localStorage.setItem(SIDE_WIDTH_KEY, parseInt(sidePanes.style.width))
    if (autoScroll) output.scrollTop = output.scrollHeight
  }
  window.addEventListener('mousemove', move)
  window.addEventListener('mouseup', up)
})
window.addEventListener('resize', () => {
  if (panes.size > 0) setSideWidth(parseInt(sidePanes.style.width) || SIDE_MIN)
})

// ── Wails events ──────────────────────────────────────────────────
EventsOn('window_open',  name => openPane(name))
EventsOn('window_close', name => closePane(name))
EventsOn('window_line',  (name, html) => appendPaneLine(name, html))
EventsOn('line', html => appendLine(html))
EventsOn('map_update', () => { if (mapOverlay.style.display !== 'none') refreshMap() })
EventsOn('bars', json => {
  try { renderBars(JSON.parse(json)) } catch { renderBars([]) }
})
EventsOn('info', text => appendLine('<span style="color:#55aaff">' + escapeHTML(text) + '</span>'))
EventsOn('disconnect', reason => {
  closeMap()
  mapData   = { rooms: {}, zone_names: {}, current: 0 }
  mapLayout = {}
  showLauncher(reason || 'Connection closed.')
})
EventsOn('echo_off',      () => { inputField.type = 'password' })
EventsOn('echo_on',       () => { inputField.type = 'text' })
EventsOn('bell',          sound => playBell(sound || null))
EventsOn('repeat_enter',  state => { repeatEnterMode = state === 'on' })

function escapeHTML(s) {
  return s.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;')
}

let _audioCtx = null
function getAudioCtx() {
  if (!_audioCtx || _audioCtx.state === 'closed') _audioCtx = new AudioContext()
  if (_audioCtx.state === 'suspended') _audioCtx.resume()
  return _audioCtx
}

const bellSounds = {
  bell: ctx => {
    const t = ctx.currentTime
    // attack transient — the clapper strike
    const click = ctx.createOscillator(), clickGain = ctx.createGain()
    click.connect(clickGain); clickGain.connect(ctx.destination)
    click.type = 'sine'; click.frequency.value = 3000
    clickGain.gain.setValueAtTime(0.35, t)
    clickGain.gain.exponentialRampToValueAtTime(0.001, t + 0.018)
    click.start(t); click.stop(t + 0.018)
    // fundamental — 660Hz, long ring
    const osc1 = ctx.createOscillator(), gain1 = ctx.createGain()
    osc1.connect(gain1); gain1.connect(ctx.destination)
    osc1.type = 'sine'; osc1.frequency.value = 660
    gain1.gain.setValueAtTime(0.45, t)
    gain1.gain.exponentialRampToValueAtTime(0.001, t + 1.8)
    osc1.start(t); osc1.stop(t + 1.8)
    // inharmonic partial (~2.76×) — decays faster
    const osc2 = ctx.createOscillator(), gain2 = ctx.createGain()
    osc2.connect(gain2); gain2.connect(ctx.destination)
    osc2.type = 'sine'; osc2.frequency.value = 1820
    gain2.gain.setValueAtTime(0.2, t)
    gain2.gain.exponentialRampToValueAtTime(0.001, t + 0.7)
    osc2.start(t); osc2.stop(t + 0.7)
    // high shimmer — very short
    const osc3 = ctx.createOscillator(), gain3 = ctx.createGain()
    osc3.connect(gain3); gain3.connect(ctx.destination)
    osc3.type = 'sine'; osc3.frequency.value = 2640
    gain3.gain.setValueAtTime(0.1, t)
    gain3.gain.exponentialRampToValueAtTime(0.001, t + 0.25)
    osc3.start(t); osc3.stop(t + 0.25)
  },
  ping: ctx => {
    // sonar ping: pure sine with slight downward frequency drift
    const t = ctx.currentTime
    const osc = ctx.createOscillator(), gain = ctx.createGain()
    osc.connect(gain); gain.connect(ctx.destination)
    osc.type = 'sine'
    osc.frequency.setValueAtTime(1100, t)
    osc.frequency.exponentialRampToValueAtTime(820, t + 1.3)
    gain.gain.setValueAtTime(0.45, t)
    gain.gain.exponentialRampToValueAtTime(0.001, t + 1.4)
    osc.start(t); osc.stop(t + 1.4)
  },
  chime: ctx => {
    const play = (freq, when) => {
      const osc = ctx.createOscillator(), gain = ctx.createGain()
      osc.connect(gain); gain.connect(ctx.destination)
      osc.type = 'sine'; osc.frequency.value = freq
      gain.gain.setValueAtTime(0.3, when)
      gain.gain.exponentialRampToValueAtTime(0.001, when + 0.35)
      osc.start(when); osc.stop(when + 0.35)
    }
    play(523, ctx.currentTime)
    play(784, ctx.currentTime + 0.2)
  },
  blip: ctx => {
    const osc = ctx.createOscillator(), gain = ctx.createGain()
    osc.connect(gain); gain.connect(ctx.destination)
    osc.type = 'sine'; osc.frequency.value = 440
    gain.gain.setValueAtTime(0.25, ctx.currentTime)
    gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.08)
    osc.start(); osc.stop(ctx.currentTime + 0.08)
  },
  alert: ctx => {
    // siren: sawtooth sweep 600→1200→600, two cycles
    const osc = ctx.createOscillator(), gain = ctx.createGain()
    osc.connect(gain); gain.connect(ctx.destination)
    osc.type = 'sawtooth'
    const t = ctx.currentTime
    osc.frequency.setValueAtTime(600, t)
    osc.frequency.linearRampToValueAtTime(1200, t + 0.25)
    osc.frequency.linearRampToValueAtTime(600,  t + 0.5)
    osc.frequency.linearRampToValueAtTime(1200, t + 0.75)
    osc.frequency.linearRampToValueAtTime(600,  t + 1.0)
    gain.gain.setValueAtTime(0.22, t)
    gain.gain.setValueAtTime(0.22, t + 0.95)
    gain.gain.exponentialRampToValueAtTime(0.001, t + 1.1)
    osc.start(t); osc.stop(t + 1.1)
  },
  none: () => {},
}

function playBell(sound) {
  const name = sound || (currentSettings && currentSettings.bell_sound) || 'bell'
  const fn = bellSounds[name] || bellSounds.bell
  try {
    fn(getAudioCtx())
  } catch (e) {
    // audio not available — silently ignore
  }
}

// ── Connect ───────────────────────────────────────────────────────
async function doConnect(host, port, ssl) {
  if (!host) { setError('Host is required.'); return }
  if (!port || port < 1 || port > 65535) { setError('Port must be between 1 and 65535.'); return }
  setError('')
  connectBtn.disabled = true
  connectBtn.textContent = 'Connecting…'
  const err = await Connect(host, port, ssl)
  connectBtn.disabled = false
  connectBtn.textContent = 'Connect'
  if (err) {
    setError(err)
  } else {
    showTerminal()
  }
}

connectBtn.addEventListener('click', () => {
  doConnect(hostField.value.trim(), parseInt(portField.value) || 23, sslField.checked)
})

hostField.addEventListener('keydown', e => {
  if (e.key === 'Enter') portField.focus()
})
portField.addEventListener('keydown', e => {
  if (e.key === 'Enter') doConnect(hostField.value.trim(), parseInt(portField.value) || 23, sslField.checked)
})


// ── Bind key resolution ───────────────────────────────────────────
const _numpadCodes = {
  Numpad0: 'kp0', Numpad1: 'kp1', Numpad2: 'kp2', Numpad3: 'kp3',
  Numpad4: 'kp4', Numpad5: 'kp5', Numpad6: 'kp6', Numpad7: 'kp7',
  Numpad8: 'kp8', Numpad9: 'kp9', NumpadDecimal: 'kp.',
  NumpadAdd: 'kp+', NumpadSubtract: 'kp-',
  NumpadMultiply: 'kp*', NumpadDivide: 'kp/',
}
const _specialCodes = {
  Home: 'home', End: 'end', Insert: 'ins', Delete: 'del', PrintScreen: 'printscreen',
}

// Returns the bind key name for a keydown event, or null if not bindable.
function getBindKey(e) {
  if (_numpadCodes[e.code]) return _numpadCodes[e.code]
  if (e.altKey && !e.ctrlKey && !e.metaKey) {
    if (e.code.startsWith('Key'))   return 'alt+' + e.code.slice(3).toLowerCase()
    if (e.code.startsWith('Digit')) return 'alt+' + e.code.slice(5)
    if (/^F\d+$/.test(e.code))     return 'alt+' + e.code.toLowerCase()
    if (_specialCodes[e.code])      return 'alt+' + _specialCodes[e.code]
    return null
  }
  if (!e.altKey && !e.ctrlKey && !e.metaKey) {
    if (/^F\d+$/.test(e.code))  return e.code.toLowerCase()
    if (_specialCodes[e.code])  return _specialCodes[e.code]
  }
  return null
}

// ── Terminal input ────────────────────────────────────────────────
inputField.addEventListener('keydown', e => {
  const bindKey = getBindKey(e)
  if (bindKey !== null) {
    e.preventDefault()
    TriggerKey(bindKey)
    return
  }
  if (e.key === 'Enter') {
    const masked = inputField.type === 'password'
    let line = inputField.value
    inputField.value = ''
    historyIdx = -1
    savedInput = ''
    if (!masked && !line && repeatEnterMode && inputHistory.length > 0)
      line = inputHistory[inputHistory.length - 1]
    if (!masked) pushHistory(line)
    const fwDirs = !masked && parseFastwalk(line)
    if (fwDirs) {
      sendFastwalk(fwDirs)
    } else {
      SendLine(line)
      if (masked) inputField.type = 'text'
    }
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (inputHistory.length === 0) return
    if (historyIdx === -1) {
      savedInput = inputField.value
      historyIdx = inputHistory.length - 1
    } else if (historyIdx > 0) {
      historyIdx--
    }
    inputField.value = inputHistory[historyIdx]
  } else if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (historyIdx === -1) return
    if (historyIdx < inputHistory.length - 1) {
      historyIdx++
      inputField.value = inputHistory[historyIdx]
    } else {
      historyIdx = -1
      inputField.value = savedInput
    }
  } else if (e.key === 'PageUp') {
    e.preventDefault()
    output.scrollTop -= output.clientHeight * 0.8
  } else if (e.key === 'PageDown') {
    e.preventDefault()
    output.scrollTop += output.clientHeight * 0.8
  }
})

// ── Swallow the bare Alt key ──────────────────────────────────────
// An unhandled lone Alt is forwarded by WebView2 to the host window, where
// Win32 turns it into SC_KEYMENU and enters the menu-modal loop. That loop runs
// its own message pump on the main thread and starves the Wails event bridge, so
// terminal output stops arriving until a click dismisses it. Golem has no window
// menu for Alt to open, so drop it. Capture phase, on window: the freeze happens
// wherever focus is, not just in the input field. alt+<key> binds are unaffected —
// those arrive as their own keydown with altKey set.
for (const type of ['keydown', 'keyup']) {
  window.addEventListener(type, e => {
    if (e.key === 'Alt') e.preventDefault()
  }, true)
}

// ── Click anywhere in terminal → focus input (unless selecting text) ─
terminal.addEventListener('mouseup', () => {
  if (!window.getSelection().toString()) {
    inputField.focus()
  }
})

// ── Settings ──────────────────────────────────────────────────────
let currentSettings = null

function applySettings(s) {
  document.documentElement.style.setProperty('--font-family', s.font_family || 'Cascadia Code, Cascadia Mono, Consolas, monospace')
  document.documentElement.style.setProperty('--font-size', (s.font_size || 14) + 'px')
  const logVisible = s.log_sessions ? '' : 'none'
  sLogDirGroup.style.display = logVisible
  sLogRetainGroup.style.display = logVisible
}

async function openSettings() {
  currentSettings = await GetSettings()
  sDefHost.value    = currentSettings.default_host
  sDefPort.value    = currentSettings.default_port
  sScrollback.value = currentSettings.scrollback_limit
  sFont.value       = currentSettings.font_family
  sFontSize.value   = currentSettings.font_size
  sAutoEnter.checked = currentSettings.auto_enter_game ?? true
  sGmcp.checked      = !currentSettings.disable_gmcp
  sBars.value        = currentSettings.health_bars || 'off'
  sLog.checked       = currentSettings.log_sessions
  sLogDir.value      = currentSettings.log_dir
  sLogRetain.value   = currentSettings.log_retain_days ?? 30
  sStartup.value     = currentSettings.startup_script || ''
  sBell.value        = currentSettings.bell_sound || 'bell'
  const logVisible = currentSettings.log_sessions ? '' : 'none'
  sLogDirGroup.style.display = logVisible
  sLogRetainGroup.style.display = logVisible
  settingsError.textContent = ''
  settingsOverlay.style.display = 'flex'
}

function closeSettings() {
  settingsOverlay.style.display = 'none'
}

sBellPreview.addEventListener('click', () => playBell(sBell.value))
settingsBtn.addEventListener('click', openSettings)

// ── Menu bar ──────────────────────────────────────────────────────
menuSettings.addEventListener('click', openSettings)

menuMap.addEventListener('click', () => {
  mapOverlay.style.display !== 'none' ? closeMap() : openMap()
})

menuDisconnect.addEventListener('click', () => Disconnect())
settingsClose.addEventListener('click', closeSettings)
sLog.addEventListener('change', () => {
  const v = sLog.checked ? '' : 'none'
  sLogDirGroup.style.display = v
  sLogRetainGroup.style.display = v
})

settingsSave.addEventListener('click', async () => {
  const s = {
    default_host:     sDefHost.value.trim(),
    default_port:     parseInt(sDefPort.value) || 6969,
    scrollback_limit: parseInt(sScrollback.value) || 5000,
    log_sessions:     sLog.checked,
    log_dir:          sLogDir.value.trim(),
    log_retain_days:  parseInt(sLogRetain.value) || 0,
    startup_script:   sStartup.value.trim(),
    auto_enter_game:  sAutoEnter.checked,
    disable_gmcp:     !sGmcp.checked,
    health_bars:      sBars.value,
    bell_sound:       sBell.value,
    font_family:      sFont.value,
    font_size:        parseInt(sFontSize.value) || 14,
  }
  const err = await SaveSettings(s)
  if (err) { settingsError.textContent = err; return }
  currentSettings = s
  applySettings(s)
  closeSettings()
})

// ── Characters ────────────────────────────────────────────────────
let characters = []
let editingCharId = null

async function loadCharacters() {
  characters = await GetCharacters() || []
  renderCharList()
}

function renderCharList() {
  // Remove all items except the empty-state placeholder
  Array.from(charList.querySelectorAll('li.char-item')).forEach(el => el.remove())
  if (!characters.length) {
    charEmpty.style.display = ''
    return
  }
  charEmpty.style.display = 'none'
  characters.forEach(char => {
    const li = document.createElement('li')
    li.className = 'char-item'
    li.innerHTML =
      `<div class="char-info">` +
        `<span class="char-name">${escapeHTML(char.name)}</span>` +
        `<span class="char-server">${escapeHTML(char.host)}:${char.port}</span>` +
      `</div>` +
      `<button class="icon-btn char-edit-btn" title="Edit character">&#9998;</button>`
    li.querySelector('.char-edit-btn').addEventListener('click', e => {
      e.stopPropagation()
      openCharModal(char)
    })
    li.addEventListener('click', () => doConnectCharacter(char.id))
    charList.appendChild(li)
  })
}

function openCharModal(char) {
  editingCharId = char ? char.id : null
  charModalTitle.textContent = char ? 'Edit Character' : 'New Character'
  charName.value     = char ? char.name : ''
  charHost.value     = char ? char.host : (hostField.value.trim() || currentSettings?.default_host || '')
  charPort.value     = char ? char.port : (parseInt(portField.value) || currentSettings?.default_port || 6969)
  charSsl.checked    = char ? char.ssl  : sslField.checked
  charUsername.value = char ? char.username : ''
  charPassword.value = char ? char.password : ''
  charPassword.type  = 'password'
  charPwShow.textContent = 'Show'
  charScript.value   = char ? char.startup_script : ''
  charGmcp.checked   = char ? !char.disable_gmcp : !currentSettings?.disable_gmcp
  charLog.checked    = char ? char.log_sessions : false
  charLogDir.value   = char ? char.log_dir : ''
  charLogRetain.value = char ? char.log_retain_days : 30
  const logV = charLog.checked ? '' : 'none'
  charLogDirGroup.style.display    = logV
  charLogRetainGroup.style.display = logV
  charDelete.style.display = char ? '' : 'none'
  charError.textContent = ''
  charOverlay.style.display = 'flex'
  charName.focus()
}

function closeCharModal() {
  charOverlay.style.display = 'none'
}

async function doConnectCharacter(id) {
  setError('')
  const err = await ConnectCharacter(id)
  if (err) {
    setError(err)
  } else {
    showTerminal()
  }
}

charNewBtn.addEventListener('click', () => openCharModal(null))
charClose.addEventListener('click', closeCharModal)

charPwShow.addEventListener('click', () => {
  const showing = charPassword.type === 'text'
  charPassword.type = showing ? 'password' : 'text'
  charPwShow.textContent = showing ? 'Show' : 'Hide'
})

charLog.addEventListener('change', () => {
  const v = charLog.checked ? '' : 'none'
  charLogDirGroup.style.display    = v
  charLogRetainGroup.style.display = v
})

charDelete.addEventListener('click', async () => {
  if (!editingCharId) return
  const err = await DeleteCharacter(editingCharId)
  if (err) { charError.textContent = err; return }
  closeCharModal()
  await loadCharacters()
})

charSave.addEventListener('click', async () => {
  const c = {
    id:             editingCharId || '',
    name:           charName.value.trim(),
    host:           charHost.value.trim(),
    port:           parseInt(charPort.value) || 6969,
    ssl:            charSsl.checked,
    username:       charUsername.value,
    password:       charPassword.value,
    startup_script: charScript.value.trim(),
    disable_gmcp:   !charGmcp.checked,
    log_sessions:   charLog.checked,
    log_dir:        charLogDir.value.trim(),
    log_retain_days: parseInt(charLogRetain.value) || 0,
  }
  if (!c.name) { charError.textContent = 'Character name is required.'; return }
  if (!c.host) { charError.textContent = 'Host is required.'; return }
  if (c.port < 1 || c.port > 65535) { charError.textContent = 'Port must be between 1 and 65535.'; return }
  if (!c.host) { charError.textContent = 'Host is required.'; return }
  const err = await SaveCharacter(c)
  if (err) { charError.textContent = err; return }
  closeCharModal()
  await loadCharacters()
})

// Load characters on startup.
loadCharacters()

// ── Scrollback enforcement ─────────────────────────────────────────
function enforceScrollback() {
  const limit = currentSettings ? currentSettings.scrollback_limit : 5000
  while (output.childElementCount > limit) {
    output.removeChild(output.firstChild)
  }
}

// ── Fastwalk ──────────────────────────────────────────────────────
// parseFastwalk and DIR_ABBREV imported from ./map-logic.js

// Send a list of direction abbreviations rapidly (10 ms apart).
// All the steps go in one call: separate SendLine calls are handled
// concurrently on the Go side and could reach the server out of order.
function sendFastwalk(dirs) {
  SendLines(dirs)
}

// ── Map ────────────────────────────────────────────────────────────
const mapBack          = document.getElementById('map-back')
const mapZoneTitleWrap = document.getElementById('map-zone-title-wrap')
const mapZoneTitle     = document.getElementById('map-zone-title')
const mapZoneRenameBtn = document.getElementById('map-zone-rename-btn')
const mapSearch        = document.getElementById('map-search')
const mapSearchResults = document.getElementById('map-search-results')
const mapCanvasWrap    = document.getElementById('map-canvas-wrap')
const mapCanvas        = document.getElementById('map-canvas')
const mapTooltip       = document.getElementById('map-tooltip')
const mapCtx           = mapCanvas.getContext('2d')

// Room canvas grid constants
const CELL_W = 130, CELL_H = 65
const ROOM_W = 108, ROOM_H = 28

// Direction of the stub drawn for an exit whose destination is not shown.
const STUB_VEC = {
  north: [0, -1], south: [0, 1], east: [1, 0], west: [-1, 0],
  up: [0.6, -1], down: [-0.6, 1],
}

// Zone canvas grid constants
const ZONE_CELL_W = 220, ZONE_CELL_H = 110
const ZONE_W = 170, ZONE_H = 58

// DIR_VEC, ZONE_DIR_VEC, OPPOSITE imported from ./map-logic.js

let mapData        = { rooms: {}, zone_names: {}, mob_index: [], current: 0 }
let mapLayout      = {}   // roomID → {gx, gy} for current zone view
let zoneLayout     = {}   // zoneID → {gx, gy}
let zoneConns      = {}   // zoneID → [connected zoneIDs]
let zoneRoomCounts = {}   // zoneID → room count
let mapPan         = { x: 0, y: 0 }
let mapZoom        = 1
let mapDrag        = null
let didDrag        = false
let mapPollId      = null
let mapView        = 'zones'  // 'zones' | 'rooms'
let activeZoneID   = null

// ── Helpers ───────────────────────────────────────────────────────

function zoneName(zid) {
  return mapData.zone_names[zid] || `Zone ${zid}`
}

function currentZoneID() {
  const r = mapData.rooms[mapData.current]
  return r ? r.zone_id : null
}

// ── Zone graph layout ─────────────────────────────────────────────
// buildZoneGraph, dominantDir, layoutZones, layoutRooms imported from ./map-logic.js

function buildAndLayoutZones() {
  const rooms = mapData.rooms
  const { adj, dirVotes, counts } = buildZoneGraph(rooms)

  const zids = Object.keys(adj).map(Number)
  if (!zids.length) { zoneLayout = {}; zoneConns = {}; zoneRoomCounts = {}; return }

  const startZone = currentZoneID() ?? zids[0]
  zoneLayout     = layoutZones(adj, dirVotes, startZone)
  zoneConns      = Object.fromEntries(Object.entries(adj).map(([z, s]) => [z, [...s]]))
  zoneRoomCounts = counts
}

function layoutZoneRooms(zoneID) {
  const allRooms = mapData.rooms
  const zoneRooms = {}
  for (const [id, r] of Object.entries(allRooms)) {
    if (r.zone_id === zoneID) zoneRooms[id] = r
  }
  const ids = Object.keys(zoneRooms).map(Number)
  if (!ids.length) return {}
  const filtered = {}
  for (const [id, r] of Object.entries(zoneRooms)) {
    filtered[id] = {
      ...r,
      exits: Object.fromEntries(
        Object.entries(r.exits).filter(([_, dest]) => dest && zoneRooms[dest])
      ),
    }
  }
  const startID = mapData.current && zoneRooms[mapData.current] ? mapData.current : ids[0]
  return layoutRooms(filtered, startID)
}

// ── Canvas utilities ──────────────────────────────────────────────

function worldToCanvas(gx, gy) {
  return { x: mapPan.x + gx * CELL_W * mapZoom, y: mapPan.y + gy * CELL_H * mapZoom }
}

function zoneToCanvas(gx, gy) {
  return { x: mapPan.x + gx * ZONE_CELL_W * mapZoom, y: mapPan.y + gy * ZONE_CELL_H * mapZoom }
}

function roundRect(ctx, x, y, w, h, r) {
  ctx.beginPath()
  ctx.moveTo(x + r, y); ctx.lineTo(x + w - r, y)
  ctx.quadraticCurveTo(x + w, y, x + w, y + r); ctx.lineTo(x + w, y + h - r)
  ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h); ctx.lineTo(x + r, y + h)
  ctx.quadraticCurveTo(x, y + h, x, y + h - r); ctx.lineTo(x, y + r)
  ctx.quadraticCurveTo(x, y, x + r, y); ctx.closePath()
}

function fitText(ctx, text, maxW) {
  if (ctx.measureText(text).width <= maxW) return text
  while (text.length > 1 && ctx.measureText(text + '…').width > maxW) text = text.slice(0, -1)
  return text + '…'
}

// ── Draw ──────────────────────────────────────────────────────────

function drawZones() {
  const W = mapCanvas.width, H = mapCanvas.height
  mapCtx.clearRect(0, 0, W, H)
  mapCtx.fillStyle = '#0a0a0a'; mapCtx.fillRect(0, 0, W, H)

  if (!Object.keys(zoneLayout).length) {
    mapCtx.fillStyle = '#444'; mapCtx.font = '13px monospace'
    mapCtx.textAlign = 'center'; mapCtx.textBaseline = 'middle'
    mapCtx.fillText('No rooms mapped yet.', W / 2, H / 2)
    return
  }

  const curZone = currentZoneID()

  // Edges
  const drawn = new Set()
  for (const [zidStr, pos] of Object.entries(zoneLayout)) {
    const zid = parseInt(zidStr), c1 = zoneToCanvas(pos.gx, pos.gy)
    for (const nid of (zoneConns[zid] || [])) {
      if (!zoneLayout[nid]) continue
      const ek = [Math.min(zid, nid), Math.max(zid, nid)].join('-')
      if (drawn.has(ek)) continue; drawn.add(ek)
      const c2 = zoneToCanvas(zoneLayout[nid].gx, zoneLayout[nid].gy)
      mapCtx.beginPath(); mapCtx.moveTo(c1.x, c1.y); mapCtx.lineTo(c2.x, c2.y)
      mapCtx.strokeStyle = '#3a6e3a'; mapCtx.lineWidth = 2; mapCtx.setLineDash([])
      mapCtx.stroke()
    }
  }

  // Nodes
  const zw = ZONE_W * mapZoom, zh = ZONE_H * mapZoom
  for (const [zidStr, pos] of Object.entries(zoneLayout)) {
    const zid = parseInt(zidStr), c = zoneToCanvas(pos.gx, pos.gy)
    const x = c.x - zw / 2, y = c.y - zh / 2, isCur = zid === curZone
    if (isCur) {
      mapCtx.shadowColor = '#00ff44'
      mapCtx.shadowBlur = 20 * mapZoom
    }
    mapCtx.fillStyle = isCur ? '#0a3a1a' : '#141414'
    roundRect(mapCtx, x, y, zw, zh, 6 * mapZoom); mapCtx.fill()
    mapCtx.shadowBlur = 0
    mapCtx.strokeStyle = isCur ? '#00ff44' : '#2a2a2a'
    mapCtx.lineWidth = isCur ? 3 : 1
    roundRect(mapCtx, x, y, zw, zh, 6 * mapZoom); mapCtx.stroke()
    if (mapZoom > 0.2) {
      const fs = Math.max(7, Math.round(11 * mapZoom))
      mapCtx.textAlign = 'center'; mapCtx.textBaseline = 'middle'
      mapCtx.font = `${isCur ? 'bold ' : ''}${fs}px monospace`
      mapCtx.fillStyle = isCur ? '#00ff44' : '#ccc'
      mapCtx.fillText(fitText(mapCtx, zoneName(zid), zw - 16), c.x, c.y - fs * 0.6)
      const sfs = Math.max(6, Math.round(9 * mapZoom))
      mapCtx.font = `${sfs}px monospace`
      mapCtx.fillStyle = isCur ? '#88aadd' : '#555'
      const cnt = zoneRoomCounts[zid] || 0
      mapCtx.fillText(`${cnt} room${cnt === 1 ? '' : 's'}`, c.x, c.y + fs * 0.85)
    }
  }
}

function drawRooms() {
  const W = mapCanvas.width, H = mapCanvas.height
  mapCtx.clearRect(0, 0, W, H)
  mapCtx.fillStyle = '#0a0a0a'; mapCtx.fillRect(0, 0, W, H)

  const rooms = mapData.rooms, layout = mapLayout, cur = mapData.current
  const rw = ROOM_W * mapZoom, rh = ROOM_H * mapZoom
  const drawn = new Set()

  for (const [idStr, pos] of Object.entries(layout)) {
    const id = parseInt(idStr), room = rooms[id]
    if (!room) continue
    const c1 = worldToCanvas(pos.gx, pos.gy)
    for (const [dir, destID] of Object.entries(room.exits)) {
      if (!destID || !layout[destID]) continue
      const ek = [Math.min(id, destID), Math.max(id, destID)].join('-')
      if (drawn.has(ek)) continue; drawn.add(ek)
      const c2 = worldToCanvas(layout[destID].gx, layout[destID].gy)
      const closed = dir.includes('-closed'), isUpDn = dir.startsWith('up') || dir.startsWith('down')
      mapCtx.beginPath(); mapCtx.moveTo(c1.x, c1.y); mapCtx.lineTo(c2.x, c2.y)
      mapCtx.strokeStyle = closed ? '#333' : isUpDn ? '#1a4a8a' : '#2e4a2e'
      mapCtx.lineWidth = 1.5; mapCtx.setLineDash(closed || isUpDn ? [4, 4] : [])
      mapCtx.stroke(); mapCtx.setLineDash([])
    }
    // Exits that lead somewhere not on this view (unexplored, or another
    // zone) get a short stub so you can see there is more that way.
    for (const [dir, destID] of Object.entries(room.exits)) {
      if (destID && layout[destID]) continue
      const vec = STUB_VEC[dir]; if (!vec) continue
      mapCtx.beginPath(); mapCtx.moveTo(c1.x, c1.y)
      mapCtx.lineTo(c1.x + vec[0] * CELL_W * 0.5 * mapZoom, c1.y + vec[1] * CELL_H * 0.5 * mapZoom)
      mapCtx.strokeStyle = rooms[destID] ? '#6a5a1a' : '#444'
      mapCtx.lineWidth = 1.5; mapCtx.setLineDash([2, 3])
      mapCtx.stroke(); mapCtx.setLineDash([])
    }
  }

  for (const [idStr, pos] of Object.entries(layout)) {
    const id = parseInt(idStr), room = rooms[id]
    if (!room) continue
    const c = worldToCanvas(pos.gx, pos.gy), x = c.x - rw / 2, y = c.y - rh / 2
    const isCur = id === cur
    mapCtx.fillStyle = isCur ? '#1a3a6e' : '#141414'
    roundRect(mapCtx, x, y, rw, rh, 4 * mapZoom); mapCtx.fill()
    mapCtx.strokeStyle = isCur ? '#3584e4' : '#2a2a2a'
    mapCtx.lineWidth = isCur ? 2 : 1
    roundRect(mapCtx, x, y, rw, rh, 4 * mapZoom); mapCtx.stroke()
    if (mapZoom > 0.35) {
      const fs = Math.max(8, Math.round(10 * mapZoom))
      mapCtx.font = `${fs}px monospace`
      mapCtx.textAlign = 'center'; mapCtx.textBaseline = 'middle'
      mapCtx.fillStyle = isCur ? '#fff' : '#aaa'
      mapCtx.fillText(fitText(mapCtx, room.name || `#${id}`, rw - 8), c.x, c.y)
    }
    if (isFavorite(id)) {
      const ss = Math.max(8, Math.round(11 * mapZoom))
      mapCtx.font = `${ss}px monospace`
      mapCtx.textAlign = 'center'; mapCtx.textBaseline = 'middle'
      mapCtx.fillStyle = '#e5c07b'
      mapCtx.fillText('★', x + rw - ss * 0.2, y + ss * 0.2)
    }
  }
}

function draw() {
  if (mapView === 'zones') drawZones(); else drawRooms()
}

function resizeCanvas() {
  const rect = mapCanvasWrap.getBoundingClientRect()
  mapCanvas.width  = Math.floor(rect.width)
  mapCanvas.height = Math.floor(rect.height)
  draw()
}

// ── Center / pick ─────────────────────────────────────────────────

function centerOnRoom(id) {
  const pos = mapLayout[id]; if (!pos) return
  mapPan.x = mapCanvas.width  / 2 - pos.gx * CELL_W * mapZoom
  mapPan.y = mapCanvas.height / 2 - pos.gy * CELL_H * mapZoom
}

function centerOnZone(zid) {
  const pos = zoneLayout[zid]; if (!pos) return
  mapPan.x = mapCanvas.width  / 2 - pos.gx * ZONE_CELL_W * mapZoom
  mapPan.y = mapCanvas.height / 2 - pos.gy * ZONE_CELL_H * mapZoom
}

function pickRoom(cx, cy) {
  const rw = ROOM_W * mapZoom, rh = ROOM_H * mapZoom
  for (const [idStr, pos] of Object.entries(mapLayout)) {
    const c = worldToCanvas(pos.gx, pos.gy)
    if (cx >= c.x - rw/2 && cx <= c.x + rw/2 && cy >= c.y - rh/2 && cy <= c.y + rh/2)
      return parseInt(idStr)
  }
  return null
}

function pickZone(cx, cy) {
  const zw = ZONE_W * mapZoom, zh = ZONE_H * mapZoom
  for (const [zidStr, pos] of Object.entries(zoneLayout)) {
    const c = zoneToCanvas(pos.gx, pos.gy)
    if (cx >= c.x - zw/2 && cx <= c.x + zw/2 && cy >= c.y - zh/2 && cy <= c.y + zh/2)
      return parseInt(zidStr)
  }
  return null
}

// ── BFS pathfind & walk ───────────────────────────────────────────
// bfsPathPure imported from ./map-logic.js

function bfsPath(fromID, toID) {
  return bfsPathPure(mapData.rooms, fromID, toID)
}

function walkPath(directions, fromID, toID) {
  const abbrevs = directions.map(d => DIR_ABBREV[d.replace(/-\w+$/, '')] || d)
  const fromName = mapData.rooms[fromID]?.name || `#${fromID}`
  const toName   = mapData.rooms[toID]?.name   || `#${toID}`
  appendLine(`<span style="color:#888">[map] ${escapeHTML(fromName)} → ${escapeHTML(toName)}: ${escapeHTML(abbrevs.join(' '))}</span>`)
  sendFastwalk(abbrevs)
}

// ── Go to a room / favorites ──────────────────────────────────────
const MAX_FAVORITES = 5   // must match mapper.MaxFavorites

const mapIsOpen  = () => mapOverlay.style.display !== 'none'
const isFavorite = id => (mapData.favorites || []).includes(id)

// A note from the mapper: in the terminal, and on the map when it is open
// (the map covers the terminal).
function mapNote(text) {
  appendLine(`<span style="color:#888">[map] ${escapeHTML(text)}</span>`)
  if (mapIsOpen()) mapTooltip.textContent = text
}

// The player's position goes stale between room changes, so fetch it fresh.
async function freshMap() {
  if (mapIsOpen()) await refreshMap()
  else mapData = await GetMap()
}

// Walk to a room. Reports whether the walk was started.
async function goToRoom(id) {
  await freshMap()
  const name = mapData.rooms[id]?.name || `#${id}`
  if (!mapData.rooms[mapData.current]) {
    mapNote(`Can't walk to ${name}: I don't know where you are yet. Move a room or type look.`)
    return false
  }
  if (id === mapData.current) { mapNote(`You are already at ${name}.`); return false }
  const path = bfsPath(mapData.current, id)
  if (!path) {
    mapNote(`No known route from here to ${name}. Only rooms you have walked between are connected.`)
    return false
  }
  closeMap()
  walkPath(path, mapData.current, id)
  return true
}

async function toggleFavorite(id) {
  const on = !isFavorite(id)
  const err = await SetFavorite(id, on)
  if (err) { mapNote(err.charAt(0).toUpperCase() + err.slice(1) + '.'); return false }
  const favs = mapData.favorites || []
  mapData.favorites = on ? [...favs, id] : favs.filter(f => f !== id)
  if (mapIsOpen()) draw()
  return true
}

const goMenus = [
  { btn: document.getElementById('menu-go'),     list: document.getElementById('menu-go-list') },
  { btn: document.getElementById('map-fav-btn'), list: document.getElementById('map-fav-list') },
]

function closeGoMenus() {
  for (const m of goMenus) m.list.style.display = 'none'
}

function renderGoMenu(list) {
  list.innerHTML = ''
  const favs = mapData.favorites || []
  const note = text => {
    const div = document.createElement('div')
    div.className = 'go-item note'
    div.textContent = text
    list.appendChild(div)
  }
  if (!favs.length) note('No favorites yet.')
  for (const id of favs) {
    const room = mapData.rooms[id]
    const div = document.createElement('div')
    div.className = 'go-item'
    div.title = 'Walk here'
    div.innerHTML = `<div class="go-item-text">` +
      `<div class="go-item-name"><span class="star">★</span> ${escapeHTML(room?.name || '#' + id)}</div>` +
      `<div class="go-item-meta">Room #${id}${room ? ' · ' + escapeHTML(zoneName(room.zone_id)) : ''}</div></div>` +
      `<button class="go-remove" title="Remove from favorites">✕</button>`
    div.addEventListener('click', () => { closeGoMenus(); goToRoom(id) })
    div.querySelector('.go-remove').addEventListener('click', async e => {
      e.stopPropagation()
      await toggleFavorite(id)
      renderGoMenu(list)
    })
    list.appendChild(div)
  }
  const cur = mapData.current, curRoom = mapData.rooms[cur]
  if (curRoom && !isFavorite(cur)) {
    if (favs.length >= MAX_FAVORITES) {
      note(`Favorites are full (${MAX_FAVORITES}). Remove one to add this room.`)
    } else {
      const div = document.createElement('div')
      div.className = 'go-item'
      div.innerHTML = `<div class="go-item-text"><div class="go-item-name">☆ Add this room: ${escapeHTML(curRoom.name || '#' + cur)}</div></div>`
      div.addEventListener('click', async e => {
        e.stopPropagation()
        await toggleFavorite(cur)
        renderGoMenu(list)
      })
      list.appendChild(div)
    }
  }
}

for (const m of goMenus) {
  m.btn.addEventListener('click', async e => {
    e.stopPropagation()
    const wasOpen = m.list.style.display === 'block'
    closeGoMenus()
    if (wasOpen) return
    await freshMap()
    renderGoMenu(m.list)
    m.list.style.display = 'block'
  })
  m.list.addEventListener('click', e => e.stopPropagation())
}
document.addEventListener('click', closeGoMenus)
document.addEventListener('keydown', e => { if (e.key === 'Escape') closeGoMenus() })

// ── Views ─────────────────────────────────────────────────────────

function showZonesView() {
  mapView = 'zones'
  activeZoneID = null
  mapBack.style.display = 'none'
  mapZoneTitleWrap.style.display = 'none'
  mapZoom = 1
  buildAndLayoutZones()
  const czid = currentZoneID()
  if (czid != null) centerOnZone(czid)
  else if (Object.keys(zoneLayout).length) centerOnZone(parseInt(Object.keys(zoneLayout)[0]))
  draw()
}

function showRoomsView(zoneID, focusRoomID = null) {
  mapView = 'rooms'
  activeZoneID = zoneID
  mapBack.style.display = ''
  mapZoneTitleWrap.style.display = 'flex'
  mapZoneTitle.textContent = zoneName(zoneID)
  mapLayout = layoutZoneRooms(zoneID)
  mapZoom = 1
  requestAnimationFrame(() => {
    resizeCanvas()
    const startID = focusRoomID && mapLayout[focusRoomID] ? focusRoomID
      : mapData.current && mapLayout[mapData.current] ? mapData.current
      : parseInt(Object.keys(mapLayout)[0])
    if (startID) centerOnRoom(startID)
    draw()
  })
}

// ── Zone rename ───────────────────────────────────────────────────

mapZoneRenameBtn.addEventListener('click', () => {
  const prev = zoneName(activeZoneID)
  const inp = document.createElement('input')
  inp.type = 'text'; inp.value = prev
  inp.style.cssText = 'background:var(--bg-mid);border:1px solid var(--accent-hi);border-radius:3px;' +
    'color:var(--text);font-family:inherit;font-size:0.88rem;padding:2px 6px;outline:none;width:180px;'
  mapZoneTitle.replaceWith(inp)
  mapZoneRenameBtn.style.display = 'none'
  inp.focus(); inp.select()

  const commit = async () => {
    const name = inp.value.trim()
    inp.replaceWith(mapZoneTitle)
    mapZoneRenameBtn.style.display = ''
    if (name && name !== prev) {
      await SetZoneName(activeZoneID, name)
      mapData.zone_names[activeZoneID] = name
    }
    mapZoneTitle.textContent = zoneName(activeZoneID)
  }
  inp.addEventListener('keydown', e => {
    if (e.key === 'Enter')  { e.preventDefault(); commit() }
    if (e.key === 'Escape') { inp.value = prev; commit() }
  })
  inp.addEventListener('blur', commit)
})

// ── Search ────────────────────────────────────────────────────────

function openSearchResults() {
  mapSearchResults.style.display = 'block'
  mapCanvas.style.pointerEvents = 'none'
}

function closeSearchResults() {
  mapSearchResults.style.display = 'none'
  mapSearchResults.innerHTML = ''
  mapCanvas.style.pointerEvents = ''
}

mapSearch.addEventListener('input', () => {
  const q = mapSearch.value.trim().toLowerCase()
  if (!q) { closeSearchResults(); return }

  const roomResults = []
  for (const [id, room] of Object.entries(mapData.rooms)) {
    if (roomResults.length >= 10) break
    if ((room.name || '').toLowerCase().includes(q) || id.includes(q))
      roomResults.push({ id: parseInt(id), room })
  }

  const mobResults = []
  for (const mob of (mapData.mob_index || [])) {
    if (mobResults.length >= 8) break
    if (mob.name.toLowerCase().includes(q)) {
      const room = mapData.rooms[mob.room_id]
      if (room) mobResults.push({ mob, room })
    }
  }

  mapSearchResults.innerHTML = ''
  if (!roomResults.length && !mobResults.length) { closeSearchResults(); return }

  for (const { id, room } of roomResults) {
    const div = document.createElement('div')
    div.className = 'search-result search-result-room'
    div.title = 'Show on the map'
    div.innerHTML = `<div class="search-result-text">` +
      `<div class="search-result-name">${escapeHTML(room.name || '#' + id)}</div>` +
      `<div class="search-result-meta">Room #${id} · ${escapeHTML(zoneName(room.zone_id))}</div></div>` +
      `<button class="search-fav"></button>` +
      `<button class="search-go" title="Walk here">Go</button>`
    div.addEventListener('mousedown', e => e.preventDefault())
    div.addEventListener('click', e => {
      e.stopPropagation()
      mapSearch.value = ''
      closeSearchResults()
      showRoomsView(room.zone_id, id)
    })
    const favBtn = div.querySelector('.search-fav')
    const paintFav = () => {
      const on = isFavorite(id)
      favBtn.textContent = on ? '★' : '☆'
      favBtn.classList.toggle('on', on)
      favBtn.title = on ? 'Remove from favorites' : 'Add to favorites'
    }
    paintFav()
    favBtn.addEventListener('click', async e => {
      e.stopPropagation()
      await toggleFavorite(id)
      paintFav()
    })
    div.querySelector('.search-go').addEventListener('click', async e => {
      e.stopPropagation()
      mapSearch.value = ''
      closeSearchResults()
      // No route: show where it is instead.
      if (!(await goToRoom(id)) && id !== mapData.current) showRoomsView(room.zone_id, id)
    })
    mapSearchResults.appendChild(div)
  }

  for (const { mob, room } of mobResults) {
    const div = document.createElement('div')
    div.className = 'search-result search-result-mob'
    div.innerHTML = `<div class="search-result-name">🗡 ${escapeHTML(mob.name)}</div>` +
      `<div class="search-result-meta">${escapeHTML(room.name || '#' + mob.room_id)} · ${escapeHTML(zoneName(room.zone_id))}</div>`
    div.addEventListener('mousedown', e => e.preventDefault())
    div.addEventListener('click', async e => {
      e.stopPropagation()
      mapSearch.value = ''
      closeSearchResults()
      await refreshMap()
      const path = bfsPath(mapData.current, mob.room_id)
      if (path) { closeMap(); walkPath(path, mapData.current, mob.room_id) }
      else {
        appendLine(`<span style="color:#888">[map] No path to ${escapeHTML(mob.name)} — room #${mob.room_id} not yet connected. Showing on map.</span>`)
        showRoomsView(room.zone_id, mob.room_id)
      }
    })
    mapSearchResults.appendChild(div)
  }

  openSearchResults()
})

mapSearch.addEventListener('keydown', e => {
  if (e.key === 'Escape') { mapSearch.value = ''; closeSearchResults() }
  if (e.key === 'Enter') {
    e.preventDefault()
    mapSearchResults.querySelector('.search-go')?.click()
  }
})
document.addEventListener('click', e => {
  if (!mapSearch.contains(e.target) && !mapSearchResults.contains(e.target))
    closeSearchResults()
})

// ── Canvas events ─────────────────────────────────────────────────

mapCanvas.addEventListener('mousedown', e => {
  mapDrag = { startX: e.clientX, startY: e.clientY, panX: mapPan.x, panY: mapPan.y }
  didDrag = false
  mapCanvas.style.cursor = 'grabbing'
})
window.addEventListener('mousemove', e => {
  if (!mapDrag) return
  const dx = e.clientX - mapDrag.startX, dy = e.clientY - mapDrag.startY
  if (Math.abs(dx) > 3 || Math.abs(dy) > 3) didDrag = true
  mapPan.x = mapDrag.panX + dx; mapPan.y = mapDrag.panY + dy
  draw()
})
window.addEventListener('mouseup', () => { mapDrag = null; mapCanvas.style.cursor = '' })

mapCanvas.addEventListener('wheel', e => {
  e.preventDefault()
  const rect = mapCanvas.getBoundingClientRect()
  const mx = e.clientX - rect.left, my = e.clientY - rect.top
  const factor = e.deltaY < 0 ? 1.12 : 1 / 1.12
  const newZ = Math.max(0.15, Math.min(4, mapZoom * factor))
  mapPan.x = mx - (mx - mapPan.x) * (newZ / mapZoom)
  mapPan.y = my - (my - mapPan.y) * (newZ / mapZoom)
  mapZoom = newZ; draw()
}, { passive: false })

mapCanvas.addEventListener('click', async e => {
  if (didDrag) { didDrag = false; return }
  const rect = mapCanvas.getBoundingClientRect()
  const cx = e.clientX - rect.left, cy = e.clientY - rect.top
  if (mapView === 'zones') {
    const zid = pickZone(cx, cy)
    if (zid !== null) showRoomsView(zid)
  } else {
    const id = pickRoom(cx, cy)
    if (id === null) return
    // Fetch fresh position before pathfinding — avoids stale currentID
    // from an in-progress fastwalk (e.g. gotovalhalla still processing responses).
    await refreshMap()
    if (id === mapData.current) return
    const path = bfsPath(mapData.current, id)
    if (path) { closeMap(); walkPath(path, mapData.current, id) }
    else mapTooltip.textContent = 'No path found'
  }
})

mapCanvas.addEventListener('mousemove', e => {
  if (mapDrag) return
  const rect = mapCanvas.getBoundingClientRect()
  const cx = e.clientX - rect.left, cy = e.clientY - rect.top
  if (mapView === 'zones') {
    const zid = pickZone(cx, cy)
    mapCanvas.style.cursor = zid !== null ? 'pointer' : 'default'
    if (zid === null) { mapTooltip.textContent = ''; return }
    const cnt = zoneRoomCounts[zid] || 0
    mapTooltip.textContent = `${zoneName(zid)} — ${cnt} room${cnt === 1 ? '' : 's'}`
  } else {
    const id = pickRoom(cx, cy)
    mapCanvas.style.cursor = id !== null ? 'pointer' : 'crosshair'
    if (id === null) { mapTooltip.textContent = ''; return }
    const room = mapData.rooms[id]
    mapTooltip.textContent = room
      ? `${isFavorite(id) ? '★ ' : ''}${room.name || '#' + id} [${zoneName(room.zone_id)}]${room.terrain ? ' — ' + room.terrain : ''}` +
        ` — click to walk, right-click to ${isFavorite(id) ? 'unfavorite' : 'favorite'}`
      : ''
  }
})

// Right-click a room to add it to, or take it off, the favorites.
mapCanvas.addEventListener('contextmenu', e => {
  e.preventDefault()
  if (mapView !== 'rooms') return
  const rect = mapCanvas.getBoundingClientRect()
  const id = pickRoom(e.clientX - rect.left, e.clientY - rect.top)
  if (id !== null) toggleFavorite(id)
})
mapCanvas.addEventListener('mouseleave', () => { mapTooltip.textContent = '' })

// ── Refresh / poll ────────────────────────────────────────────────

async function refreshMap() {
  const data = await GetMap()
  const prevCur = mapData.current
  const prevZone = currentZoneID()
  mapData = data
  // Walking into another zone while watching your own: follow the player.
  const zoneNow = currentZoneID()
  if (mapView === 'rooms' && zoneNow != null && zoneNow !== activeZoneID && prevZone === activeZoneID) {
    showRoomsView(zoneNow)
    return
  }
  if (mapView === 'zones') {
    const newCount = new Set(Object.values(data.rooms).map(r => r.zone_id)).size
    if (newCount !== Object.keys(zoneLayout).length) buildAndLayoutZones()
    draw()
  } else if (mapView === 'rooms' && activeZoneID !== null) {
    const zoneCount = Object.values(data.rooms).filter(r => r.zone_id === activeZoneID).length
    if (zoneCount !== Object.keys(mapLayout).length) mapLayout = layoutZoneRooms(activeZoneID)
    if (data.current !== prevCur && mapLayout[data.current]) centerOnRoom(data.current)
    draw()
  }
}

// ── Overlay open / close ──────────────────────────────────────────

const mapObserver = new ResizeObserver(resizeCanvas)

function openMap() {
  mapOverlay.style.display = 'flex'
  menuMap.textContent = 'Map ✕'
  mapSearch.value = ''; mapSearchResults.style.display = 'none'
  mapView = 'zones'; activeZoneID = null
  mapBack.style.display = 'none'; mapZoneTitleWrap.style.display = 'none'
  mapZoom = 1
  mapObserver.observe(mapCanvasWrap)
  refreshMap().then(() => {
    buildAndLayoutZones()
    resizeCanvas()
    const czid = currentZoneID()
    // Open on the zone the player is standing in; the zone overview is one
    // click away on the back button.
    if (czid != null) { showRoomsView(czid); return }
    if (Object.keys(zoneLayout).length) centerOnZone(parseInt(Object.keys(zoneLayout)[0]))
    draw()
  })
  mapPollId = setInterval(refreshMap, 2000)
}

function closeMap() {
  mapOverlay.style.display = 'none'
  closeGoMenus()
  menuMap.textContent = 'Map'
  mapView = 'zones'
  mapObserver.disconnect()
  clearInterval(mapPollId)
  mapPollId = null
}

mapBack.addEventListener('click', showZonesView)
document.getElementById('map-overlay-close').addEventListener('click', closeMap)

// ── Init ──────────────────────────────────────────────────────────
GetSettings().then(s => {
  currentSettings = s
  applySettings(s)
  hostField.value = s.default_host || 'dcastle.org'
  portField.value = s.default_port || 6969
})
hostField.focus()
