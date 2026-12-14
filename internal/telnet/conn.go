package telnet

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// Event types emitted by Conn.
type EventKind int

const (
	EventLine        EventKind = iota // plain text line from server (may contain ANSI)
	EventGMCP                         // GMCP package+payload
	EventInfo                         // internal status message (e.g. "[MCCP2 enabled]")
	EventError                        // connection error
	EventEchoOff                      // server took over echoing (password prompt)
	EventEchoOn                       // server released echoing (normal input)
	EventGMCPEnabled                  // GMCP handshake confirmed by server
)

type Event struct {
	Kind    EventKind
	Line    string // EventLine / EventInfo / EventError
	Prompt  bool   // EventLine: ended by IAC GA/EOR or an idle pause, not by \n
	Package string // EventGMCP module name  e.g. "Char.Vitals"
	Payload []byte // EventGMCP raw JSON
}

// promptIdle is how long the server must stay silent before an unterminated
// buffer is treated as a prompt. It has to comfortably exceed the gap between
// TCP segments of a single server write: flushing sooner would tear a long line
// in half at whatever byte offset the network happened to split it, and each
// half would be matched against triggers separately.
const promptIdle = 120 * time.Millisecond

// Conn is a telnet connection with IAC negotiation, MCCP2, and GMCP support.
type Conn struct {
	raw    net.Conn
	reader io.Reader // may be replaced by mccpReader
	mu     sync.Mutex

	Events chan Event

	mccpEnabled bool

	// GMCP state. readLoop negotiates it; SetGMCP changes it from the session.
	gmcpMu      sync.Mutex
	gmcpWanted  bool // the player wants GMCP; when false every offer is declined
	gmcpEnabled bool // the handshake is complete and messages are flowing
	gmcpAsked   bool // we sent DO GMCP ourselves and await the server's WILL

	// subnegotiation accumulator
	inSB      bool
	sbGotOpt  bool   // true once we've read the option byte after IAC SB
	sbOpt     byte
	sbBuf     []byte

	// set when MCCP2 SB ends; holds compressed bytes already in the read buffer
	mccpRemainder []byte

	// IAC state machine
	iacState int // 0=normal 1=saw-IAC 2=saw-WILL/WONT/DO/DONT
	iacCmd   byte

	// lineMu guards the line assembly state below. The idle timer runs on its
	// own goroutine and may flush a prompt while readLoop is blocked in Read.
	lineMu    sync.Mutex
	lineBuf   []byte
	idleTimer *time.Timer
	idleGen   uint64 // bumped on every arm/stop; a callback with a stale gen is a no-op
	closed    bool   // Events has been closed — nothing more may be sent
}

