package telnet

import (
	"io"
	"net"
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
