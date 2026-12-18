package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hrth-app/hrth/internal/chat"
)

// harness runs commands in-process against an isolated data directory.
type harness struct {
	env       map[string]string
	stdinTTY  bool
	stdoutTTY bool
	width     int
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return &harness{env: map[string]string{"HRTH_DATA_DIR": filepath.Join(t.TempDir(), "data")}}
}

func (h *harness) run(stdin io.Reader, args ...string) (code int, stdout, stderr string) {
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	var out, errOut bytes.Buffer
	code = Run(context.Background(), args, Env{
		Stdin:     stdin,
		Stdout:    &out,
		Stderr:    &errOut,
		Getenv:    func(k string) string { return h.env[k] },
		StdinTTY:  h.stdinTTY,
		StdoutTTY: h.stdoutTTY,
		Width:     func() int { return h.width },
		Loc:       time.UTC,
	})
	return code, out.String(), errOut.String()
}

// ok runs a command that must succeed and returns its stdout.
func (h *harness) ok(t *testing.T, stdin io.Reader, args ...string) string {
	t.Helper()
	code, out, errOut := h.run(stdin, args...)
	if code != ExitOK {
		t.Fatalf("hrth %s: exit %d, stderr %q", strings.Join(args, " "), code, errOut)
	}
	return out
}

func (h *harness) createRoom(t *testing.T) string {
	t.Helper()
	id := strings.TrimSpace(h.ok(t, nil, "create"))
	if err := chat.ValidateRoomID(id); err != nil {
		t.Fatalf("create printed %q", id)
	}
	return id
}

type jsonMessage struct {
	ID        int64  `json:"id"`
	RoomID    string `json:"room_id"`
	Sender    string `json:"sender"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type jsonPage struct {
	Messages   []jsonMessage `json:"messages"`
	NextCursor int64         `json:"next_cursor"`
	HasMore    bool          `json:"has_more"`
}

func decodeStrict(t *testing.T, s string, v any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	if dec.More() {
		t.Fatalf("trailing data after JSON: %q", s)
	}
}

func (h *harness) readJSON(t *testing.T, room string, extra ...string) jsonPage {
	t.Helper()
	var p jsonPage
	decodeStrict(t, h.ok(t, nil, append([]string{"--room", room, "read", "--json"}, extra...)...), &p)
	return p
}

var rfc3339UTC = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`)

func TestCreate(t *testing.T) {
	h := newHarness(t)
	out := h.ok(t, nil, "create")
	if !regexp.MustCompile(`^[0-9a-f]{12}\n$`).MatchString(out) {
		t.Errorf("create stdout = %q, want only the ID", out)
	}

	// No banner on a terminal either.
	h.stdoutTTY = true
	if out := h.ok(t, nil, "create"); len(out) != 13 {
		t.Errorf("create on TTY = %q", out)
	}

	var created struct {
		ID        string `json:"id"`
		CreatedAt string `json:"created_at"`
	}
	decodeStrict(t, h.ok(t, nil, "create", "--json"), &created)
	if chat.ValidateRoomID(created.ID) != nil || !rfc3339UTC.MatchString(created.CreatedAt) {
		t.Errorf("create --json = %+v", created)
	}
}

func TestRooms(t *testing.T) {
	h := newHarness(t)
	if out := h.ok(t, nil, "rooms"); out != "" {
		t.Errorf("rooms with no rooms = %q, want empty", out)
	}
	if out := h.ok(t, nil, "rooms", "--json"); out != "{\"rooms\":[]}\n" {
		t.Errorf("rooms --json with no rooms = %q", out)
	}

	a := h.createRoom(t)
	b := h.createRoom(t)
	h.ok(t, nil, "--room", a, "--name", "codex", "send", "hi")
	h.ok(t, nil, "--room", a, "--name", "codex", "send", "again")

	var list struct {
		Rooms []struct {
			ID           string `json:"id"`
			CreatedAt    string `json:"created_at"`
			MessageCount int64  `json:"message_count"`
		} `json:"rooms"`
	}
	decodeStrict(t, h.ok(t, nil, "rooms", "--json"), &list)
	counts := map[string]int64{}
	for _, r := range list.Rooms {
		counts[r.ID] = r.MessageCount
		if !rfc3339UTC.MatchString(r.CreatedAt) {
			t.Errorf("created_at = %q", r.CreatedAt)
		}
	}
	if len(list.Rooms) != 2 || counts[a] != 2 || counts[b] != 0 {
		t.Errorf("rooms --json = %+v", list)
	}

	out := h.ok(t, nil, "rooms")
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "ROOM ID ") || !strings.Contains(out, a) {
		t.Errorf("rooms table:\n%s", out)
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("rooms output contains escape codes:\n%q", out)
	}
}

