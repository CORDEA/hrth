// Package cli implements the hrth command line.
package cli

import (
	"fmt"
	"io"
)

// Env holds the process environment so commands can be tested without a
// real process.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
}

// Run executes the command line args (without the program name) and returns
// the process exit code.
func Run(args []string, env Env) int {
	opts, err := Parse(args)
	if err == nil {
		err = dispatch(opts, env)
	}
	if err != nil {
		writeError(env.Stderr, err, wantsJSON(args))
		return err.Code
	}
	return ExitOK
}

func dispatch(o *Options, env Env) *Error {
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
	if o.Command == "" {
		return notImplemented("watch")
	}
	return notImplemented(o.Command)
}

func notImplemented(what string) *Error {
	return &Error{Code: ExitRuntime, Kind: KindNotImplemented, Msg: what + " is not implemented yet"}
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
