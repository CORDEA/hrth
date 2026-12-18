// Package render turns rooms and messages into terminal, plain-text and JSON
// output.
package render

import "time"

// Format is the output format.
type Format int

const (
	Decorated Format = iota // human-readable, for an interactive terminal
	Plain                   // no colors or decoration; for pipes and files
	JSON                    // machine-readable
)

// Color modes accepted by --color.
const (
	ColorAuto   = "auto"
	ColorAlways = "always"
	ColorNever  = "never"
)

// Style says how to render output.
type Style struct {
	Format Format
	Color  bool           // emit ANSI styling; only ever true for Decorated
	Width  int            // terminal width for wrapping; 0 disables wrapping
	Loc    *time.Location // time zone for displayed timestamps
}

// ModeInput is everything that decides the output style.
type ModeInput struct {
	JSON, Plain bool
	Color       string // auto, always or never
	StdoutTTY   bool
	NoColor     bool // NO_COLOR is set to a non-empty value
}

// Resolve picks the output format and whether to color it.
//
// Precedence is JSON > Plain > automatic. Automatic means decorated on a
// terminal and plain otherwise. Color only affects ANSI styling of decorated
// output: JSON and plain output are never colored, whatever --color says.
// In auto mode NO_COLOR disables color; --color always overrides it.
func Resolve(in ModeInput) (Format, bool) {
	switch {
	case in.JSON:
		return JSON, false
	case in.Plain, !in.StdoutTTY:
		return Plain, false
	}
	switch in.Color {
	case ColorAlways:
		return Decorated, true
	case ColorNever:
		return Decorated, false
	default:
		return Decorated, !in.NoColor
	}
}
