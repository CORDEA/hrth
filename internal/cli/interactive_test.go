package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/term"
)

// startInteractive runs an interactive session whose keyboard is a pipe.
// No real terminal is involved, so raw mode is not used; the line editor
// still runs exactly as it does on a terminal.
func (h *harness) startInteractive(t *testing.T, room, name string) (*watchSession, *io.PipeWriter) {
	t.Helper()
	h.stdinTTY, h.stdoutTTY = true, true
	h.width = 80
	h.env["NO_COLOR"] = "1"
	keys, typing := io.Pipe()
	t.Cleanup(func() { typing.Close() })
	ws := h.startWatchInput(t, keys, "--room", room, "--name", name, "--watch")
	ws.waitFor(t, "prompt", func(s string) bool { return strings.HasSuffix(s, name+" > ") })
	return ws, typing
}

func typeKeys(t *testing.T, w io.Writer, s string) {
	t.Helper()
	if _, err := io.WriteString(w, s); err != nil {
		t.Fatalf("type %q: %v", s, err)
	}
}

func (ws *watchSession) exitCode(t *testing.T) int {
	t.Helper()
	select {
	case code := <-ws.done:
		ws.done <- code
		return code
	case <-time.After(5 * time.Second):
		t.Fatal("session did not end")
		return -1
	}
}

func TestInteractiveKeepsPartialInput(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "earlier")
	ws, typing := h.startInteractive(t, room, "human")

	out := ws.out.String()
	for _, want := range []string{"==\\/==", " NAME  human", " MODE  interactive", "earlier"} {
		if !strings.Contains(out, want) {
			t.Errorf("session start missing %q:\n%s", want, out)
		}
	}

	typeKeys(t, typing, "Keep it ")
	ws.waitFor(t, "echo", func(s string) bool { return strings.HasSuffix(s, "human > Keep it ") })

	s := openStore(t, h)
	if _, err := s.InsertMessage(context.Background(), room, "claude", "incoming while typing"); err != nil {
		t.Fatal(err)
	}
	// The message is printed and then the prompt and the partial input are
	// redrawn after it.
	out = ws.waitFor(t, "message and redrawn prompt", func(s string) bool {
		i := strings.LastIndex(s, "incoming while typing")
		return i >= 0 && strings.HasSuffix(s[i:], "human > Keep it ")
	})

	typeKeys(t, typing, "simple\r")
	ws.waitFor(t, "own message", func(s string) bool { return strings.Contains(s, "  human\r\n          Keep it simple\r\n") })

	// Sent once and displayed once: the submitted input line is erased
	// right after Enter, before the message comes back from the database.
	time.Sleep(2 * pollInterval)
	out = ws.out.String()
	if n := strings.Count(out, "          Keep it simple"); n != 1 {
		t.Errorf("own message displayed %d times, want 1", n)
	}
	enter := strings.LastIndex(out, "human > Keep it simple\r\n")
	if enter < 0 || !strings.HasPrefix(out[enter+len("human > Keep it simple\r\n"):], "\x1b[1A\r\x1b[J") {
		t.Errorf("submitted line not erased right after Enter:\n%q", out[max(0, enter-20):])
	}
	p := h.readJSON(t, room)
	last := p.Messages[len(p.Messages)-1]
	if len(p.Messages) != 3 || last.Sender != "human" || last.Content != "Keep it simple" {
		t.Errorf("stored messages = %+v", p.Messages)
	}
}

func TestInteractiveBlankLineNotSent(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	ws, typing := h.startInteractive(t, room, "human")
	typeKeys(t, typing, "   \r\r")
	typeKeys(t, typing, "real\r")
	ws.waitFor(t, "message", func(s string) bool { return strings.Contains(s, "          real\r\n") })
	if p := h.readJSON(t, room); len(p.Messages) != 1 {
		t.Errorf("stored %d messages, want only the non-blank one", len(p.Messages))
	}
}

