package telnet

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// feed drives the real readLoop over a net.Pipe, writing each chunk as its own
// Read (net.Pipe is unbuffered, so chunk boundaries survive exactly as written —
// which is how we simulate TCP segmentation). gap is the pause between chunks.
// It returns every event emitted up to close.
func feed(t *testing.T, gap time.Duration, chunks ...[]byte) []Event {
	t.Helper()
	client, server := net.Pipe()
	c := Wrap(client)

	go func() {
		defer server.Close()
		for _, ch := range chunks {
			if _, err := server.Write(ch); err != nil {
				return
			}
			time.Sleep(gap)
		}
	}()

	var evs []Event
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-c.Events:
			if !ok {
				return evs
			}
			evs = append(evs, ev)
		case <-deadline:
			t.Fatal("timed out waiting for Events to close")
			return evs
		}
	}
}

// lines keeps only EventLine events (drops Info/GMCP/echo noise).
func lines(evs []Event) []Event {
	var out []Event
	for _, ev := range evs {
		if ev.Kind == EventLine {
			out = append(out, ev)
		}
	}
	return out
}

func wantLines(t *testing.T, got []Event, want []Event) {
	t.Helper()
	got = lines(got)
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d:\n got: %v\nwant: %v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i].Line != want[i].Line || got[i].Prompt != want[i].Prompt {
			t.Errorf("line[%d] = %q (prompt=%v), want %q (prompt=%v)",
				i, got[i].Line, got[i].Prompt, want[i].Line, want[i].Prompt)
		}
	}
}

// ── prompt termination ────────────────────────────────────────────────────────

func TestReadLoop_GATerminatesPrompt(t *testing.T) {
	evs := feed(t, time.Millisecond,
		[]byte("HP:7000 MANA:5500 Golem:<> : "),
		[]byte{IAC, GA},
	)
	wantLines(t, evs, []Event{{Line: "HP:7000 MANA:5500 Golem:<> : ", Prompt: true}})
}

func TestReadLoop_EORTerminatesPrompt(t *testing.T) {
	evs := feed(t, time.Millisecond,
		[]byte("HP:7000 Golem:<> : "),
		[]byte{IAC, EOR},
	)
	wantLines(t, evs, []Event{{Line: "HP:7000 Golem:<> : ", Prompt: true}})
}

// The bug this whole change exists for: the server glues real game output onto
// the front of the prompt with no \n between them, and ends with GA. The merged
// text must arrive as one complete line so triggers can match it.
func TestReadLoop_OutputMergedIntoPromptArrivesWhole(t *testing.T) {
	merged := "Shadow, hand 1:  8d 4c 3h 3d = 18   Dealer:  Qc HP:7000/7000 - MANA:5500/5500 Golem:<> : "
	evs := feed(t, time.Millisecond,
		[]byte(merged),
		[]byte{IAC, GA},
	)
	wantLines(t, evs, []Event{{Line: merged, Prompt: true}})
}

// A prompt terminated by neither \n nor GA/EOR — the server simply stops talking.
func TestReadLoop_IdleFlushTerminatesPrompt(t *testing.T) {
	evs := feed(t, 2*promptIdle, []byte("Golem:<> : "))
	wantLines(t, evs, []Event{{Line: "Golem:<> : ", Prompt: true}})
}

// ── the regression that broke triggers: lines torn at TCP segment boundaries ──

func TestReadLoop_SplitLineIsNotTorn(t *testing.T) {
	// Two segments of one \n-terminated line, arriving faster than promptIdle.
	evs := feed(t, 5*time.Millisecond,
		[]byte("Shadow, hand 1:  8d 4c = 18   Dea"),
		[]byte("ler:  Qc\r\n"),
	)
	wantLines(t, evs, []Event{
		{Line: "Shadow, hand 1:  8d 4c = 18   Dealer:  Qc", Prompt: false},
	})
}

func TestReadLoop_SplitPromptIsNotTorn(t *testing.T) {
	// Same, but the reassembled line is a GA-terminated prompt.
	evs := feed(t, 5*time.Millisecond,
		[]byte("Dealer:  Qc HP:70"),
		[]byte("00 Golem:<> : "),
		[]byte{IAC, GA},
	)
	wantLines(t, evs, []Event{
		{Line: "Dealer:  Qc HP:7000 Golem:<> : ", Prompt: true},
	})
}

