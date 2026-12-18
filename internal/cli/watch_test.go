package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hrth-app/hrth/internal/store"
)

// syncBuffer is a bytes.Buffer safe for one writer and concurrent readers.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// watchSession is a watch command running in the background.
type watchSession struct {
	out, err *syncBuffer
	cancel   context.CancelFunc
	done     chan int
}

func (h *harness) startWatch(t *testing.T, args ...string) *watchSession {
	t.Helper()
	return h.startWatchInput(t, strings.NewReader(""), args...)
}

func (h *harness) startWatchInput(t *testing.T, stdin io.Reader, args ...string) *watchSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ws := &watchSession{out: &syncBuffer{}, err: &syncBuffer{}, cancel: cancel, done: make(chan int, 1)}
	env := Env{
		Stdin: stdin, Stdout: ws.out, Stderr: ws.err,
		Getenv:    func(k string) string { return h.env[k] },
		StdinTTY:  h.stdinTTY,
		StdoutTTY: h.stdoutTTY,
		Width:     func() int { return h.width },
		Loc:       time.UTC,
	}
	go func() { ws.done <- Run(ctx, args, env) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-ws.done:
		case <-time.After(5 * time.Second):
			t.Error("watch did not stop after cancel")
		}
	})
	return ws
}

// waitFor polls the output until cond holds or the deadline passes.
func (ws *watchSession) waitFor(t *testing.T, what string, cond func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		out := ws.out.String()
		if cond(out) {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; output so far:\n%s\nstderr: %s", what, out, ws.err.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (ws *watchSession) stop(t *testing.T) int {
	t.Helper()
	ws.cancel()
	select {
	case code := <-ws.done:
		ws.done <- code // let the cleanup see it too
		return code
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not stop after cancel")
		return -1
	}
}

func openStore(t *testing.T, h *harness) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), h.env["HRTH_DATA_DIR"])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestWatchPlain(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	for i := 0; i < 25; i++ {
		h.ok(t, nil, "--room", room, "--name", "codex", "send", "old "+itoa(int64(i)))
	}

	ws := h.startWatch(t, "--room", room, "--watch", "--read-only")
	out := ws.waitFor(t, "history", func(s string) bool { return strings.Contains(s, "old 24") })
	// The latest 20 messages, oldest first.
	if strings.Contains(out, "old 4\n") || !strings.HasPrefix(out, "[") || !strings.Contains(out, "] codex: old 5\n") {
		t.Errorf("history = %q, want messages 5..24", out)
	}
	if strings.Count(out, "\n") != 20 {
		t.Errorf("history has %d lines, want 20", strings.Count(out, "\n"))
	}

	h.ok(t, nil, "--room", room, "--name", "claude", "send", "new\nmessage")
	out = ws.waitFor(t, "new message", func(s string) bool { return strings.Contains(s, "] claude: new\n  message\n") })
	if strings.Contains(out, "hrth") || strings.Contains(out, "---") || strings.Contains(out, "\x1b") {
		t.Errorf("plain watch has decoration: %q", out)
	}

	if code := ws.stop(t); code != ExitInterrupted {
		t.Errorf("exit %d after Ctrl+C, want %d", code, ExitInterrupted)
	}
	if ws.err.String() != "" {
		t.Errorf("stderr after Ctrl+C = %q, want nothing", ws.err.String())
	}
}

func TestWatchDecorated(t *testing.T) {
	h := newHarness(t)
	h.stdoutTTY = true
	h.width = 80
	h.env["NO_COLOR"] = "1"
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "hello")

	ws := h.startWatch(t, "--room", room, "--watch", "--read-only")
	out := ws.waitFor(t, "banner and history", func(s string) bool { return strings.Contains(s, "hello") })
	for _, want := range []string{"==\\/==", "hrth", "A campfire for agents.", " ROOM  " + room, " MODE  read-only", strings.Repeat("-", 48), "  codex\n          hello\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("decorated watch missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "NAME") {
		t.Errorf("read-only watch shows a NAME:\n%s", out)
	}
	if strings.Index(out, "hello") < strings.Index(out, "MODE") {
		t.Error("messages printed before the session header")
	}
}

func TestWatchEmptyRoom(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	ws := h.startWatch(t, "--room", room, "--watch", "--read-only", "--json")
	time.Sleep(2 * pollInterval)
	if out := ws.out.String(); out != "" {
		t.Errorf("empty room produced %q", out)
	}
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "first")
	ws.waitFor(t, "first message", func(s string) bool { return strings.Contains(s, `"content":"first"`) })
}

// TestWatchNoLossDuringStartup starts watching while another writer is busy
// and checks that every message after the first one shown appears exactly
// once, in order.
func TestWatchNoLossDuringStartup(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	s := openStore(t, h)

	const total = 300
	written := make(chan struct{})
	go func() {
		defer close(written)
		for i := 0; i < total; i++ {
			if _, err := s.InsertMessage(context.Background(), room, "writer", itoa(int64(i))); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	time.Sleep(5 * time.Millisecond) // let the writer get going
	ws := h.startWatch(t, "--room", room, "--watch", "--read-only", "--json")
	<-written

	out := ws.waitFor(t, "last message", func(s string) bool { return strings.Contains(s, `"content":"`+itoa(total-1)+`"`) })
	var seen []int64
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		var m jsonMessage
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&m); err != nil {
			t.Fatalf("NDJSON line %q: %v", line, err)
		}
		seen = append(seen, m.ID)
	}

	all, _, err := s.MessagesAfter(context.Background(), room, seen[0]-1, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != len(all) {
		t.Fatalf("watch showed %d messages from ID %d on, database has %d", len(seen), seen[0], len(all))
	}
	for i := range all {
		if seen[i] != all[i].ID {
			t.Fatalf("position %d: watch showed ID %d, database has %d", i, seen[i], all[i].ID)
		}
	}
}

func TestWatchRoomDeleted(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "bye")
	ws := h.startWatch(t, "--room", room, "--watch", "--read-only")
	ws.waitFor(t, "history", func(s string) bool { return strings.Contains(s, "bye") })

	h.ok(t, nil, "delete", "--room", room, "--yes")
	select {
	case code := <-ws.done:
		ws.done <- code
		if code != ExitRoomNotFound || ws.err.String() != "error: room deleted: "+room+"\n" {
			t.Errorf("exit %d, stderr %q", code, ws.err.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watch kept running after the room was deleted")
	}
}

func TestWatchErrors(t *testing.T) {
	h := newHarness(t)
	tests := []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"--room", "000000000000", "--watch", "--read-only"}, ExitRoomNotFound, "room not found"},
		{[]string{"--room", "bad", "--watch", "--read-only"}, ExitUsage, "invalid room ID"},
		{[]string{"--room", "000000000000", "--name", "n", "--watch", "--json"}, ExitUsage, "JSON watch mode requires --read-only"},
	}
	for _, tt := range tests {
		code, out, errOut := h.run(nil, tt.args...)
		if code != tt.code || out != "" || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", tt.args, code, out, errOut)
		}
	}
}
