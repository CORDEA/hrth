package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

// Process exit codes.
const (
	ExitOK           = 0
	ExitRuntime      = 1
	ExitUsage        = 2
	ExitRoomNotFound = 3
	ExitInterrupted  = 130
)

// Error kinds, used as the machine-readable code in JSON error output.
const (
	KindRuntime         = "runtime_error"
	KindInvalidArgument = "invalid_argument"
	KindRoomNotFound    = "room_not_found"
	KindInterrupted     = "interrupted"
	KindNotImplemented  = "not_implemented"
)

// Error is a failure that maps to a process exit code.
type Error struct {
	Code int
	Kind string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func usageErrorf(format string, a ...any) *Error {
	return &Error{Code: ExitUsage, Kind: KindInvalidArgument, Msg: fmt.Sprintf(format, a...)}
}

// writeError prints e to w as "error: ..." or, in JSON mode, as a JSON object.
func writeError(w io.Writer, e *Error, asJSON bool) {
	if !asJSON {
		fmt.Fprintf(w, "error: %s\n", e.Msg)
		return
	}
	payload := struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{}
	payload.Error.Code = e.Kind
	payload.Error.Message = e.Msg
	b, _ := json.Marshal(payload)
	fmt.Fprintf(w, "%s\n", b)
}