// ── no double-emit ────────────────────────────────────────────────────────────

func TestReadLoop_GAThenNewlineDoesNotDoubleEmit(t *testing.T) {
	// GA flushes the prompt; the \n that follows must not re-emit it, and the
	// idle timer must not emit it a third time.
	evs := feed(t, 2*promptIdle,
		append([]byte("Golem:<> : "), IAC, GA),
		[]byte("You stand up.\r\n"),
	)
	wantLines(t, evs, []Event{
		{Line: "Golem:<> : ", Prompt: true},
		{Line: "You stand up.", Prompt: false},
	})
}

func TestReadLoop_GAOnEmptyBufferEmitsNothing(t *testing.T) {
	// GA right after a \n must not manufacture a blank prompt line.
	evs := feed(t, 2*promptIdle,
		append([]byte("You stand up.\r\n"), IAC, GA),
	)
	wantLines(t, evs, []Event{{Line: "You stand up.", Prompt: false}})
}

func TestReadLoop_IdleAfterNewlineEmitsNothing(t *testing.T) {
	evs := feed(t, 3*promptIdle, []byte("You stand up.\r\n"))
	wantLines(t, evs, []Event{{Line: "You stand up.", Prompt: false}})
}

// ── existing behaviour that must not regress ──────────────────────────────────

func TestReadLoop_BlankLinesPreserved(t *testing.T) {
	evs := feed(t, time.Millisecond, []byte("a\r\n\r\nb\r\n"))
	wantLines(t, evs, []Event{
		{Line: "a"}, {Line: ""}, {Line: "b"},
	})
}

func TestReadLoop_TrailingTextFlushedOnDisconnect(t *testing.T) {
	evs := feed(t, time.Millisecond, []byte("half a line"))
	wantLines(t, evs, []Event{{Line: "half a line", Prompt: true}})
}

func TestReadLoop_EscapedIACIsLiteralByte(t *testing.T) {
	evs := feed(t, time.Millisecond,
		append(append([]byte("a"), IAC, IAC), []byte("b\r\n")...),
	)
	wantLines(t, evs, []Event{{Line: "a\xffb"}})
}

func TestReadLoop_GMCPStillDispatches(t *testing.T) {
	sb := []byte{IAC, SB, OptGMCP}
	sb = append(sb, []byte(`Char.Vitals {"hp":100}`)...)
	sb = append(sb, IAC, SE)
	evs := feed(t, time.Millisecond, sb, []byte("ok\r\n"))

	var gmcp *Event
	for i := range evs {
		if evs[i].Kind == EventGMCP {
			gmcp = &evs[i]
		}
	}
	if gmcp == nil {
		t.Fatal("no EventGMCP emitted")
	}
	if gmcp.Package != "Char.Vitals" || string(gmcp.Payload) != `{"hp":100}` {
		t.Errorf("got pkg=%q payload=%q", gmcp.Package, gmcp.Payload)
	}
	// The subnegotiation must not leak into the line buffer.
	wantLines(t, evs, []Event{{Line: "ok"}})
}

func TestReadLoop_WillEORIsAccepted(t *testing.T) {
	client, server := net.Pipe()
	c := Wrap(client)
	defer c.Close()

	go func() { server.Write([]byte{IAC, WILL, OptEOR}) }()

	reply := make([]byte, 3)
	server.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(server, reply); err != nil {
		t.Fatalf("no reply to WILL EOR: %v", err)
	}
	want := []byte{IAC, DO, OptEOR}
	if string(reply) != string(want) {
		t.Errorf("replied % x, want % x (DO EOR)", reply, want)
	}
}

