package render

import "hash/fnv"

// ANSI SGR codes.
const (
	sgrReset = "\x1b[0m"
	sgrBold  = "\x1b[1m"
	sgrDim   = "\x1b[2m"
)

// participantPalette holds standard 16-color foregrounds that stay readable
// on both dark and light backgrounds. Red is left for errors and yellow for
// the amber brand accent.
var participantPalette = []string{
	"\x1b[36m", // cyan
	"\x1b[32m", // green
	"\x1b[35m", // magenta
	"\x1b[94m", // bright blue
	"\x1b[95m", // bright magenta
	"\x1b[96m", // bright cyan
}

// ParticipantColor returns the SGR color for a participant. The same name
// always gets the same color, in every process, with no stored state.
// Different names may share a color; the name is always printed as well.
func ParticipantColor(name string) string {
	h := fnv.New32a()
	h.Write([]byte(name))
	return participantPalette[h.Sum32()%uint32(len(participantPalette))]
}

// paint wraps s in the given SGR codes when color is on.
func paint(color bool, s string, codes ...string) string {
	if !color || len(codes) == 0 {
		return s
	}
	var p string
	for _, c := range codes {
		p += c
	}
	return p + s + sgrReset
}
