package render

import (
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hrth-app/hrth/internal/store"
)

// contentIndent is where message content starts in decorated output: after
// "15:04:05" and two spaces.
const contentIndent = 10

// minWrapWidth is the narrowest content area worth wrapping to.
const minWrapWidth = 20

const tabWidth = 8

// WriteMessage writes one message in the style's text format. It must not be
// used for JSON.
func WriteMessage(w io.Writer, st Style, m store.Message) error {
	var s string
	if st.Format == Plain {
		s = plainMessage(st, m)
	} else {
		s = decoratedMessage(st, m)
	}
	_, err := io.WriteString(w, s)
	return err
}

func localTime(st Style, t time.Time) string {
	loc := st.Loc
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format("15:04:05")
}

// plainMessage renders "[15:04:05] name: text". Continuation lines of a
// multi-line message are indented by two spaces so that each message stays
// one visual block and every line can still be grepped.
func plainMessage(st Style, m store.Message) string {
	lines := strings.Split(Sanitize(m.Content), "\n")
	var b strings.Builder
	b.WriteString("[" + localTime(st, m.CreatedAt) + "] " + Sanitize(m.Sender) + ": " + lines[0] + "\n")
	for _, l := range lines[1:] {
		if l == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString("  " + l + "\n")
	}
	return b.String()
}

// decoratedMessage renders
//
//	15:04:05  name
//	          text, wrapped to the terminal width
//
// followed by a blank line.
func decoratedMessage(st Style, m store.Message) string {
	var b strings.Builder
	b.WriteString(paint(st.Color, localTime(st, m.CreatedAt), sgrDim))
	b.WriteString("  ")
	b.WriteString(paint(st.Color, Sanitize(m.Sender), sgrBold, ParticipantColor(m.Sender)))
	b.WriteString("\n")

	width := 0
	if st.Width > 0 && st.Width-contentIndent >= minWrapWidth {
		width = st.Width - contentIndent
	}
	pad := strings.Repeat(" ", contentIndent)
	for _, line := range strings.Split(Sanitize(m.Content), "\n") {
		for _, part := range wrap(expandTabs(line), width) {
			if part == "" {
				b.WriteString("\n")
				continue
			}
			b.WriteString(pad + part + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

func expandTabs(line string) string {
	if !strings.Contains(line, "\t") {
		return line
	}
	var b strings.Builder
	col := 0
	for _, r := range line {
		if r == '\t' {
			n := tabWidth - col%tabWidth
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// wrap splits line into pieces of at most width runes, breaking after a
// space where possible. Width is counted in runes, so wide characters may
// overflow slightly; that is accepted. width <= 0 disables wrapping.
func wrap(line string, width int) []string {
	if width <= 0 || utf8.RuneCountInString(line) <= width {
		return []string{line}
	}
	var out []string
	runes := []rune(line)
	for len(runes) > width {
		cut := width
		if runes[width] != ' ' {
			// Back up to the last space, unless that would leave a very
			// short line; then break inside the word.
			for i := width; i > width/2; i-- {
				if runes[i-1] == ' ' {
					cut = i
					break
				}
			}
		}
		out = append(out, strings.TrimRight(string(runes[:cut]), " "))
		runes = runes[cut:]
		for len(runes) > 0 && runes[0] == ' ' {
			runes = runes[1:]
		}
	}
	if len(runes) > 0 {
		out = append(out, string(runes))
	}
	return out
}
