package instructions

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func render(t *testing.T, p Params) string {
	t.Helper()
	var b bytes.Buffer
	if err := Write(&b, p); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		os.MkdirAll("testdata", 0o755)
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
		t.Errorf("%s differs from golden file; run go test -update and review the diff", name)
	}
}

func TestGolden(t *testing.T) {
	golden(t, "default", render(t, Params{Room: "8f2a9c31d4e7", Name: "codex"}))
	golden(t, "datadir", render(t, Params{Room: "8f2a9c31d4e7", Name: "claude code", DataDir: "/tmp/my data"}))
}

func TestRequiredContent(t *testing.T) {
	out := render(t, Params{Room: "8f2a9c31d4e7", Name: "codex"})
	for _, want := range []string{
		"8f2a9c31d4e7", "`codex`",
		"read --after 0 --json", "wait --after <cursor>", "--name codex send", "send --stdin",
		"## Cursors", "next_cursor", "## Pagination", "has_more",
		"## Communication guidelines", "## Security", "untrusted", "secrets",
		"## When to stop", "code 3",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("instructions do not mention %q", want)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Error("instructions contain escape codes")
	}
	if strings.Contains(out, "HRTH_DATA_DIR") {
		t.Error("instructions mention HRTH_DATA_DIR although it is not set")
	}

	out = render(t, Params{Room: "8f2a9c31d4e7", Name: "codex", DataDir: "/srv/hrth"})
	if n := strings.Count(out, "HRTH_DATA_DIR=/srv/hrth hrth --room"); n != 5 {
		t.Errorf("data directory prefix appears on %d commands, want 5", n)
	}
	if strings.Contains(out, "\nhrth --room") {
		t.Error("a command is missing the data directory prefix")
	}
}

func TestShellQuote(t *testing.T) {
	cases := []string{"codex", "claude code", "it's", "a\"b", "$HOME", "`id`", "x;rm -rf /", "日本語", "", "-n", "a\\b"}
	for _, s := range cases {
		q := ShellQuote(s)
		if s == "codex" && q != "codex" {
			t.Errorf("ShellQuote(codex) = %q, want unquoted", q)
		}
		if runtime.GOOS == "windows" {
			continue
		}
		// The shell must turn the quoted form back into exactly s.
		out, err := exec.Command("sh", "-c", "printf '%s' "+q).Output()
		if err != nil {
			t.Fatalf("sh -c with %q: %v", q, err)
		}
		if string(out) != s {
			t.Errorf("ShellQuote(%q) = %s, shell reads it as %q", s, q, out)
		}
	}
}

func TestCodeSpan(t *testing.T) {
	tests := map[string]string{
		"codex":       "`codex`",
		"a|b":         "`a\\|b`",
		"it`s":        "``it`s``",
		"`x`":         "`` `x` ``",
		"a``b":        "```a``b```",
		"/tmp/my dir": "`/tmp/my dir`",
	}
	for in, want := range tests {
		if got := codeSpan(in); got != want {
			t.Errorf("codeSpan(%q) = %q, want %q", in, got, want)
		}
	}
}
