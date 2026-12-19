// Package instructions generates the Markdown that tells a coding agent how
// to take part in a room.
package instructions

import (
	_ "embed"
	"io"
	"strings"
	"text/template"
)

//go:embed template.md
var source string

// The output is LF-only on every platform, even when the source file was
// checked out with CRLF line endings.
var tmpl = template.Must(template.New("instructions").Parse(strings.ReplaceAll(source, "\r\n", "\n")))

// Params fills the template. Room and Name must already be validated.
type Params struct {
	Room    string
	Name    string
	DataDir string // set only when HRTH_DATA_DIR is set
}

// Write renders the instructions. The output is plain Markdown with no ANSI
// styling.
func Write(w io.Writer, p Params) error {
	cmd := "hrth"
	if p.DataDir != "" {
		cmd = "HRTH_DATA_DIR=" + ShellQuote(p.DataDir) + " hrth"
	}
	return tmpl.Execute(w, struct {
		Params
		Cmd, NameQ, NameMD, DataDirMD string
	}{p, cmd, ShellQuote(p.Name), codeSpan(p.Name), codeSpan(p.DataDir)})
}

// codeSpan renders s as an inline Markdown code span that is also safe in a
// table cell: the fence is longer than any backtick run in s, and pipes are
// escaped.
func codeSpan(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	s = strings.ReplaceAll(s, "|", `\|`)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}

// ShellQuote quotes s for POSIX shells. Plain words are left alone so the
// common case stays readable.
func ShellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@%+=,", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
