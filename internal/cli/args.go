package cli

import (
	"strconv"
	"strings"
)

// Command names.
const (
	cmdCreate       = "create"
	cmdRooms        = "rooms"
	cmdDelete       = "delete"
	cmdSend         = "send"
	cmdRead         = "read"
	cmdWait         = "wait"
	cmdInstructions = "instructions"
)

// Color modes.
const (
	colorAuto   = "auto"
	colorAlways = "always"
	colorNever  = "never"
)

// Options is the parsed command line. Global flags may appear before or
// after the command name.
type Options struct {
	Command string   // empty when no command was given (watch mode, --help, --version)
	Args    []string // positional arguments after the command

	// Global flags.
	Room     string
	Name     string
	Watch    bool
	ReadOnly bool
	Plain    bool
	Color    string
	JSON     bool
	Help     bool
	Version  bool

	// Command flags; nil pointers mean "not given".
	After   *int64
	Limit   *int
	Timeout *int // seconds
	Stdin   bool
	Yes     bool
}

type flagKind int

const (
	boolFlag flagKind = iota
	valueFlag
)

type flagSpec struct {
	kind flagKind
	// commands lists the commands that accept this flag; nil means global.
	commands []string
	set      func(o *Options, v string) *Error
}

var flags = map[string]flagSpec{
	"room":      {kind: valueFlag, set: func(o *Options, v string) *Error { o.Room = v; return nil }},
	"name":      {kind: valueFlag, set: func(o *Options, v string) *Error { o.Name = v; return nil }},
	"watch":     {kind: boolFlag, set: func(o *Options, _ string) *Error { o.Watch = true; return nil }},
	"read-only": {kind: boolFlag, set: func(o *Options, _ string) *Error { o.ReadOnly = true; return nil }},
	"plain":     {kind: boolFlag, set: func(o *Options, _ string) *Error { o.Plain = true; return nil }},
	"json":      {kind: boolFlag, set: func(o *Options, _ string) *Error { o.JSON = true; return nil }},
	"help":      {kind: boolFlag, set: func(o *Options, _ string) *Error { o.Help = true; return nil }},
	"version":   {kind: boolFlag, set: func(o *Options, _ string) *Error { o.Version = true; return nil }},
	"color": {kind: valueFlag, set: func(o *Options, v string) *Error {
		switch v {
		case colorAuto, colorAlways, colorNever:
			o.Color = v
			return nil
		}
		return usageErrorf("invalid --color value %q (want auto, always or never)", v)
	}},
	"after": {kind: valueFlag, commands: []string{cmdRead, cmdWait}, set: func(o *Options, v string) *Error {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return usageErrorf("invalid --after value %q (want a non-negative integer)", v)
		}
		o.After = &n
		return nil
	}},
	"limit": {kind: valueFlag, commands: []string{cmdRead, cmdWait}, set: func(o *Options, v string) *Error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return usageErrorf("invalid --limit value %q (want an integer)", v)
		}
		o.Limit = &n
		return nil
	}},
	"timeout": {kind: valueFlag, commands: []string{cmdWait}, set: func(o *Options, v string) *Error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return usageErrorf("invalid --timeout value %q (want whole seconds)", v)
		}
		o.Timeout = &n
		return nil
	}},
	"stdin": {kind: boolFlag, commands: []string{cmdSend}, set: func(o *Options, _ string) *Error { o.Stdin = true; return nil }},
	"yes":   {kind: boolFlag, commands: []string{cmdDelete}, set: func(o *Options, _ string) *Error { o.Yes = true; return nil }},
}

var shortFlags = map[string]string{
	"h": "help",
	"y": "yes",
}

var commands = map[string]bool{
	cmdCreate: true, cmdRooms: true, cmdDelete: true, cmdSend: true,
	cmdRead: true, cmdWait: true, cmdInstructions: true,
}

