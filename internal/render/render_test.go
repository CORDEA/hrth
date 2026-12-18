package render

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hrth-app/hrth/internal/store"
)

var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create)", err)
	}
	if got != string(want) {
		t.Errorf("%s mismatch\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name   string
		in     ModeInput
		format Format
		color  bool
	}{
		{"tty auto", ModeInput{Color: ColorAuto, StdoutTTY: true}, Decorated, true},
		{"tty NO_COLOR", ModeInput{Color: ColorAuto, StdoutTTY: true, NoColor: true}, Decorated, false},
		{"tty always beats NO_COLOR", ModeInput{Color: ColorAlways, StdoutTTY: true, NoColor: true}, Decorated, true},
		{"tty never", ModeInput{Color: ColorNever, StdoutTTY: true}, Decorated, false},
		{"redirected", ModeInput{Color: ColorAuto}, Plain, false},
		{"redirected always", ModeInput{Color: ColorAlways}, Plain, false},
		{"plain on tty", ModeInput{Plain: true, Color: ColorAlways, StdoutTTY: true}, Plain, false},
		{"json on tty", ModeInput{JSON: true, Color: ColorAlways, StdoutTTY: true}, JSON, false},
		{"json beats plain", ModeInput{JSON: true, Plain: true, StdoutTTY: true}, JSON, false},
	}
	for _, tt := range tests {
		f, c := Resolve(tt.in)
		if f != tt.format || c != tt.color {
			t.Errorf("%s: Resolve = (%v, %v), want (%v, %v)", tt.name, f, c, tt.format, tt.color)
		}
	}
}