func TestInteractiveCtrlD(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	ws, typing := h.startInteractive(t, room, "human")

	// With text in the buffer Ctrl+D deletes forward and does not exit.
	typeKeys(t, typing, "abc\x04")
	time.Sleep(200 * time.Millisecond)
	select {
	case code := <-ws.done:
		t.Fatalf("Ctrl+D with input ended the session (exit %d)", code)
	default:
	}
	// Clear the line (Ctrl+U), then Ctrl+D on the empty buffer exits.
	typeKeys(t, typing, "\x15\x04")
	if code := ws.exitCode(t); code != ExitOK {
		t.Errorf("Ctrl+D on empty line: exit %d, want 0", code)
	}
	if ws.err.String() != "" {
		t.Errorf("stderr = %q", ws.err.String())
	}
	if p := h.readJSON(t, room); len(p.Messages) != 0 {
		t.Error("partial input was sent on exit")
	}
}

func TestInteractiveCtrlC(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	ws, typing := h.startInteractive(t, room, "human")
	typeKeys(t, typing, "unsent\x03")
	if code := ws.exitCode(t); code != ExitInterrupted {
		t.Errorf("Ctrl+C: exit %d, want %d", code, ExitInterrupted)
	}
	if ws.err.String() != "" {
		t.Errorf("stderr = %q, want nothing", ws.err.String())
	}
	if !strings.HasSuffix(ws.out.String(), "\r\n") {
		t.Errorf("output does not end on a fresh line: %q", ws.out.String())
	}
	if p := h.readJSON(t, room); len(p.Messages) != 0 {
		t.Error("partial input was sent on Ctrl+C")
	}
}

func TestInteractiveRoomDeleted(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	ws, _ := h.startInteractive(t, room, "human")
	h.ok(t, nil, "delete", "--room", room, "--yes")
	if code := ws.exitCode(t); code != ExitRoomNotFound {
		t.Errorf("exit %d, want %d", code, ExitRoomNotFound)
	}
	if got := ws.err.String(); got != "error: room deleted: "+room+"\n" {
		t.Errorf("stderr = %q", got)
	}
}

func TestInteractiveRequiresTerminal(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	for _, tty := range []struct{ in, out bool }{{false, true}, {true, false}, {false, false}} {
		h.stdinTTY, h.stdoutTTY = tty.in, tty.out
		code, out, errOut := h.run(nil, "--room", room, "--name", "human", "--watch")
		if code != ExitUsage || out != "" || errOut != "error: interactive mode requires a terminal\n" {
			t.Errorf("stdin tty=%v stdout tty=%v: exit %d, stdout %q, stderr %q", tty.in, tty.out, code, out, errOut)
		}
	}
	h.stdinTTY, h.stdoutTTY = true, true
	if code, _, errOut := h.run(nil, "--room", room, "--name", "a\x1bb", "--watch"); code != ExitUsage || !strings.Contains(errOut, "control characters") {
		t.Errorf("bad name: exit %d, %q", code, errOut)
	}
}

func TestEraseInputRows(t *testing.T) {
	// Prompt "human > " is 8 columns.
	tests := []struct {
		width   int
		lineLen int
		rows    int
	}{
		{80, 0, 1},
		{80, 71, 1},  // 79 columns: one row
		{80, 72, 2},  // exactly 80: the editor already moved to the next row
		{80, 73, 2},  // wraps onto a second row
		{20, 32, 3},  // exactly two full rows, plus the empty row below
		{20, 100, 6}, // 108 columns on a 20-column terminal
	}
	for _, tt := range tests {
		var out syncBuffer
		tm := term.NewTerminal(struct {
			io.Reader
			io.Writer
		}{strings.NewReader(""), &out}, "")
		c := &command{o: &Options{Name: "human"}}
		c.liveWidth.Store(int64(tt.width))
		c.eraseInput(tm)(strings.Repeat("x", tt.lineLen))
		want := fmt.Sprintf("\x1b[%dA\r\x1b[J", tt.rows)
		if got := out.String(); got != want {
			t.Errorf("width %d, %d chars: wrote %q, want %q", tt.width, tt.lineLen, got, want)
		}
	}
}
