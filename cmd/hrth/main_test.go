package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var binary string

// TestMain builds the real binary once so tests can run it as independent
// processes sharing one data directory.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hrth-e2e")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "hrth")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	code           int
	stdout, stderr string
}

func hrth(t *testing.T, dataDir, stdin string, args ...string) result {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), "HRTH_DATA_DIR="+dataDir, "NO_COLOR=")
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	r := result{stdout: out.String(), stderr: errOut.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run hrth: %v", err)
	}
	return r
}

func TestProcessesShareARoom(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")

	r := hrth(t, data, "", "create")
	if r.code != 0 {
		t.Fatalf("create: %+v", r)
	}
	room := strings.TrimSpace(r.stdout)

	// Several agents send at the same time, each from its own process.
	names := []string{"codex", "claude", "reviewer", "human"}
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				if r := hrth(t, data, "", "--room", room, "--name", name, "send", fmt.Sprintf("%s %d", name, i)); r.code != 0 {
					t.Errorf("send: %+v", r)
				}
			}
		}()
	}
	wg.Wait()
	if r := hrth(t, data, "line 1\nline 2\n", "--room", room, "--name", "codex", "send", "--stdin"); r.code != 0 {
		t.Fatalf("send --stdin: %+v", r)
	}

	r = hrth(t, data, "", "--room", room, "read", "--after", "0", "--json")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("read: %+v", r)
	}
	var page struct {
		Messages []struct {
			ID      int64  `json:"id"`
			Sender  string `json:"sender"`
			Content string `json:"content"`
		} `json:"messages"`
		NextCursor int64 `json:"next_cursor"`
		HasMore    bool  `json:"has_more"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &page); err != nil {
		t.Fatalf("read output is not JSON: %v\n%s", err, r.stdout)
	}
	if len(page.Messages) != 21 || page.HasMore {
		t.Fatalf("got %d messages (has_more=%v), want 21", len(page.Messages), page.HasMore)
	}
	last := page.Messages[len(page.Messages)-1]
	if last.Content != "line 1\nline 2" || page.NextCursor != last.ID {
		t.Errorf("last message %+v, next_cursor %d", last, page.NextCursor)
	}

	// Plain output when stdout is not a terminal; no escape codes.
	r = hrth(t, data, "", "--room", room, "read", "--limit", "1")
	if r.stdout != "" && strings.Contains(r.stdout, "\x1b") {
		t.Errorf("redirected read contains escape codes: %q", r.stdout)
	}
	if !strings.Contains(r.stdout, "] codex: line 1\n  line 2\n") {
		t.Errorf("plain read = %q", r.stdout)
	}

	// History survives all processes ending: a new process deletes it.
	if r := hrth(t, data, "", "delete", "--room", room); r.code != 2 {
		t.Errorf("delete without --yes and no TTY: exit %d, want 2", r.code)
	}
	if r := hrth(t, data, "", "delete", "--room", room, "--yes"); r.code != 0 {
		t.Errorf("delete --yes: %+v", r)
	}
	if r := hrth(t, data, "", "--room", room, "read"); r.code != 3 || r.stderr != "error: room not found: "+room+"\n" {
		t.Errorf("read deleted room: %+v", r)
	}
}

func TestExitCodes(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	tests := []struct {
		args []string
		code int
	}{
		{[]string{"--version"}, 0},
		{[]string{"rooms"}, 0},
		{[]string{"bogus"}, 2},
		{[]string{"--room", "000000000000", "read"}, 3},
		{[]string{"--room", "000000000000", "--name", "a", "send", "x"}, 3},
		{[]string{"--room", "nothex", "read"}, 2},
	}
	for _, tt := range tests {
		if r := hrth(t, data, "", tt.args...); r.code != tt.code {
			t.Errorf("hrth %v: exit %d, want %d (stderr %q)", tt.args, r.code, tt.code, r.stderr)
		}
	}
}

// TestAgentConversation runs the agent loop from the instructions with two
// independent processes: each waits on its cursor and replies to the other.
func TestAgentConversation(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	room := strings.TrimSpace(hrth(t, data, "", "create").stdout)

	if r := hrth(t, data, "", "instructions", "--room", room, "--name", "codex"); r.code != 0 || !strings.Contains(r.stdout, room) {
		t.Fatalf("instructions: %+v", r)
	}

	type page struct {
		Messages []struct {
			ID      int64  `json:"id"`
			Sender  string `json:"sender"`
			Content string `json:"content"`
		} `json:"messages"`
		NextCursor int64 `json:"next_cursor"`
		TimedOut   bool  `json:"timed_out"`
	}
	wait := func(cursor int64) page {
		r := hrth(t, data, "", "--room", room, "wait", "--after", fmt.Sprint(cursor), "--timeout", "10", "--json")
		var p page
		if r.code != 0 || json.Unmarshal([]byte(r.stdout), &p) != nil {
			t.Fatalf("wait: %+v", r)
		}
		return p
	}

	// claude starts waiting before codex says anything.
	got := make(chan page, 1)
	go func() { got <- wait(0) }()
	time.Sleep(300 * time.Millisecond)
	if r := hrth(t, data, "", "--room", room, "--name", "codex", "send", "The implementation is ready for review."); r.code != 0 {
		t.Fatalf("send: %+v", r)
	}
	p := <-got
	if p.TimedOut || len(p.Messages) != 1 || p.Messages[0].Sender != "codex" {
		t.Fatalf("claude's wait = %+v", p)
	}
	claudeCursor := p.NextCursor

	// codex waits after its own message; claude replies.
	codexCursor := p.Messages[0].ID
	go func() { got <- wait(codexCursor) }()
	time.Sleep(300 * time.Millisecond)
	hrth(t, data, "", "--room", room, "--name", "claude", "send", "I'll review the implementation.")
	p = <-got
	if len(p.Messages) != 1 || p.Messages[0].Sender != "claude" {
		t.Fatalf("codex's wait = %+v", p)
	}

	// claude's next wait sees its own reply (to be skipped by sender) and
	// nothing it has already processed.
	p = wait(claudeCursor)
	if len(p.Messages) != 1 || p.Messages[0].Sender != "claude" || p.Messages[0].ID <= claudeCursor {
		t.Fatalf("claude's second wait = %+v", p)
	}
}

// TestWatchStream runs a read-only watch as its own process with stdout piped,
// as an external tool would, and stops it with a real interrupt signal.
func TestWatchStream(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	room := strings.TrimSpace(hrth(t, data, "", "create").stdout)
	hrth(t, data, "", "--room", room, "--name", "codex", "send", "before")

	cmd := exec.Command(binary, "--room", room, "--watch", "--read-only", "--json")
	cmd.Env = append(os.Environ(), "HRTH_DATA_DIR="+data)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()

	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	next := func() map[string]any {
		t.Helper()
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatalf("stream ended early; stderr %q", stderr.String())
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("not JSON: %q", l)
			}
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("no message within 5s")
			return nil
		}
	}

	if m := next(); m["content"] != "before" {
		t.Fatalf("first line = %v", m)
	}
	hrth(t, data, "", "--room", room, "--name", "claude", "send", "after")
	if m := next(); m["content"] != "after" || m["sender"] != "claude" {
		t.Fatalf("second line = %v", m)
	}

	if runtime.GOOS == "windows" {
		return // no portable way to send an interrupt
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 130 {
		t.Errorf("after interrupt: %v, want exit 130", err)
	}
	// JSON mode reports why the stream ended, for programs reading it.
	if got := stderr.String(); got != `{"error":{"code":"interrupted","message":"interrupted"}}`+"\n" {
		t.Errorf("stderr = %q", got)
	}
}
