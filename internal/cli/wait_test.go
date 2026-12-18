package cli

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hrth-app/hrth/internal/store"
)

type waitPage struct {
	Messages   []jsonMessage `json:"messages"`
	NextCursor int64         `json:"next_cursor"`
	HasMore    bool          `json:"has_more"`
	TimedOut   bool          `json:"timed_out"`
}

func (h *harness) wait(t *testing.T, room string, args ...string) (waitPage, time.Duration) {
	t.Helper()
	start := time.Now()
	out := h.ok(t, nil, append([]string{"--room", room, "wait", "--json"}, args...)...)
	var p waitPage
	decodeStrict(t, out, &p)
	if !strings.Contains(out, `"timed_out"`) {
		t.Errorf("wait output has no timed_out field: %s", out)
	}
	return p, time.Since(start)
}

func TestWaitReturnsImmediately(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "one")
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "two")

	p, d := h.wait(t, room, "--after", "0", "--timeout", "10")
	if p.TimedOut || len(p.Messages) != 2 || p.NextCursor != p.Messages[1].ID || p.HasMore {
		t.Errorf("wait = %+v", p)
	}
	if d > 2*time.Second {
		t.Errorf("wait took %v although messages existed", d)
	}

	p, _ = h.wait(t, room, "--after", "0", "--limit", "1")
	if len(p.Messages) != 1 || !p.HasMore || p.TimedOut {
		t.Errorf("wait --limit 1 = %+v", p)
	}
}

func TestWaitTimeout(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "old")
	cursor := h.readJSON(t, room).NextCursor

	p, d := h.wait(t, room, "--after", itoa(cursor), "--timeout", "1")
	if !p.TimedOut || len(p.Messages) != 0 || p.Messages == nil || p.NextCursor != cursor || p.HasMore {
		t.Errorf("timed-out wait = %+v", p)
	}
	if d < time.Second || d > 4*time.Second { // generous upper bound for slow CI runners
		t.Errorf("wait --timeout 1 took %v", d)
	}

	// Without --json a timeout prints nothing and still exits 0.
	code, out, errOut := h.run(nil, "--room", room, "wait", "--after", itoa(cursor), "--timeout", "1")
	if code != ExitOK || out != "" || errOut != "" {
		t.Errorf("plain timeout: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestWaitWakesOnNewMessage(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)

	go func() {
		time.Sleep(700 * time.Millisecond)
		s, err := store.Open(context.Background(), h.env["HRTH_DATA_DIR"])
		if err != nil {
			t.Error(err)
			return
		}
		defer s.Close()
		if _, err := s.InsertMessage(context.Background(), room, "claude", "ready"); err != nil {
			t.Error(err)
		}
	}()

	p, d := h.wait(t, room, "--after", "0", "--timeout", "10")
	if p.TimedOut || len(p.Messages) != 1 || p.Messages[0].Content != "ready" {
		t.Errorf("wait = %+v", p)
	}
	if d < 700*time.Millisecond || d > 5*time.Second { // well before the 10s timeout
		t.Errorf("wait returned after %v; want soon after the message at 700ms", d)
	}
}

func TestWaitRoomDeleted(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(600 * time.Millisecond)
		h.ok(t, nil, "delete", "--room", room, "--yes")
	}()
	start := time.Now()
	code, out, errOut := h.run(nil, "--room", room, "wait", "--after", "0", "--timeout", "10", "--json")
	wg.Wait()
	if code != ExitRoomNotFound || out != "" || !strings.Contains(errOut, "room_not_found") {
		t.Errorf("wait on deleted room: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("deletion noticed after %v", d)
	}
}

func TestWaitErrors(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	tests := []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"--room", room, "wait"}, ExitUsage, "'wait' requires --after"},
		{[]string{"--room", room, "wait", "--after", "0", "--timeout", "0"}, ExitUsage, "timeout must be between 1 and 300 seconds"},
		{[]string{"--room", room, "wait", "--after", "0", "--timeout", "301"}, ExitUsage, "timeout must be between"},
		{[]string{"--room", room, "wait", "--after", "0", "--limit", "0"}, ExitUsage, "limit must be between"},
		{[]string{"--room", "000000000000", "wait", "--after", "0"}, ExitRoomNotFound, "room not found"},
	}
	for _, tt := range tests {
		code, _, errOut := h.run(nil, tt.args...)
		if code != tt.code || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%v: exit %d, %q; want %d containing %q", tt.args, code, errOut, tt.code, tt.msg)
		}
	}
}

func TestWaitInterrupted(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)

	var out, errOut strings.Builder
	code := Run(ctx, []string{"--room", room, "wait", "--after", "0", "--timeout", "10", "--json"}, Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
		Getenv: func(k string) string { return h.env[k] },
	})
	if code != ExitInterrupted || out.String() != "" {
		t.Errorf("interrupted wait: exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
}

func TestInstructions(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "hello")
	before := h.ok(t, nil, "rooms", "--json")

	// Plain Markdown even on a color terminal.
	h.stdoutTTY = true
	out := h.ok(t, nil, "instructions", "--room", room, "--name", "claude", "--color", "always")
	if strings.Contains(out, "\x1b") {
		t.Error("instructions contain escape codes")
	}
	if !strings.HasPrefix(out, "# hrth room instructions\n") || !strings.Contains(out, room) || !strings.Contains(out, "--name claude send") {
		t.Errorf("instructions:\n%s", out)
	}
	// HRTH_DATA_DIR is set in the harness, so commands carry it.
	if !strings.Contains(out, "HRTH_DATA_DIR=") {
		t.Error("instructions omit the custom data directory")
	}
	h.stdoutTTY = false

	if after := h.ok(t, nil, "rooms", "--json"); after != before {
		t.Errorf("instructions changed the room: %s -> %s", before, after)
	}

	tests := []struct {
		args []string
		code int
	}{
		{[]string{"instructions", "--room", "000000000000", "--name", "x"}, ExitRoomNotFound},
		{[]string{"instructions", "--room", "bad", "--name", "x"}, ExitUsage},
		{[]string{"instructions", "--room", room, "--name", " x"}, ExitUsage},
		{[]string{"instructions", "--room", room}, ExitUsage},
	}
	for _, tt := range tests {
		if code, out, _ := h.run(nil, tt.args...); code != tt.code || out != "" {
			t.Errorf("%v: exit %d, stdout %q; want exit %d and no output", tt.args, code, out, tt.code)
		}
	}
}
