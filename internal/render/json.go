package render

import (
	"encoding/json"
	"io"
	"time"

	"github.com/hrth-app/hrth/internal/store"
)

// JSON response shapes. Field names are part of the public interface.

// RoomCreated is the response of "create --json".
type RoomCreated struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
}

// RoomList is the response of "rooms --json".
type RoomList struct {
	Rooms []store.Room `json:"rooms"`
}

// RoomDeleted is the response of "delete --json".
type RoomDeleted struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

// MessagePage is the response of "read --json" and "wait --json".
type MessagePage struct {
	Messages   []store.Message `json:"messages"`
	NextCursor int64           `json:"next_cursor"`
	HasMore    bool            `json:"has_more"`
	TimedOut   *bool           `json:"timed_out,omitempty"` // wait only
}

// WriteJSON writes v as one line of JSON. encoding/json escapes control
// characters, so the output is safe whatever the content.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