// Two GMCP messages arriving in one read must each keep their own payload; the
// second used to overwrite the first, because both pointed at the same buffer.
func TestReadLoop_BackToBackGMCPPayloadsStayIntact(t *testing.T) {
	msg := func(body string) []byte {
		b := append([]byte{IAC, SB, OptGMCP}, body...)
		return append(b, IAC, SE)
	}
	vitals := `Char.Vitals {"hp":100,"maxhp":120,"mana":50}`
	room := `Room.Info {"num":3001,"name":"Temple Square","exits":{"n":3002}}`
	evs := feed(t, 0, append(msg(vitals), msg(room)...))

	var got []string
	for _, ev := range evs {
		if ev.Kind == EventGMCP {
			got = append(got, ev.Package+" "+string(ev.Payload))
		}
	}
	if len(got) != 2 || got[0] != vitals || got[1] != room {
		t.Errorf("got %q, want [%q %q]", got, vitals, room)
	}
}

// A server that offers GMCP the standard way (WILL GMCP) must be accepted with
// DO GMCP followed by one Core.Hello, even if it also sends DO GMCP.
func TestReadLoop_WillGMCPIsAccepted(t *testing.T) {
	client, server := net.Pipe()
	c := Wrap(client)
	defer c.Close()

	enabled := make(chan int, 1)
	go func() {
		n := 0
		for ev := range c.Events {
			if ev.Kind == EventGMCPEnabled {
				n++
			}
		}
		enabled <- n
	}()
	go func() {
		server.Write([]byte{IAC, WILL, OptGMCP})
		server.Write([]byte{IAC, DO, OptGMCP})
		server.Write([]byte("done\n"))
	}()

	hello := append([]byte{IAC, SB, OptGMCP}, []byte(`Core.Hello {"client":"golem","version":"1.0"}`)...)
	hello = append(hello, IAC, SE)
	want := append([]byte{IAC, DO, OptGMCP}, hello...)
	got := make([]byte, len(want))
	server.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(server, got); err != nil {
		t.Fatalf("no full reply to WILL GMCP: %v (got % x)", err, got)
	}
	if string(got) != string(want) {
		t.Errorf("replied %q, want %q", got, want)
	}

	// Nothing more may follow: the later DO GMCP must not trigger a second hello.
	server.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _ := server.Read(make([]byte, 64)); n != 0 {
		t.Errorf("unexpected %d extra bytes after the hello", n)
	}
	server.Close()
	if n := <-enabled; n != 1 {
		t.Errorf("EventGMCPEnabled emitted %d times, want 1", n)
	}
}

// Around a copyover the server sends WONT GMCP and later WILL GMCP again. The
// second offer must get the full handshake (DO + Core.Hello + enabled event),
// or the server is left with GMCP on and no module list.
func TestReadLoop_GMCPReenabledAfterWont(t *testing.T) {
	client, server := net.Pipe()
	c := Wrap(client)
	defer c.Close()

	enabled := make(chan int, 1)
	go func() {
		n := 0
		for ev := range c.Events {
			if ev.Kind == EventGMCPEnabled {
				n++
			}
		}
		enabled <- n
	}()
	go func() {
		server.Write([]byte{IAC, WILL, OptGMCP})
		server.Write([]byte{IAC, WONT, OptGMCP})
		server.Write([]byte{IAC, WILL, OptGMCP})
	}()

	once := append([]byte{IAC, DO, OptGMCP, IAC, SB, OptGMCP}, []byte(`Core.Hello {"client":"golem","version":"1.0"}`)...)
	once = append(once, IAC, SE)
	want := append(append([]byte(nil), once...), once...)
	got := make([]byte, len(want))
	server.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(server, got); err != nil {
		t.Fatalf("second handshake incomplete: %v (got %q)", err, got)
	}
	if string(got) != string(want) {
		t.Errorf("replied %q, want %q", got, want)
	}
	server.Close()
	if n := <-enabled; n != 2 {
		t.Errorf("EventGMCPEnabled emitted %d times, want 2", n)
	}
}

// The idle timer runs on its own goroutine; make sure a flush racing the close
// of Events cannot send on a closed channel. Run with -race.
func TestReadLoop_NoSendAfterClose(t *testing.T) {
	for i := 0; i < 50; i++ {
		client, server := net.Pipe()
		c := Wrap(client)
		go func() {
			server.Write([]byte("partial prompt"))
			server.Close()
		}()
		for range c.Events {
		}
	}
	time.Sleep(2 * promptIdle) // let any stale timer fire into the void
}

// ── GMCP on/off ───────────────────────────────────────────────────────────────

