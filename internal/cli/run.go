// Package cli implements the hrth command line.
package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/hrth-app/hrth/internal/render"
)

// Env holds the process environment so commands can be tested without a
// real process or terminal.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string

	StdinTTY  bool
	StdoutTTY bool
	Width     func() int     // stdout terminal width; 0 when unknown
	Loc       *time.Location // display time zone; nil means local time

	// MakeRaw puts the terminal into raw mode for interactive input and
	// returns a function that restores it. Nil leaves the mode unchanged.
	MakeRaw func() (restore func(), err error)
}

// Run executes the command line args (without the program name) and returns
// the process exit code. Cancelling ctx (Ctrl+C) stops the command with
// exit code 130.
func Run(ctx context.Context, args []string, env Env) int {
	opts, err := Parse(args)
	if err == nil {
		err = dispatch(ctx, opts, env)
	}
	if err != nil {
		jsonOut := wantsJSON(args)
		if ctx.Err() != nil {
			err = &Error{Code: ExitInterrupted, Kind: KindInterrupted, Msg: "interrupted"}
		}
		// Ctrl+C is the normal way to leave a watch session and the shell
		// already shows it, so text mode prints nothing.
		if err.Kind == KindInterrupted && !jsonOut {
			return err.Code
		}
		writeError(env.Stderr, err, jsonOut)
		return err.Code
	}
	return ExitOK
}

func dispatch(ctx context.Context, o *Options, env Env) *Error {
	if o.Help {
		fmt.Fprint(env.Stdout, helpText(o.Command))
		return nil
	}
	if o.Version {
		fmt.Fprintf(env.Stdout, "hrth %s\n", Version())
		return nil
	}
	if err := Validate(o); err != nil {
		return err
	}

	c := &command{ctx: ctx, o: o, env: env, style: style(o, env)}
	switch o.Command {
	case cmdCreate:
		return c.create()
	case cmdRooms:
		return c.rooms()
	case cmdDelete:
		return c.delete()
	case cmdSend:
		return c.send()
	case cmdRead:
		return c.read()
	case cmdWait:
		return c.wait()
	case cmdInstructions:
		return c.instructions()
	case "":
		return c.watch()
	default:
		// Parse accepts only known commands.
		panic("unhandled command " + o.Command)
	}
}

func style(o *Options, env Env) render.Style {
	format, color := render.Resolve(render.ModeInput{
		JSON:      o.JSON,
		Plain:     o.Plain,
		Color:     o.Color,
		StdoutTTY: env.StdoutTTY,
		NoColor:   env.Getenv("NO_COLOR") != "",
	})
	st := render.Style{Format: format, Color: color, Loc: env.Loc}
	if format == render.Decorated && env.Width != nil {
		st.Width = env.Width()
	}
	return st
}

// wantsJSON reports whether --json appears among the flags. It looks at the
// raw args so errors from Parse itself are also reported as JSON.
func wantsJSON(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" {
			return true
		}
	}
	return false
}