// Dial connects to host:port, optionally over TLS. With gmcp false, GMCP is
// neither announced nor accepted until SetGMCP(true) is called.
func Dial(host string, port int, ssl, gmcp bool) (*Conn, error) {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	var raw net.Conn
	var err error
	if ssl {
		raw, err = tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: false})
	} else {
		raw, err = net.Dial("tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	c := wrap(raw, gmcp)
	// Send initial negotiations: we DO suppress-go-ahead, WILL NAWS, WILL GMCP
	c.sendRaw([]byte{IAC, DO, OptSuppressGoAhead})
	c.sendRaw([]byte{IAC, WILL, OptNAWS})
	if gmcp {
		c.sendRaw([]byte{IAC, WILL, OptGMCP})
	}
	c.sendRaw([]byte{IAC, DO, OptMCCP2})
	return c, nil
}

// Wrap builds a Conn around an already-established connection and starts its
// read loop, without performing any option negotiation. Dial uses it; tests use
// it to drive the real byte pipeline over a net.Pipe.
func Wrap(raw net.Conn) *Conn { return wrap(raw, true) }

func wrap(raw net.Conn, gmcp bool) *Conn {
	c := &Conn{
		raw:        raw,
		reader:     raw,
		Events:     make(chan Event, 256),
		gmcpWanted: gmcp,
	}
	go c.readLoop()
	return c
}

// SetGMCP turns GMCP on or off for the live connection and reports whether
// anything was sent to the server. Off tells the server to stop and declines
// any later offer. On asks the server to start; if it agrees, the usual
// handshake follows and EventGMCPEnabled is emitted.
func (c *Conn) SetGMCP(on bool) bool {
	c.gmcpMu.Lock()
	defer c.gmcpMu.Unlock()
	var msg []byte
	if on {
		c.gmcpWanted = true
		if c.gmcpEnabled || c.gmcpAsked {
			return false
		}
		c.gmcpAsked = true
		msg = []byte{IAC, DO, OptGMCP}
	} else {
		c.gmcpWanted = false
		c.gmcpAsked = false
		if !c.gmcpEnabled {
			return false
		}
		c.gmcpEnabled = false
		// DONT stops a server that offered GMCP; WONT withdraws our own offer,
		// for a server that enabled it that way round.
		msg = []byte{IAC, DONT, OptGMCP, IAC, WONT, OptGMCP}
	}
	c.mu.Lock()
	c.raw.Write(msg)
	c.mu.Unlock()
	return true
}

// GMCPEnabled reports whether the GMCP handshake is currently complete.
func (c *Conn) GMCPEnabled() bool {
	c.gmcpMu.Lock()
	defer c.gmcpMu.Unlock()
	return c.gmcpEnabled
}

// Send writes a line of text to the server (appends \r\n).
func (c *Conn) Send(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := fmt.Fprintf(c.raw, "%s\r\n", text)
	return err
}

// SendGMCP sends a GMCP subnegotiation.
func (c *Conn) SendGMCP(pkg string, payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	msg := append([]byte(pkg+" "), payload...)
	// IAC SB GMCP <data> IAC SE — escape embedded IAC bytes
	buf := []byte{IAC, SB, OptGMCP}
	for _, b := range msg {
		if b == IAC {
			buf = append(buf, IAC)
		}
		buf = append(buf, b)
	}
	buf = append(buf, IAC, SE)
	_, err := c.raw.Write(buf)
	return err
}

// Close shuts down the connection.
func (c *Conn) Close() {
	c.raw.Close()
}

func (c *Conn) sendRaw(b []byte) {
	c.raw.Write(b)
}

// sendNAWS sends our terminal size (hardcoded 200x50 — UI can update later).
func (c *Conn) sendNAWS(w, h uint16) {
	c.sendRaw([]byte{
		IAC, SB, OptNAWS,
		byte(w >> 8), byte(w),
		byte(h >> 8), byte(h),
		IAC, SE,
	})
}

func (c *Conn) readLoop() {
	buf := make([]byte, 4096)

	for {
		n, err := c.reader.Read(buf)
		if n > 0 {
			c.lineMu.Lock()
			c.stopIdleLocked()
			mccpActivated := false
			for i := 0; i < n; i++ {
				if done := c.processByte(buf[i], buf[i+1:n], &i); done && c.mccpEnabled {
					mccpActivated = true
					break
				}
			}
			// Whatever is still buffered has no terminator yet. It may be a
			// prompt, or it may be the front half of a line whose remaining
			// bytes are still in flight — we can't tell them apart until the
			// server either sends more or falls silent, so arm the idle timer
			// rather than emitting a possibly half-finished line here.
			c.armIdleLocked()
			c.lineMu.Unlock()

			if mccpActivated {
				mr, mccpErr := newMCCPReader(c.raw, c.mccpRemainder)
				if mccpErr != nil {
					c.emit(Event{Kind: EventError, Line: "mccp2: " + mccpErr.Error()})
					c.shutdown()
					return
				}
				c.reader = mr
				c.mccpRemainder = nil
				continue // restart outer loop reading from zlib reader
			}
		}
		if err != nil {
			// Don't lose a trailing prompt the server left unterminated.
			c.lineMu.Lock()
			c.stopIdleLocked()
			c.flushPromptLocked()
			c.lineMu.Unlock()
			if err != io.EOF {
				c.emit(Event{Kind: EventError, Line: err.Error()})
			}
			c.shutdown()
			return
		}
	}
}

// emit sends an event unless the connection has already shut down.
func (c *Conn) emit(ev Event) {
	c.lineMu.Lock()
	defer c.lineMu.Unlock()
	c.emitLocked(ev)
}

func (c *Conn) emitLocked(ev Event) {
	if c.closed {
		return
	}
	c.Events <- ev
}

// flushPromptLocked emits the buffered partial line as a prompt-terminated line.
// It is a no-op when the buffer is empty, so a GA/EOR or idle pause that follows
// a \n cannot manufacture a spurious blank line.
func (c *Conn) flushPromptLocked() {
	if len(c.lineBuf) == 0 {
		return
	}
	line := string(c.lineBuf)
	c.lineBuf = c.lineBuf[:0]
	c.emitLocked(Event{Kind: EventLine, Line: line, Prompt: true})
}

// armIdleLocked (re)starts the prompt idle timer for the current buffer. Servers
// that terminate prompts with GA/EOR never reach it; it's the fallback for those
// that just stop talking and wait for input.
func (c *Conn) armIdleLocked() {
	if len(c.lineBuf) == 0 || c.closed {
		return
	}
	c.idleGen++
	gen := c.idleGen
	if c.idleTimer != nil {
		c.idleTimer.Stop()
	}
	c.idleTimer = time.AfterFunc(promptIdle, func() {
		c.lineMu.Lock()
		defer c.lineMu.Unlock()
		// A timer that fired just as new bytes arrived may have been waiting on
		// lineMu while readLoop appended to the buffer; the generation check
		// discards it so we never flush a line the server is still writing.
		if gen != c.idleGen {
			return
		}
		c.flushPromptLocked()
	})
}

func (c *Conn) stopIdleLocked() {
	c.idleGen++ // invalidate any callback already past its Stop()
	if c.idleTimer != nil {
		c.idleTimer.Stop()
	}
}

// shutdown closes the event channel exactly once and blocks any late idle flush.
func (c *Conn) shutdown() {
	c.lineMu.Lock()
	c.stopIdleLocked()
	if c.closed {
		c.lineMu.Unlock()
		return
	}
	c.closed = true
	c.lineMu.Unlock()
	close(c.Events)
}

// processByte feeds one byte through the IAC state machine.
// Returns true if the read loop should exit (MCCP takeover).
// Callers must hold lineMu.
func (c *Conn) processByte(b byte, remaining []byte, idx *int) bool {
	if c.inSB {
		if b == IAC {
			// next byte should be SE
			return false
		}
		if b == SE {
			c.inSB = false
			c.sbGotOpt = false
			opt := c.sbOpt
			c.handleSB(opt, c.sbBuf)
			c.sbBuf = c.sbBuf[:0]
			if opt == OptMCCP2 {
				// Bytes remaining in the current read buffer are already compressed.
				c.mccpRemainder = append([]byte(nil), remaining...)
				return true // signal readLoop to swap to zlib reader
			}
			return false
		}
		if !c.sbGotOpt {
			// First byte of subneg is the option code.
			c.sbOpt = b
			c.sbGotOpt = true
		} else {
			c.sbBuf = append(c.sbBuf, b)
		}
		return false
	}

	switch c.iacState {
	case 0: // normal data
		if b == IAC {
			c.iacState = 1
			return false
		}
		// plain data byte
		if b == '\r' {
			return false // skip CR, wait for LF
		}
		if b == '\n' {
			// Emit unconditionally, even when empty: blank lines are content.
			line := string(c.lineBuf)
			c.lineBuf = c.lineBuf[:0]
			c.emitLocked(Event{Kind: EventLine, Line: line})
			return false
		}
		c.lineBuf = append(c.lineBuf, b)

	case 1: // saw IAC
		switch b {
		case IAC: // escaped IAC = literal 0xFF
			c.lineBuf = append(c.lineBuf, IAC)
			c.iacState = 0
		case WILL, WONT, DO, DONT:
			c.iacCmd = b
			c.iacState = 2
		case SB:
			c.iacState = 0
			c.inSB = true
			c.sbGotOpt = false
			c.sbBuf = c.sbBuf[:0]
		case GA, EOR:
			// The server has finished talking and is waiting for input: the
			// buffer is a complete prompt line, even without a trailing \n.
			c.iacState = 0
			c.flushPromptLocked()
		case NOP:
			c.iacState = 0
		default:
			c.iacState = 0
		}

	case 2: // saw WILL/WONT/DO/DONT, next byte is option
		c.handleOption(c.iacCmd, b, remaining, idx)
		c.iacState = 0
	}
	return false
}

func (c *Conn) handleOption(cmd, opt byte, remaining []byte, idx *int) {
	switch cmd {
	case WILL:
		switch opt {
		case OptSuppressGoAhead:
			// fine, accept
		case OptEOR:
			// Accept: the server will then mark each prompt with IAC EOR, which
			// gives us an exact prompt boundary instead of the idle heuristic.
			c.sendRaw([]byte{IAC, DO, opt})
		case OptMCCP2:
			// server says it WILL compress — we already sent DO MCCP2, wait for SB
		case OptEcho:
			c.sendRaw([]byte{IAC, DO, opt})
			c.emitLocked(Event{Kind: EventEchoOff})
		case OptGMCP:
			c.gmcpMu.Lock()
			switch {
			case !c.gmcpWanted:
				c.sendRaw([]byte{IAC, DONT, opt})
			case c.gmcpAsked:
				// This WILL answers the DO that SetGMCP sent; replying with
				// another DO could bounce back and forth forever.
				c.gmcpAsked = false
				c.enableGMCPLocked()
			default:
				// The standard handshake: the server offers GMCP and we accept.
				c.sendRaw([]byte{IAC, DO, opt})
				c.enableGMCPLocked()
			}
			c.gmcpMu.Unlock()
		default:
			c.sendRaw([]byte{IAC, DONT, opt})
		}
	case DO:
		switch opt {
		case OptNAWS:
			c.sendNAWS(200, 50)
		case OptGMCP:
			c.gmcpMu.Lock()
			if c.gmcpWanted {
				// The server accepted the WILL GMCP we sent on connect.
				c.enableGMCPLocked()
			} else {
				c.sendRaw([]byte{IAC, WONT, opt})
			}
			c.gmcpMu.Unlock()
		default:
			c.sendRaw([]byte{IAC, WONT, opt})
		}
	case WONT:
		switch opt {
		case OptEcho:
			c.emitLocked(Event{Kind: EventEchoOn})
		case OptGMCP:
			// The server switched GMCP off (it does this around a copyover).
			// Forget it was on, so its next WILL GMCP gets a full handshake.
			c.gmcpMu.Lock()
			c.gmcpEnabled = false
			c.gmcpAsked = false
			c.gmcpMu.Unlock()
		}
	case DONT:
		// nothing to do
	}
}

// enableGMCP switches GMCP on and greets the server. A server may both offer
// GMCP (WILL) and accept our offer (DO); the greeting is only sent once.
// Call with gmcpMu held.
func (c *Conn) enableGMCPLocked() {
	if c.gmcpEnabled {
		return
	}
	c.gmcpEnabled = true
	c.SendGMCP("Core.Hello", []byte(`{"client":"golem","version":"1.0"}`))
	c.emitLocked(Event{Kind: EventGMCPEnabled})
}

func (c *Conn) handleSB(opt byte, data []byte) {
	switch opt {
	case OptMCCP2:
		if !c.mccpEnabled {
			c.mccpEnabled = true
			c.emitLocked(Event{Kind: EventInfo, Line: "[MCCP2 enabled]"})
			// Remaining buffered bytes go into the zlib stream
		}
	case OptGMCP:
		// Drop anything still in flight after the player turned GMCP off.
		c.gmcpMu.Lock()
		wanted := c.gmcpWanted
		c.gmcpMu.Unlock()
		if wanted {
			c.parseGMCP(data)
		}
	}
}

func (c *Conn) parseGMCP(data []byte) {
	// Format: "Module.Name {json}" or "Module.Name" (no payload)
	i := 0
	for i < len(data) && data[i] != ' ' {
		i++
	}
	pkg := string(data[:i])
	var payload []byte
	if i < len(data) {
		// Copy: data is the shared subnegotiation buffer, which is reused for
		// the next message before this event is read off the channel.
		payload = append([]byte(nil), data[i+1:]...)
	}
	c.emitLocked(Event{Kind: EventGMCP, Package: pkg, Payload: payload})
}
