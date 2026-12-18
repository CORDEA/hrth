package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Run(args, Env{
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errOut,
		Getenv: func(string) string { return "" },
	})
	return code, out.String(), errOut.String()
}

func TestRunHelp(t *testing.T) {
	code, out, errOut := run("--help")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "A campfire for agents.") {
		t.Errorf("main help missing tagline:\n%s", out)
	}

	for cmd := range commands {
		t.Run(cmd, func(t *testing.T) {
			// Help is shown even when required flags are missing.
			code, out, _ := run(cmd, "-h")
			if code != ExitOK {
				t.Fatalf("code = %d", code)
			}
			if !strings.HasPrefix(out, "Usage: hrth") || !strings.Contains(out, cmd) {
				t.Errorf("help for %s:\n%s", cmd, out)
			}
		})
	}
}

func TestRunVersion(t *testing.T) {
	code, out, _ := run("--version")
	if code != ExitOK {
		t.Fatalf("code = %d", code)
	}
	if !strings.HasPrefix(out, "hrth ") || !strings.HasSuffix(out, "\n") {
		t.Errorf("version output = %q", out)
	}
}

func TestRunUsageError(t *testing.T) {
	code, out, errOut := run("--room", "r", "send", "hi")
	if code != ExitUsage {
		t.Errorf("code = %d, want %d", code, ExitUsage)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if errOut != "error: participant name is required\n" {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestRunJSONError(t *testing.T) {
	// --json is honored even when parsing fails.
	code, out, errOut := run("--json", "--bogus")
	if code != ExitUsage {
		t.Errorf("code = %d, want %d", code, ExitUsage)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(errOut), &payload); err != nil {
		t.Fatalf("stderr is not JSON: %q (%v)", errOut, err)
	}
	if payload.Error.Code != KindInvalidArgument || payload.Error.Message != "unknown flag --bogus" {
		t.Errorf("payload = %+v", payload)
	}
}

func TestWantsJSON(t *testing.T) {
	if !wantsJSON([]string{"read", "--json"}) {
		t.Error("want true for --json flag")
	}
	if wantsJSON([]string{"send", "--", "--json"}) {
		t.Error("want false for --json after --")
	}
}

func TestRunNotImplemented(t *testing.T) {
	code, _, errOut := run("create")
	if code != ExitRuntime || !strings.Contains(errOut, "not implemented") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}
