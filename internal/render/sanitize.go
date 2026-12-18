package render

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Sanitize makes untrusted text safe to write to a terminal. Line feeds and
// tabs are kept; CRLF becomes LF. Every other control character, including
// ESC (and so every ANSI, title and clipboard escape sequence), a lone CR,
// DEL and the C1 range, is replaced with a visible placeholder, as are
// bidirectional controls and line/paragraph separators, which can make text
// render differently from what it contains. Invalid UTF-8 becomes U+FFFD.
//
// Stored content is never changed; only what is shown.
func Sanitize(s string) string {
	if isSafe(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteRune(utf8.RuneError)
		case r == '\r' && i+1 < len(s) && s[i+1] == '\n':
			// Dropped; the following \n is kept.
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20:
			b.WriteByte('^')
			b.WriteByte(byte(r) + 0x40) // ESC -> ^[, BEL -> ^G
		case r == 0x7f:
			b.WriteString("^?")
		case isUnsafeUnicode(r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func isSafe(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return isSafeUnicode(s[i:])
		}
		if (c < 0x20 && c != '\n' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

func isSafeUnicode(s string) bool {
	for i, r := range s {
		if r == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(s[i:]); size == 1 {
				return false
			}
		}
		if r < 0x80 {
			if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f {
				return false
			}
			continue
		}
		if isUnsafeUnicode(r) {
			return false
		}
	}
	return true
}

// isUnsafeUnicode reports non-ASCII runes that must not reach the terminal
// raw: C1 controls (U+0080-U+009F, which include 8-bit CSI and OSC), bidi
// embeddings, overrides, isolates and marks, and line/paragraph separators.
func isUnsafeUnicode(r rune) bool {
	switch {
	case r >= 0x80 && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0x200e, r == 0x200f, r == 0x061c:
		return true
	case r == 0x2028, r == 0x2029:
		return true
	}
	return false
}