// usedFlag records a command flag so it can be checked against the command
// once the command name is known (it may come after the flag).
type usedFlag struct {
	name string
	spec flagSpec
}

// Parse parses args (without the program name). It checks the shape of the
// command line only: flags, values and command names. Semantic checks
// (required flags, conflicts) are done by Validate.
func Parse(args []string) (*Options, *Error) {
	o := &Options{Color: colorAuto}
	var used []usedFlag
	positionalOnly := false

	for i := 0; i < len(args); i++ {
		a := args[i]
		if positionalOnly || a == "-" || !strings.HasPrefix(a, "-") {
			if o.Command == "" {
				if !commands[a] {
					return o, usageErrorf("unknown command %q (run 'hrth --help')", a)
				}
				o.Command = a
				continue
			}
			o.Args = append(o.Args, a)
			continue
		}
		if a == "--" {
			positionalOnly = true
			continue
		}

		var name, value string
		hasValue := false
		switch {
		case strings.HasPrefix(a, "--"):
			name = a[2:]
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				name, value, hasValue = name[:eq], name[eq+1:], true
			}
		default:
			long, ok := shortFlags[a[1:]]
			if !ok {
				return o, usageErrorf("unknown flag %s", a)
			}
			name = long
		}

		spec, ok := flags[name]
		if !ok {
			return o, usageErrorf("unknown flag --%s", name)
		}
		switch spec.kind {
		case boolFlag:
			if hasValue {
				return o, usageErrorf("flag --%s does not take a value", name)
			}
		case valueFlag:
			if !hasValue {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
					return o, usageErrorf("flag --%s requires a value", name)
				}
				i++
				value = args[i]
			}
		}
		if err := spec.set(o, value); err != nil {
			return o, err
		}
		if spec.commands != nil {
			used = append(used, usedFlag{name, spec})
		}
	}

	for _, u := range used {
		if !contains(u.spec.commands, o.Command) {
			if o.Command == "" {
				return o, usageErrorf("flag --%s requires a command", u.name)
			}
			return o, usageErrorf("flag --%s is not valid for '%s'", u.name, o.Command)
		}
	}
	return o, nil
}

// Validate checks required flags, positional argument counts and flag
// combinations. Value ranges (limits, name rules) are checked by the commands.
func Validate(o *Options) *Error {
	if o.Command == "" {
		if !o.Watch {
			return usageErrorf("no command given (run 'hrth --help')")
		}
		if o.Room == "" {
			return usageErrorf("--watch requires --room")
		}
		if o.JSON && !o.ReadOnly {
			return usageErrorf("JSON watch mode requires --read-only")
		}
		if !o.ReadOnly && o.Name == "" {
			return usageErrorf("participant name is required (use --name, or --read-only to observe)")
		}
		return nil
	}

	if o.Watch {
		return usageErrorf("--watch cannot be combined with '%s'", o.Command)
	}
	if o.ReadOnly {
		return usageErrorf("--read-only is only valid with --watch")
	}

	maxArgs := 0
	if o.Command == cmdSend {
		maxArgs = 1
	}
	if len(o.Args) > maxArgs {
		return usageErrorf("unexpected argument %q for '%s'", o.Args[maxArgs], o.Command)
	}

	switch o.Command {
	case cmdDelete, cmdSend, cmdRead, cmdWait, cmdInstructions:
		if o.Room == "" {
			return usageErrorf("'%s' requires --room", o.Command)
		}
	}
	switch o.Command {
	case cmdSend, cmdInstructions:
		if o.Name == "" {
			return usageErrorf("participant name is required")
		}
	}

	switch o.Command {
	case cmdSend:
		if o.Stdin && len(o.Args) > 0 {
			return usageErrorf("use either a message argument or --stdin, not both")
		}
		if !o.Stdin && len(o.Args) == 0 {
			return usageErrorf("message is required (pass it as an argument or use --stdin)")
		}
	case cmdWait:
		if o.After == nil {
			return usageErrorf("'wait' requires --after")
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
