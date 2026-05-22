package telnet

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"sync"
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
	Package string // EventGMCP module name  e.g. "Char.Vitals"
	Payload []byte // EventGMCP raw JSON
}

// Conn is a telnet connection with IAC negotiation, MCCP2, and GMCP support.
type Conn struct {
	raw    net.Conn
	reader io.Reader // may be replaced by mccpReader
	mu     sync.Mutex

	Events chan Event

	mccpEnabled bool
	gmcpEnabled bool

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
}

// Dial connects to host:port, optionally over TLS.
func Dial(host string, port int, ssl bool) (*Conn, error) {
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
	c := &Conn{
		raw:    raw,
		reader: raw,
		Events: make(chan Event, 256),
	}
	// Send initial negotiations: we DO suppress-go-ahead, WILL NAWS, WILL GMCP
	c.sendRaw([]byte{IAC, DO, OptSuppressGoAhead})
	c.sendRaw([]byte{IAC, WILL, OptNAWS})
	c.sendRaw([]byte{IAC, WILL, OptGMCP})
	c.sendRaw([]byte{IAC, DO, OptMCCP2})
	go c.readLoop()
	return c, nil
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
	lineBuf := make([]byte, 0, 1024)

	for {
		n, err := c.reader.Read(buf)
		if n > 0 {
			mccpActivated := false
			for i := 0; i < n; i++ {
				b := buf[i]
				if done := c.processByte(b, &lineBuf, buf[i+1:n], &i); done {
					if c.mccpEnabled {
						mr, err := newMCCPReader(c.raw, c.mccpRemainder)
						if err != nil {
							c.Events <- Event{Kind: EventError, Line: "mccp2: " + err.Error()}
							close(c.Events)
							return
						}
						c.reader = mr
						c.mccpRemainder = nil
						mccpActivated = true
					}
					break
				}
			}
			if mccpActivated {
				continue // restart outer loop reading from zlib reader
			}
			// Prompt detection: if the server stopped sending mid-line (no \n),
			// emit whatever is buffered so prompts appear immediately.
			if len(lineBuf) > 0 {
				c.Events <- Event{Kind: EventLine, Line: string(lineBuf)}
				lineBuf = lineBuf[:0]
			}
		}
		if err != nil {
			if err != io.EOF {
				c.Events <- Event{Kind: EventError, Line: err.Error()}
			}
			close(c.Events)
			return
		}
	}
}

// processByte feeds one byte through the IAC state machine.
// Returns true if the read loop should exit (MCCP takeover).
func (c *Conn) processByte(b byte, lineBuf *[]byte, remaining []byte, idx *int) bool {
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
			line := string(*lineBuf)
			*lineBuf = (*lineBuf)[:0]
			c.Events <- Event{Kind: EventLine, Line: line}
			return false
		}
		*lineBuf = append(*lineBuf, b)

	case 1: // saw IAC
		switch b {
		case IAC: // escaped IAC = literal 0xFF
			*lineBuf = append(*lineBuf, IAC)
			c.iacState = 0
		case WILL, WONT, DO, DONT:
			c.iacCmd = b
			c.iacState = 2
		case SB:
			c.iacState = 0
			c.inSB = true
			c.sbGotOpt = false
			c.sbBuf = c.sbBuf[:0]
		case GA:
			c.iacState = 0
			// GA signals end of server output — flush any partial prompt line.
			if len(*lineBuf) > 0 {
				c.Events <- Event{Kind: EventLine, Line: string(*lineBuf)}
				*lineBuf = (*lineBuf)[:0]
			}
		case NOP:
			c.iacState = 0
		default:
			c.iacState = 0
		}

	case 2: // saw WILL/WONT/DO/DONT, next byte is option
		c.handleOption(c.iacCmd, b, lineBuf, remaining, idx)
		c.iacState = 0
	}
	return false
}

func (c *Conn) handleOption(cmd, opt byte, lineBuf *[]byte, remaining []byte, idx *int) {
	switch cmd {
	case WILL:
		switch opt {
		case OptSuppressGoAhead:
			// fine, accept
		case OptMCCP2:
			// server says it WILL compress — we already sent DO MCCP2, wait for SB
		case OptEcho:
			c.sendRaw([]byte{IAC, DO, opt})
			c.Events <- Event{Kind: EventEchoOff}
		default:
			c.sendRaw([]byte{IAC, DONT, opt})
		}
	case DO:
		switch opt {
		case OptNAWS:
			c.sendNAWS(200, 50)
		case OptGMCP:
			c.gmcpEnabled = true
			c.SendGMCP("Core.Hello", []byte(`{"client":"golem","version":"1.0"}`))
			c.Events <- Event{Kind: EventGMCPEnabled}
		default:
			c.sendRaw([]byte{IAC, WONT, opt})
		}
	case WONT:
		if opt == OptEcho {
			c.Events <- Event{Kind: EventEchoOn}
		}
	case DONT:
		// nothing to do
	}
}

func (c *Conn) handleSB(opt byte, data []byte) {
	switch opt {
	case OptMCCP2:
		if !c.mccpEnabled {
			c.mccpEnabled = true
			c.Events <- Event{Kind: EventInfo, Line: "[MCCP2 enabled]"}
			// Remaining buffered bytes go into the zlib stream
		}
	case OptGMCP:
		c.parseGMCP(data)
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
		payload = data[i+1:]
	}
	c.Events <- Event{Kind: EventGMCP, Package: pkg, Payload: payload}
}