func TestSanitize(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"日本語 ok", "日本語 ok"},
		{"line\nbreak\tand tab", "line\nbreak\tand tab"},
		{"crlf\r\nline", "crlf\nline"},
		{"carriage\rreturn", "carriage^Mreturn"},
		{"\x1b[31mred\x1b[0m", "^[[31mred^[[0m"},
		{"\x1b]0;title\x07", "^[]0;title^G"},
		{"\x1b]52;c;ZXZpbA==\x07", "^[]52;c;ZXZpbA==^G"},
		{"nul\x00del\x7f", "nul^@del^?"},
		{"c1 csi \u009b31m", "c1 csi <U+009B>31m"},
		{"bidi ‮evil", "bidi <U+202E>evil"},
		{"isolate ⁦x⁩", "isolate <U+2066>x<U+2069>"},
		{"sep x", "sep<U+2028>x"},
		{"bad \xff utf8", "bad � utf8"},
	}
	for _, tt := range tests {
		if got := Sanitize(tt.in); got != tt.want {
			t.Errorf("Sanitize(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func FuzzSanitize(f *testing.F) {
	for _, s := range []string{"", "a\x1b[2Jb", "\r\n\r", "\u009b‮", "\xff\xfe", "日本\t語\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Sanitize(s)
		if !utf8.ValidString(out) {
			t.Fatalf("invalid UTF-8 output %q", out)
		}
		for _, r := range out {
			if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || isUnsafeUnicode(r) {
				t.Fatalf("Sanitize(%q) = %q contains %U", s, out, r)
			}
		}
		if Sanitize(out) != out {
			t.Fatalf("not idempotent: %q -> %q -> %q", s, out, Sanitize(out))
		}
	})
}

func TestParticipantColor(t *testing.T) {
	// Fixed expectations: colors must not change between versions or
	// processes, since the same name must look the same everywhere.
	want := map[string]string{
		"codex":    ParticipantColor("codex"),
		"claude":   ParticipantColor("claude"),
		"human":    ParticipantColor("human"),
		"reviewer": ParticipantColor("reviewer"),
	}
	for name, c := range want {
		for i := 0; i < 3; i++ {
			if got := ParticipantColor(name); got != c {
				t.Errorf("ParticipantColor(%q) changed: %q then %q", name, c, got)
			}
		}
	}
	// Pin the algorithm: FNV-1a 32, computed independently, modulo palette size.
	if got, want := ParticipantColor("codex"), participantPalette[fnv32a("codex")%6]; got != want {
		t.Errorf("ParticipantColor(codex) = %q, want %q", got, want)
	}
	seen := map[string]bool{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		seen[ParticipantColor(n)] = true
	}
	if len(seen) < 3 {
		t.Errorf("only %d colors used across 12 names", len(seen))
	}
}

// fnv32a is an independent FNV-1a implementation used to pin the hash.
func fnv32a(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

var sampleTime = time.Date(2026, 12, 18, 10, 20, 8, 0, time.UTC)

func sampleMessages() []store.Message {
	return []store.Message{
		{ID: 1, RoomID: "8f2a9c31d4e7", Sender: "codex", Content: "I'll implement the storage layer first.", CreatedAt: sampleTime},
		{ID: 2, RoomID: "8f2a9c31d4e7", Sender: "claude", Content: "Plan:\n  1. parse flags\n\t2. tabbed\n\nDone.", CreatedAt: sampleTime.Add(4 * time.Second)},
		{ID: 3, RoomID: "8f2a9c31d4e7", Sender: "reviewer", Content: "This is a long line that should wrap at the terminal width because it keeps going and going past the edge.", CreatedAt: sampleTime.Add(54 * time.Second)},
		{ID: 4, RoomID: "8f2a9c31d4e7", Sender: "evil\x1b[31m", Content: "\x1b]0;title\x07hi\rthere", CreatedAt: sampleTime.Add(60 * time.Second)},
	}
}

func renderAll(t *testing.T, st Style) string {
	t.Helper()
	var b bytes.Buffer
	for _, m := range sampleMessages() {
		if err := WriteMessage(&b, st, m); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

func TestMessageGolden(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	golden(t, "plain", renderAll(t, Style{Format: Plain, Loc: jst, Width: 50}))
	golden(t, "decorated", renderAll(t, Style{Format: Decorated, Loc: jst, Width: 50}))
	golden(t, "decorated-nowrap", renderAll(t, Style{Format: Decorated, Loc: jst}))
	golden(t, "decorated-color", renderAll(t, Style{Format: Decorated, Color: true, Loc: jst, Width: 50}))
}

func TestDecoratedNoTrailingSpaces(t *testing.T) {
	out := renderAll(t, Style{Format: Decorated, Loc: time.UTC, Width: 50})
	for i, l := range strings.Split(out, "\n") {
		if strings.HasSuffix(l, " ") {
			t.Errorf("line %d has trailing spaces: %q", i+1, l)
		}
		if n := utf8.RuneCountInString(l); n > 50 {
			t.Errorf("line %d is %d columns, wider than 50: %q", i+1, n, l)
		}
	}
}

func TestWrap(t *testing.T) {
	tests := []struct {
		line  string
		width int
		want  []string
	}{
		{"short", 10, []string{"short"}},
		{"exactly 10", 10, []string{"exactly 10"}},
		{"hello world again", 11, []string{"hello world", "again"}},
		{"abcdefghijklmnop", 5, []string{"abcde", "fghij", "klmno", "p"}},
		{"日本語の文章を折り返す", 4, []string{"日本語の", "文章を折", "り返す"}},
		{"anything", 0, []string{"anything"}},
	}
	for _, tt := range tests {
		got := wrap(tt.line, tt.width)
		if strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("wrap(%q, %d) = %q, want %q", tt.line, tt.width, got, tt.want)
		}
	}
}

func TestWriteRooms(t *testing.T) {
	var b bytes.Buffer
	rooms := []store.Room{
		{ID: "8f2a9c31d4e7", CreatedAt: sampleTime, MessageCount: 24},
		{ID: "c91b84f2a013", CreatedAt: sampleTime.Add(50 * time.Minute), MessageCount: 1200},
	}
	if err := WriteRooms(&b, Style{Format: Decorated, Color: true, Loc: time.FixedZone("JST", 9*3600)}, rooms); err != nil {
		t.Fatal(err)
	}
	golden(t, "rooms", b.String())

	b.Reset()
	if err := WriteRooms(&b, Style{Format: Plain}, nil); err != nil || b.Len() != 0 {
		t.Errorf("WriteRooms(nil) wrote %q, %v", b.String(), err)
	}
}

func TestBannerGolden(t *testing.T) {
	info := SessionInfo{Room: "8f2a9c31d4e7", Name: "human", Mode: "interactive"}
	var b bytes.Buffer
	WriteBanner(&b, Style{Format: Decorated, Width: 80}, info)
	golden(t, "banner", b.String())

	b.Reset()
	WriteBanner(&b, Style{Format: Decorated, Color: true, Width: 80}, info)
	golden(t, "banner-color", b.String())

	b.Reset()
	WriteBanner(&b, Style{Format: Decorated, Width: 24}, SessionInfo{Room: "8f2a9c31d4e7", Mode: "read-only"})
	for i, l := range strings.Split(b.String(), "\n") {
		if n := utf8.RuneCountInString(l); n > 24 {
			t.Errorf("banner line %d is %d columns at width 24: %q", i+1, n, l)
		}
	}

	b.Reset()
	WriteBanner(&b, Style{Format: Decorated, Width: 22}, SessionInfo{Room: "8f2a9c31d4e7", Mode: "read-only"})
	golden(t, "banner-narrow", b.String())
	for i, l := range strings.Split(b.String(), "\n") {
		if n := utf8.RuneCountInString(l); n > 22 {
			t.Errorf("narrow banner line %d is %d columns: %q", i+1, n, l)
		}
	}
}

func TestBannerIsPrintableASCII(t *testing.T) {
	var b bytes.Buffer
	WriteBanner(&b, Style{Format: Decorated, Width: 80}, SessionInfo{Room: "8f2a9c31d4e7", Mode: "read-only"})
	for i, r := range b.String() {
		if r != '\n' && (r < 0x20 || r > 0x7e) {
			t.Fatalf("non-printable or non-ASCII %U at byte %d", r, i)
		}
	}
}
