package cli

import (
	"reflect"
	"strings"
	"testing"
)

func i64(n int64) *int64 { return &n }
func intp(n int) *int    { return &n }

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want Options
	}{
		{
			name: "no args",
			args: nil,
			want: Options{Color: colorAuto},
		},
		{
			name: "global flags before command",
			args: []string{"--room", "8f2a9c31d4e7", "--name", "codex", "send", "hello"},
			want: Options{Command: cmdSend, Args: []string{"hello"}, Room: "8f2a9c31d4e7", Name: "codex", Color: colorAuto},
		},
		{
			name: "global flags after command",
			args: []string{"send", "hello", "--room", "8f2a9c31d4e7", "--name", "codex"},
			want: Options{Command: cmdSend, Args: []string{"hello"}, Room: "8f2a9c31d4e7", Name: "codex", Color: colorAuto},
		},
		{
			name: "equals form",
			args: []string{"--room=8f2a9c31d4e7", "read", "--after=42", "--limit=10", "--color=never"},
			want: Options{Command: cmdRead, Room: "8f2a9c31d4e7", After: i64(42), Limit: intp(10), Color: colorNever},
		},
		{
			name: "empty value with equals",
			args: []string{"--name=", "send", "x"},
			want: Options{Command: cmdSend, Args: []string{"x"}, Color: colorAuto},
		},
		{
			name: "double dash allows leading dash message",
			args: []string{"--room", "r", "--name", "n", "send", "--", "-1 is wrong"},
			want: Options{Command: cmdSend, Args: []string{"-1 is wrong"}, Room: "r", Name: "n", Color: colorAuto},
		},
		{
			name: "double dash keeps flags as text",
			args: []string{"send", "--", "--json"},
			want: Options{Command: cmdSend, Args: []string{"--json"}, Color: colorAuto},
		},
		{
			name: "single dash is positional",
			args: []string{"send", "-"},
			want: Options{Command: cmdSend, Args: []string{"-"}, Color: colorAuto},
		},
		{
			name: "watch read-only",
			args: []string{"--room", "r", "--watch", "--read-only", "--plain"},
			want: Options{Room: "r", Watch: true, ReadOnly: true, Plain: true, Color: colorAuto},
		},
		{
			name: "wait flags",
			args: []string{"wait", "--after", "0", "--timeout", "60", "--json"},
			want: Options{Command: cmdWait, After: i64(0), Timeout: intp(60), JSON: true, Color: colorAuto},
		},
		{
			name: "short flags",
			args: []string{"delete", "-y", "-h"},
			want: Options{Command: cmdDelete, Yes: true, Help: true, Color: colorAuto},
		},
		{
			name: "command flag before command name",
			args: []string{"--stdin", "send"},
			want: Options{Command: cmdSend, Stdin: true, Color: colorAuto},
		},
		{
			name: "last value wins",
			args: []string{"--name", "a", "--name", "b", "rooms"},
			want: Options{Command: cmdRooms, Name: "b", Color: colorAuto},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.args)
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tt.args, err)
			}
			if !reflect.DeepEqual(*got, tt.want) {
				t.Errorf("Parse(%q)\n got  %+v\n want %+v", tt.args, *got, tt.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantMsg string
	}{
		{"unknown command", []string{"chat"}, `unknown command "chat"`},
		{"unknown long flag", []string{"--verbose"}, "unknown flag --verbose"},
		{"unknown short flag", []string{"-x"}, "unknown flag -x"},
		{"missing value at end", []string{"read", "--room"}, "flag --room requires a value"},
		{"flag as value", []string{"--room", "--json", "read"}, "flag --room requires a value"},
		{"bool with value", []string{"--json=true", "rooms"}, "flag --json does not take a value"},
		{"bad color", []string{"--color", "red"}, `invalid --color value "red"`},
		{"negative after", []string{"read", "--after", "-1"}, `invalid --after value "-1"`},
		{"non-numeric after", []string{"read", "--after", "abc"}, `invalid --after value "abc"`},
		{"non-numeric limit", []string{"read", "--limit", "x"}, `invalid --limit value "x"`},
		{"non-numeric timeout", []string{"wait", "--timeout", "1.5"}, `invalid --timeout value "1.5"`},
		{"command flag on wrong command", []string{"send", "--after", "1"}, "flag --after is not valid for 'send'"},
		{"timeout on read", []string{"read", "--timeout", "1"}, "flag --timeout is not valid for 'read'"},
		{"yes without command", []string{"--yes"}, "flag --yes requires a command"},
		{"stdin on watch", []string{"--watch", "--stdin"}, "flag --stdin requires a command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.args)
			if err == nil {
				t.Fatalf("Parse(%q) succeeded, want error containing %q", tt.args, tt.wantMsg)
			}
			if err.Code != ExitUsage {
				t.Errorf("code = %d, want %d", err.Code, ExitUsage)
			}
			if !strings.Contains(err.Msg, tt.wantMsg) {
				t.Errorf("message = %q, want it to contain %q", err.Msg, tt.wantMsg)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantMsg string // empty means valid
	}{
		{"create", []string{"create"}, ""},
		{"rooms", []string{"rooms"}, ""},
		{"no command", nil, "no command given"},
		{"delete", []string{"delete", "--room", "r"}, ""},
		{"delete without room", []string{"delete"}, "'delete' requires --room"},
		{"send arg", []string{"--room", "r", "--name", "n", "send", "hi"}, ""},
		{"send stdin", []string{"--room", "r", "--name", "n", "send", "--stdin"}, ""},
		{"send without name", []string{"--room", "r", "send", "hi"}, "participant name is required"},
		{"send without message", []string{"--room", "r", "--name", "n", "send"}, "message is required"},
		{"send both", []string{"--room", "r", "--name", "n", "send", "hi", "--stdin"}, "not both"},
		{"send two args", []string{"--room", "r", "--name", "n", "send", "a", "b"}, `unexpected argument "b"`},
		{"read", []string{"--room", "r", "read"}, ""},
		{"read with arg", []string{"--room", "r", "read", "x"}, `unexpected argument "x"`},
		{"wait", []string{"--room", "r", "wait", "--after", "3"}, ""},
		{"wait without after", []string{"--room", "r", "wait"}, "'wait' requires --after"},
		{"instructions", []string{"instructions", "--room", "r", "--name", "n"}, ""},
		{"instructions without name", []string{"instructions", "--room", "r"}, "participant name is required"},
		{"watch interactive", []string{"--room", "r", "--name", "n", "--watch"}, ""},
		{"watch read-only", []string{"--room", "r", "--watch", "--read-only"}, ""},
		{"watch read-only json", []string{"--room", "r", "--watch", "--read-only", "--json"}, ""},
		{"watch without room", []string{"--watch", "--read-only"}, "--watch requires --room"},
		{"watch without name", []string{"--room", "r", "--watch"}, "participant name is required"},
		{"watch json interactive", []string{"--room", "r", "--name", "n", "--watch", "--json"}, "JSON watch mode requires --read-only"},
		{"watch with command", []string{"--room", "r", "--watch", "read"}, "--watch cannot be combined with 'read'"},
		{"read-only without watch", []string{"--room", "r", "--read-only", "read"}, "--read-only is only valid with --watch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, perr := Parse(tt.args)
			if perr != nil {
				t.Fatalf("Parse(%q) error: %v", tt.args, perr)
			}
			err := Validate(o)
			if tt.wantMsg == "" {
				if err != nil {
					t.Fatalf("Validate(%q) = %v, want nil", tt.args, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate(%q) = nil, want error containing %q", tt.args, tt.wantMsg)
			}
			if err.Code != ExitUsage {
				t.Errorf("code = %d, want %d", err.Code, ExitUsage)
			}
			if !strings.Contains(err.Msg, tt.wantMsg) {
				t.Errorf("message = %q, want it to contain %q", err.Msg, tt.wantMsg)
			}
		})
	}
}