var gmcpHello = append(append([]byte{IAC, SB, OptGMCP}, []byte(`Core.Hello {"client":"golem","version":"1.0"}`)...), IAC, SE)

// expect reads exactly len(want) bytes from the server side and compares them.
func expect(t *testing.T, server net.Conn, what string, want []byte) {
	t.Helper()
	got := make([]byte, len(want))
	server.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(server, got); err != nil {
		t.Fatalf("%s: %v (got %q)", what, err, got)
	}
	if string(got) != string(want) {
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
}

// expectSilence checks that the client sends nothing more for a short while.
func expectSilence(t *testing.T, server net.Conn, what string) {
	t.Helper()
	server.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if n, _ := server.Read(make([]byte, 64)); n != 0 {
		t.Fatalf("%s: client sent %d unexpected bytes", what, n)
	}
}

// With GMCP switched off in the settings, every offer is declined.
func TestGMCP_OffDeclinesServerOffer(t *testing.T) {
	client, server := net.Pipe()
	c := wrap(client, false)
	defer c.Close()

	go server.Write([]byte{IAC, WILL, OptGMCP})
	expect(t, server, "reply to WILL GMCP", []byte{IAC, DONT, OptGMCP})
	go server.Write([]byte{IAC, DO, OptGMCP})
	expect(t, server, "reply to DO GMCP", []byte{IAC, WONT, OptGMCP})
	if c.GMCPEnabled() {
		t.Error("GMCP reported enabled after declining")
	}
}

// Turning GMCP off mid-session tells the server to stop, drops messages still
// in flight, and declines a later offer.
func TestGMCP_SetOffStopsServer(t *testing.T) {
	client, server := net.Pipe()
	c := Wrap(client)
	defer c.Close()

	go server.Write([]byte{IAC, WILL, OptGMCP})
	expect(t, server, "handshake", append([]byte{IAC, DO, OptGMCP}, gmcpHello...))

	sent := make(chan bool, 1)
	go func() { sent <- c.SetGMCP(false) }()
	expect(t, server, "SetGMCP(false)", []byte{IAC, DONT, OptGMCP, IAC, WONT, OptGMCP})
	if !<-sent {
		t.Error("SetGMCP(false) reported nothing sent")
	}
	if c.GMCPEnabled() {
		t.Error("GMCP still enabled after SetGMCP(false)")
	}
	if c.SetGMCP(false) {
		t.Error("second SetGMCP(false) sent something")
	}

	late := append(append([]byte{IAC, SB, OptGMCP}, []byte(`Room.Info {"num":1}`)...), IAC, SE)
	go server.Write(append(late, IAC, WILL, OptGMCP))
	expect(t, server, "reply to later WILL GMCP", []byte{IAC, DONT, OptGMCP})

	c.Close()
	for ev := range c.Events {
		if ev.Kind == EventGMCP {
			t.Errorf("GMCP message delivered after it was turned off: %s", ev.Package)
		}
	}
}

// Turning GMCP on mid-session asks the server (DO). Its WILL answer completes
// the handshake with one hello and no second DO, which could loop forever.
func TestGMCP_SetOnAsksServer(t *testing.T) {
	client, server := net.Pipe()
	c := wrap(client, false)
	defer c.Close()

	sent := make(chan bool, 1)
	go func() { sent <- c.SetGMCP(true) }()
	expect(t, server, "SetGMCP(true)", []byte{IAC, DO, OptGMCP})
	if !<-sent {
		t.Error("SetGMCP(true) reported nothing sent")
	}
	if c.SetGMCP(true) {
		t.Error("second SetGMCP(true) asked again before the server answered")
	}

	go server.Write([]byte{IAC, WILL, OptGMCP})
	expect(t, server, "hello after server's WILL", gmcpHello)
	expectSilence(t, server, "after hello")
	if !c.GMCPEnabled() {
		t.Error("GMCP not enabled after the server agreed")
	}
}

// ── subnegotiation framing ────────────────────────────────────────────────────

func gmcpEvents(evs []Event) []Event {
	var out []Event
	for _, ev := range evs {
		if ev.Kind == EventGMCP {
			out = append(out, ev)
		}
	}
	return out
}

// Dark Castle drops the tail of a message too big for its send buffer, so the
// closing IAC SE never arrives. The game text that follows must still be shown,
// and the next GMCP message must arrive intact.
func TestReadLoop_TruncatedGMCPDoesNotSwallowText(t *testing.T) {
	var in []byte
	in = append(in, IAC, SB, OptGMCP)
	in = append(in, `Char.Items.List {"location":"room","items":[{"id":1,"name":"a sharp sw`...)
	in = append(in, "\r\nA sharp sword lies on the ground.\r\n\x1b[32mHP:100\x1b[0m > "...)
	in = append(in, IAC, GA)
	in = append(in, IAC, SB, OptGMCP)
	in = append(in, `Char.Vitals {"hp":100}`...)
	in = append(in, IAC, SE)
	in = append(in, "You are hungry.\r\n"...)

	evs := feed(t, time.Millisecond, in)
	wantLines(t, evs, []Event{
		{Line: ""},
		{Line: "A sharp sword lies on the ground."},
		{Line: "\x1b[32mHP:100\x1b[0m > ", Prompt: true},
		{Line: "You are hungry."},
	})
	g := gmcpEvents(evs)
	if len(g) != 1 || g[0].Package != "Char.Vitals" || string(g[0].Payload) != `{"hp":100}` {
		t.Fatalf("GMCP events = %v, want only an intact Char.Vitals", g)
	}
	var noted bool
	for _, ev := range evs {
		if ev.Kind == EventInfo && strings.Contains(ev.Line, "GMCP Char.Items.List") {
			noted = true
		}
	}
	if !noted {
		t.Error("no notice that a message was cut short")
	}
}

// A truncated message followed directly by the next one: the new IAC SB must
// start a fresh message rather than being appended to the broken one.
func TestReadLoop_TruncatedGMCPThenNextMessage(t *testing.T) {
	var in []byte
	in = append(in, IAC, SB, OptGMCP)
	in = append(in, `Char.Items.List {"items":[{"name":"a sha`...)
	in = append(in, IAC, SB, OptGMCP)
	in = append(in, `Room.Info {"num":5}`...)
	in = append(in, IAC, SE)

	g := gmcpEvents(feed(t, time.Millisecond, in))
	if len(g) != 1 || g[0].Package != "Room.Info" || string(g[0].Payload) != `{"num":5}` {
		t.Fatalf("GMCP events = %v, want only an intact Room.Info", g)
	}
}

// 0xF0 is SE only after IAC. On its own it is payload — it is the first byte
// of every UTF-8 emoji — and IAC IAC is one literal 0xFF.
func TestReadLoop_GMCPPayloadMayContainSEAndEscapedIAC(t *testing.T) {
	payload := "{\"text\":\"hi \xf0\x9f\x98\x80 \xff\"}"
	var in []byte
	in = append(in, IAC, SB, OptGMCP)
	in = append(in, "Comm.Channel.Text {\"text\":\"hi \xf0\x9f\x98\x80 "...)
	in = append(in, IAC, IAC)
	in = append(in, `"}`...)
	in = append(in, IAC, SE)
	in = append(in, "after\r\n"...)

	evs := feed(t, time.Millisecond, in)
	g := gmcpEvents(evs)
	if len(g) != 1 || string(g[0].Payload) != payload {
		t.Fatalf("GMCP events = %v, want payload %q", g, payload)
	}
	wantLines(t, evs, []Event{{Line: "after"}})
}

// A very large message that does arrive whole is delivered whole, however the
// network splits it.
func TestReadLoop_LargeGMCPArrivesWhole(t *testing.T) {
	body := `{"items":[` + strings.Repeat(`{"id":1,"name":"a sharp sword"},`, 12000) + `{}]}`
	var in []byte
	in = append(in, IAC, SB, OptGMCP)
	in = append(in, "Char.Items.List "+body...)
	in = append(in, IAC, SE)
	var chunks [][]byte
	for len(in) > 0 {
		n := min(1460, len(in))
		chunks = append(chunks, in[:n])
		in = in[n:]
	}
	g := gmcpEvents(feed(t, 0, chunks...))
	if len(g) != 1 || string(g[0].Payload) != body {
		t.Fatalf("got %d GMCP events; payload did not survive intact", len(g))
	}
}
