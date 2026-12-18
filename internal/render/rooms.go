package render

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/hrth-app/hrth/internal/store"
)

// WriteRooms writes the room list as a table. Nothing is written when there
// are no rooms.
func WriteRooms(w io.Writer, st Style, rooms []store.Room) error {
	if len(rooms) == 0 {
		return nil
	}
	loc := st.Loc
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	// No styling here: tabwriter would count escape codes as column width.
	fmt.Fprintln(tw, "ROOM ID\tCREATED\tMESSAGES")
	for _, r := range rooms {
		created := r.CreatedAt
		if loc != nil {
			created = created.In(loc)
		} else {
			created = created.Local()
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\n", r.ID, created.Format("2006-01-02 15:04"), r.MessageCount)
	}
	return tw.Flush()
}
