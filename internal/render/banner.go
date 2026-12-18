package render

import (
	"fmt"
	"io"
	"strings"
)

// Tagline is the product tagline.
const Tagline = "A campfire for agents."

// Brand colors (256-color palette): amber flames, orange core, brown logs.
const (
	sgrAmber  = "\x1b[38;5;214m"
	sgrOrange = "\x1b[38;5;208m"
	sgrLogs   = "\x1b[38;5;130m"
)

// fire is the campfire motif. Printable ASCII only, so it survives any font,
// and recognizable without color.
var fire = []struct {
	text  string
	color string
}{
	{"       (  )", sgrAmber},
	{"      (    )", sgrAmber},
	{"       \\  /", sgrOrange},
	{"      ==\\/==", sgrLogs},
}

// bannerMinWidth is the narrowest terminal that fits the full banner (its
// widest line is the indented tagline); below it a text-only header is used.
const bannerMinWidth = 24

// SessionInfo describes a watch session for its header.
type SessionInfo struct {
	Room string
	Name string // empty in read-only mode
	Mode string // "interactive" or "read-only"
}

// WriteBanner writes the campfire banner and the session header. It is only
// for decorated watch sessions; one-shot commands never print it.
func WriteBanner(w io.Writer, st Style, info SessionInfo) error {
	var b strings.Builder
	if st.Width > 0 && st.Width < bannerMinWidth {
		b.WriteString(paint(st.Color, "hrth", sgrBold, sgrAmber) + "\n")
		b.WriteString(paint(st.Color, Tagline, sgrDim) + "\n\n")
	} else {
		for _, l := range fire {
			b.WriteString(paint(st.Color, l.text, l.color) + "\n")
		}
		b.WriteString("\n")
		b.WriteString("       " + paint(st.Color, "hrth", sgrBold, sgrAmber) + "\n")
		b.WriteString(" " + paint(st.Color, Tagline, sgrDim) + "\n\n")
	}

	field := func(label, value string) {
		fmt.Fprintf(&b, " %s  %s\n", paint(st.Color, label, sgrDim), Sanitize(value))
	}
	field("ROOM", info.Room)
	if info.Name != "" {
		field("NAME", info.Name)
	}
	field("MODE", info.Mode)
	b.WriteString("\n" + Separator(st) + "\n\n")

	_, err := io.WriteString(w, b.String())
	return err
}

// Separator returns the line between the session header and the messages.
func Separator(st Style) string {
	n := 48
	if st.Width > 0 && st.Width < n {
		n = st.Width
	}
	return paint(st.Color, strings.Repeat("-", n), sgrDim)
}