func TestSendAndRead(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)

	// Empty room.
	if p := h.readJSON(t, room); len(p.Messages) != 0 || p.NextCursor != 0 || p.HasMore || p.Messages == nil {
		t.Errorf("read on empty room = %+v", p)
	}
	if p := h.readJSON(t, room, "--after", "17"); len(p.Messages) != 0 || p.NextCursor != 17 {
		t.Errorf("read --after 17 on empty room = %+v, want cursor preserved", p)
	}

	if out := h.ok(t, nil, "--room", room, "--name", "codex", "send", "Implementation completed."); out != "" {
		t.Errorf("send printed %q, want nothing", out)
	}

	var sent jsonMessage
	decodeStrict(t, h.ok(t, nil, "send", "--json", "--room", room, "--name", "claude", "--", "-1 is wrong"), &sent)
	if sent.Content != "-1 is wrong" || sent.Sender != "claude" || sent.RoomID != room || !rfc3339UTC.MatchString(sent.CreatedAt) {
		t.Errorf("send --json = %+v", sent)
	}

	multi := "# Review\n\n  - indented\n\tand tabbed\n"
	h.ok(t, strings.NewReader(multi+"\n"), "--room", room, "--name", "reviewer", "send", "--stdin")

	p := h.readJSON(t, room)
	if len(p.Messages) != 3 || p.HasMore {
		t.Fatalf("read = %+v", p)
	}
	if p.Messages[0].Content != "Implementation completed." || p.Messages[2].Content != multi {
		t.Errorf("contents = %q, %q", p.Messages[0].Content, p.Messages[2].Content)
	}
	if p.NextCursor != p.Messages[2].ID {
		t.Errorf("next_cursor = %d, want %d", p.NextCursor, p.Messages[2].ID)
	}

	// Pagination with a cursor: oldest unread first.
	first := p.Messages[0].ID
	p1 := h.readJSON(t, room, "--after", "0", "--limit", "2")
	if len(p1.Messages) != 2 || !p1.HasMore || p1.Messages[0].ID != first || p1.NextCursor != p1.Messages[1].ID {
		t.Errorf("page 1 = %+v", p1)
	}
	p2 := h.readJSON(t, room, "--after", itoa(p1.NextCursor), "--limit", "2")
	if len(p2.Messages) != 1 || p2.HasMore {
		t.Errorf("page 2 = %+v", p2)
	}
	// Without a cursor: the most recent messages, in chronological order.
	latest := h.readJSON(t, room, "--limit", "2")
	if len(latest.Messages) != 2 || latest.Messages[0].Sender != "claude" || latest.Messages[1].Sender != "reviewer" || latest.HasMore {
		t.Errorf("latest = %+v", latest)
	}

	plain := h.ok(t, nil, "--room", room, "read", "--plain")
	if !strings.Contains(plain, "] codex: Implementation completed.\n") || !strings.Contains(plain, "\n    - indented\n") {
		t.Errorf("plain read:\n%s", plain)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestSendStdinStripsOneNewline(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	for _, tt := range []struct{ in, want string }{
		{"hello\n", "hello"},
		{"hello\r\n", "hello"},
		{"hello\n\n", "hello\n"},
		{"hello", "hello"},
	} {
		h.ok(t, strings.NewReader(tt.in), "--room", room, "--name", "n", "send", "--stdin")
		p := h.readJSON(t, room, "--limit", "1")
		if got := p.Messages[0].Content; got != tt.want {
			t.Errorf("stdin %q stored as %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestReadDecoratedAndColor(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "hello")

	h.stdoutTTY = true
	h.width = 80
	if out := h.ok(t, nil, "--room", room, "read"); !strings.Contains(out, "\x1b[") || !strings.Contains(out, "\n          hello\n") {
		t.Errorf("decorated read = %q, want colors and indented content", out)
	}
	h.env["NO_COLOR"] = "1"
	if out := h.ok(t, nil, "--room", room, "read"); strings.Contains(out, "\x1b") {
		t.Errorf("NO_COLOR read = %q, want no escapes", out)
	}
	if out := h.ok(t, nil, "--room", room, "read", "--color", "always"); !strings.Contains(out, "\x1b[") {
		t.Errorf("--color always should override NO_COLOR: %q", out)
	}
	if out := h.ok(t, nil, "--room", room, "read", "--plain", "--color", "always"); strings.Contains(out, "\x1b") {
		t.Errorf("--plain must override --color always: %q", out)
	}
	if out := h.ok(t, nil, "--room", room, "read", "--json", "--color", "always"); strings.Contains(out, "\x1b") {
		t.Errorf("--json must override --color always: %q", out)
	}
}

func TestReadNeutralizesEscapes(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	evil := "\x1b]0;pwned\x07\x1b]52;c;ZXZpbA==\x07\x1b[2Jtext\rover"
	h.ok(t, nil, "--room", room, "--name", "x", "send", evil)

	for _, args := range [][]string{{"read", "--plain"}, {"read"}} {
		h.stdoutTTY = args[len(args)-1] == "read"
		out := h.ok(t, nil, append([]string{"--room", room}, args...)...)
		if strings.Contains(out, "\x07") || strings.Contains(out, "\r") || strings.Contains(out, "\x1b]") || strings.Contains(out, "\x1b[2J") {
			t.Errorf("%v output contains raw control sequences: %q", args, out)
		}
	}
	// JSON keeps the original content, escaped.
	h.stdoutTTY = false
	p := h.readJSON(t, room)
	if p.Messages[0].Content != evil {
		t.Errorf("JSON content = %q, want original", p.Messages[0].Content)
	}
	if out := h.ok(t, nil, "--room", room, "read", "--json"); strings.ContainsAny(out, "\x1b\x07\r") {
		t.Errorf("raw control characters in JSON: %q", out)
	}
}

func TestDelete(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	h.ok(t, nil, "--room", room, "--name", "codex", "send", "hi")

	// Not a terminal and no --yes.
	code, _, errOut := h.run(nil, "delete", "--room", room)
	if code != ExitUsage || !strings.Contains(errOut, "--yes") {
		t.Errorf("delete without --yes: exit %d, %q", code, errOut)
	}

	// Interactive confirmation.
	h.stdinTTY = true
	code, _, errOut = h.run(strings.NewReader("n\n"), "delete", "--room", room)
	if code != ExitRuntime || !strings.Contains(errOut, "Delete room "+room+" and its 1 messages") || !strings.Contains(errOut, "cancelled") {
		t.Errorf("declined delete: exit %d, %q", code, errOut)
	}
	if p := h.readJSON(t, room); len(p.Messages) != 1 {
		t.Fatal("room changed after declined delete")
	}
	h.ok(t, strings.NewReader("y\n"), "delete", "--room", room)
	code, _, errOut = h.run(nil, "--room", room, "read")
	if code != ExitRoomNotFound || errOut != "error: room not found: "+room+"\n" {
		t.Errorf("read after delete: exit %d, %q", code, errOut)
	}

	// --yes skips the prompt; --json reports the deletion.
	h.stdinTTY = false
	room2 := h.createRoom(t)
	var del struct {
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
	}
	decodeStrict(t, h.ok(t, nil, "delete", "--room", room2, "--yes", "--json"), &del)
	if del.ID != room2 || !del.Deleted {
		t.Errorf("delete --json = %+v", del)
	}
	code, _, _ = h.run(nil, "delete", "--room", room2, "-y")
	if code != ExitRoomNotFound {
		t.Errorf("deleting a missing room: exit %d, want %d", code, ExitRoomNotFound)
	}
}

func TestCommandErrors(t *testing.T) {
	h := newHarness(t)
	room := h.createRoom(t)
	const missing = "000000000000"
	big := strings.Repeat("a", chat.MaxContentBytes+1)

	tests := []struct {
		name    string
		stdin   string
		args    []string
		code    int
		wantErr string
	}{
		{"bad room id", "", []string{"--room", "XYZ", "read"}, ExitUsage, "invalid room ID"},
		{"missing room read", "", []string{"--room", missing, "read"}, ExitRoomNotFound, "room not found: " + missing},
		{"missing room send", "", []string{"--room", missing, "--name", "n", "send", "x"}, ExitRoomNotFound, "room not found"},
		{"empty message", "", []string{"--room", room, "--name", "n", "send", "   "}, ExitUsage, "message is empty"},
		{"empty stdin", "\n", []string{"--room", room, "--name", "n", "send", "--stdin"}, ExitUsage, "message is empty"},
		{"oversized message", "", []string{"--room", room, "--name", "n", "send", big}, ExitUsage, "message exceeds the maximum size"},
		{"oversized stdin", big + "\n", []string{"--room", room, "--name", "n", "send", "--stdin"}, ExitUsage, "message exceeds the maximum size"},
		{"invalid utf8 stdin", "ok\xff", []string{"--room", room, "--name", "n", "send", "--stdin"}, ExitUsage, "not valid UTF-8"},
		{"bad name", "", []string{"--room", room, "--name", "a\x1bb", "send", "x"}, ExitUsage, "control characters"},
		{"whitespace name", "", []string{"--room", room, "--name", "  ", "send", "x"}, ExitUsage, "participant name is required"},
		{"limit too big", "", []string{"--room", room, "read", "--limit", "1001"}, ExitUsage, "limit must be between 1 and 1000"},
		{"limit zero", "", []string{"--room", room, "read", "--limit", "0"}, ExitUsage, "limit must be between"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := h.run(strings.NewReader(tt.stdin), tt.args...)
			if code != tt.code || !strings.Contains(errOut, tt.wantErr) {
				t.Errorf("exit %d, stderr %q; want exit %d containing %q", code, errOut, tt.code, tt.wantErr)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
		})
	}

	// Nothing invalid was stored.
	if p := h.readJSON(t, room); len(p.Messages) != 0 {
		t.Errorf("invalid sends stored messages: %+v", p.Messages)
	}

	// Errors are JSON on stderr when --json is given; stdout stays empty.
	code, out, errOut := h.run(nil, "--room", missing, "read", "--json")
	var e struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if code != ExitRoomNotFound || out != "" || json.Unmarshal([]byte(errOut), &e) != nil || e.Error.Code != KindRoomNotFound {
		t.Errorf("JSON error: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestInterrupted(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	code := Run(ctx, []string{"create"}, Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
		Getenv: func(k string) string { return h.env[k] },
	})
	if code != ExitInterrupted {
		t.Errorf("exit %d, want %d (stderr %q)", code, ExitInterrupted, errOut.String())
	}
}
