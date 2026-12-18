package cli

import (
	"bufio"
	"errors"
	"time"

	"github.com/hrth-app/hrth/internal/render"
	"github.com/hrth-app/hrth/internal/store"
)

// watchHistory is how many recent messages a watch session shows on entry.
const watchHistory = 20

// watchPageSize bounds each poll. Larger backlogs are drained page by page
// without waiting between pages.
const watchPageSize = 100

// watch streams a room's messages until interrupted or the room is deleted.
func (c *command) watch() *Error {
	if !c.o.ReadOnly {
		return notImplemented("interactive watch")
	}
	if e := checkRoomID(c.o.Room); e != nil {
		return e
	}

	s, e := c.openStore()
	if e != nil {
		return e
	}
	defer s.Close()

	// Validate the room before printing anything.
	history, err := s.LatestMessages(c.ctx, c.o.Room, watchHistory)
	if err != nil {
		return c.storeError(err)
	}

	w := bufio.NewWriter(c.env.Stdout)
	if c.style.Format == render.Decorated {
		if err := render.WriteBanner(w, c.style, render.SessionInfo{Room: c.o.Room, Mode: "read-only"}); err != nil {
			return outputError(err)
		}
	}

	// The cursor starts at the newest message shown. Anything written after
	// the history query has a larger ID and is picked up by the first poll,
	// so nothing written during start-up is lost or shown twice.
	var cursor int64
	if err := c.emit(w, history, &cursor); err != nil {
		return outputError(err)
	}

	for {
		msgs, more, err := s.MessagesAfter(c.ctx, c.o.Room, cursor, watchPageSize)
		switch {
		case errors.Is(err, store.ErrRoomNotFound):
			return &Error{Code: ExitRoomNotFound, Kind: KindRoomNotFound, Msg: "room deleted: " + c.o.Room}
		case errors.Is(err, store.ErrUnavailable):
			// Another process holds the lock for longer than the busy
			// timeout. Try again on the next tick rather than give up.
		case err != nil:
			return c.storeError(err)
		}
		if err := c.emit(w, msgs, &cursor); err != nil {
			return outputError(err)
		}
		if more {
			continue
		}
		if !sleep(c, pollInterval) {
			return c.storeError(c.ctx.Err())
		}
	}
}

// emit writes messages and flushes them at once, so a pipe reader sees each
// batch as it arrives, and advances the cursor.
func (c *command) emit(w *bufio.Writer, msgs []store.Message, cursor *int64) error {
	for _, m := range msgs {
		var err error
		if c.style.Format == render.JSON {
			err = render.WriteJSON(w, m) // NDJSON: one object per line
		} else {
			err = render.WriteMessage(w, c.style, m)
		}
		if err != nil {
			return err
		}
		*cursor = m.ID
	}
	return w.Flush()
}

// sleep waits for d and reports false if the command was cancelled first.
func sleep(c *command, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-c.ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
