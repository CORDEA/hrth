//go:build !windows

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// ptySession is the real binary running on a pseudo-terminal.
type ptySession struct {
	cmd  *exec.Cmd
	ptmx *os.File // our side: what we write is typed, what we read is shown
	tty  *os.File // the process's terminal, kept open to inspect its mode
	mu   sync.Mutex
	out  strings.Builder
	done chan error
}

func startPTY(t *testing.T, data string, args ...string) *ptySession {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	if err := pty.Setsize(ptmx, &pty.Winsize{Rows: 24, Cols: 80}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), "HRTH_DATA_DIR="+data, "NO_COLOR=1", "TERM=xterm")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	// Deliberately not the terminal's session leader: on macOS the terminal
	// is reset to defaults when its session leader exits, which would hide a
	// failure to restore it.
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &ptySession{cmd: cmd, ptmx: ptmx, tty: tty, done: make(chan error, 1)}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			s.mu.Lock()
			s.out.Write(buf[:n])
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	go func() { s.done <- cmd.Wait() }()
	t.Cleanup(func() {
		cmd.Process.Kill()
		ptmx.Close()
		tty.Close()
	})
	return s
}

func (s *ptySession) screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.String()
}

func (s *ptySession) waitFor(t *testing.T, what string, cond func(string) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond(s.screen()) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; screen:\n%q", what, s.screen())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s *ptySession) typeKeys(t *testing.T, keys string) {
	t.Helper()
	if _, err := io.WriteString(s.ptmx, keys); err != nil {
		t.Fatal(err)
	}
}

func (s *ptySession) exitCode(t *testing.T) int {
	t.Helper()
	select {
	case err := <-s.done:
		if err == nil {
			return 0
		}
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("process did not exit")
	}
	return -1
}

func TestInteractiveOnTerminal(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	room := strings.TrimSpace(hrth(t, data, "", "create").stdout)
	hrth(t, data, "", "--room", room, "--name", "codex", "send", "I'll implement the storage layer first.")

	s := startPTY(t, data, "--room", room, "--name", "human", "--watch")
	s.waitFor(t, "prompt", func(o string) bool { return strings.HasSuffix(o, "human > ") })
	if !isRaw(t, s) {
		t.Fatal("terminal is not in raw mode during the session")
	}

	s.typeKeys(t, "Keep dependencies ")
	s.waitFor(t, "echo", func(o string) bool { return strings.HasSuffix(o, "human > Keep dependencies ") })

	// Another process speaks while the human is typing.
	hrth(t, data, "", "--room", room, "--name", "claude", "send", "I'll work on the CLI interface.")
	s.waitFor(t, "message above the redrawn prompt", func(o string) bool {
		i := strings.LastIndex(o, "I'll work on the CLI interface.")
		return i >= 0 && strings.HasSuffix(o[i:], "human > Keep dependencies ")
	})

	s.typeKeys(t, "minimal, please.\r")
	s.waitFor(t, "own message", func(o string) bool { return strings.Contains(o, "          Keep dependencies minimal, please.\r\n") })

	s.typeKeys(t, "\x03")
	if code := s.exitCode(t); code != 130 {
		t.Errorf("Ctrl+C: exit %d, want 130", code)
	}
	if isRaw(t, s) {
		t.Error("terminal left in raw mode after Ctrl+C")
	}

	r := hrth(t, data, "", "--room", room, "read", "--json", "--limit", "1")
	if !strings.Contains(r.stdout, `"sender":"human","content":"Keep dependencies minimal, please."`) {
		t.Errorf("stored message: %s", r.stdout)
	}
}

func TestInteractiveRestoresTerminalOnSignal(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	room := strings.TrimSpace(hrth(t, data, "", "create").stdout)

	for _, sig := range []os.Signal{syscall.SIGTERM, os.Interrupt} {
		s := startPTY(t, data, "--room", room, "--name", "human", "--watch")
		s.waitFor(t, "prompt", func(o string) bool { return strings.HasSuffix(o, "human > ") })
		if !isRaw(t, s) {
			t.Fatal("terminal is not in raw mode during the session")
		}
		s.typeKeys(t, "half typed")
		s.waitFor(t, "echo", func(o string) bool { return strings.HasSuffix(o, "half typed") })
		if err := s.cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
		if code := s.exitCode(t); code != 130 {
			t.Errorf("%v: exit %d, want 130", sig, code)
		}
		if isRaw(t, s) {
			t.Errorf("%v: terminal left in raw mode", sig)
		}
	}
}

func TestInteractiveCtrlDOnTerminal(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	room := strings.TrimSpace(hrth(t, data, "", "create").stdout)
	s := startPTY(t, data, "--room", room, "--name", "human", "--watch")
	s.waitFor(t, "prompt", func(o string) bool { return strings.HasSuffix(o, "human > ") })
	s.typeKeys(t, "\x04")
	if code := s.exitCode(t); code != 0 {
		t.Errorf("Ctrl+D: exit %d, want 0", code)
	}
	if isRaw(t, s) {
		t.Error("terminal left in raw mode after Ctrl+D")
	}
}

// isRaw reports whether the terminal has line editing (canonical mode) and
// echo turned off, as raw mode does.
func isRaw(t *testing.T, s *ptySession) bool {
	t.Helper()
	out, err := exec.Command("stty", "-a", "-f", s.tty.Name()).CombinedOutput()
	if err != nil {
		// GNU stty takes -F instead of -f.
		out, err = exec.Command("stty", "-a", "-F", s.tty.Name()).CombinedOutput()
	}
	if err != nil {
		t.Fatalf("stty: %v: %s", err, out)
	}
	fields := strings.Fields(string(out))
	has := func(flag string) bool {
		for _, f := range fields {
			if f == flag {
				return true
			}
		}
		return false
	}
	return has("-icanon") && has("-echo")
}
