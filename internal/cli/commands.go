package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/hrth-app/hrth/internal/chat"
	"github.com/hrth-app/hrth/internal/render"
	"github.com/hrth-app/hrth/internal/store"
)

// command carries what every command needs.
type command struct {
	ctx   context.Context
	o     *Options
	env   Env
	style render.Style

	// liveWidth tracks the terminal width during an interactive session,
	// where a resize can happen while messages are being rendered.
	liveWidth atomic.Int64
	// outMu orders interactive output: incoming messages, notices and the
	// erasing of a submitted line.
	outMu sync.Mutex
}

func (c *command) openStore() (*store.Store, *Error) {
	s, err := c.openStoreCtx(c.ctx)
	if err != nil {
		return nil, c.storeError(err)
	}
	return s, nil
}

// openStoreCtx opens the database under ctx and returns the raw error, for
// callers that treat a deadline specially.
func (c *command) openStoreCtx(ctx context.Context) (*store.Store, error) {
	dir, err := store.DataDir(c.env.Getenv)
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, dir)
}

// storeError maps storage errors to exit codes and user-facing messages.
func (c *command) storeError(err error) *Error {
	switch {
	case errors.Is(err, store.ErrRoomNotFound):
		return &Error{Code: ExitRoomNotFound, Kind: KindRoomNotFound, Msg: "room not found: " + c.o.Room}
	case errors.Is(err, store.ErrUnavailable):
		return &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: store.ErrUnavailable.Error()}
	default:
		return &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: err.Error()}
	}
}

func outputError(err error) *Error {
	return &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: "write output: " + err.Error()}
}

func checkRoomID(id string) *Error {
	if err := chat.ValidateRoomID(id); err != nil {
		return usageErrorf("%v: %q", err, id)
	}
	return nil
}

func checkName(name string) *Error {
	if err := chat.ValidateName(name); err != nil {
		return usageErrorf("%v", err)
	}
	return nil
}

func (c *command) create() *Error {
	s, e := c.openStore()
	if e != nil {
		return e
	}
	defer s.Close()

	r, err := s.CreateRoom(c.ctx)
	if err != nil {
		return c.storeError(err)
	}
	if c.style.Format == render.JSON {
		err = render.WriteJSON(c.env.Stdout, render.RoomCreated{ID: r.ID, CreatedAt: r.CreatedAt})
	} else {
		// Only the ID, so that ROOM=$(hrth create) works.
		_, err = fmt.Fprintln(c.env.Stdout, r.ID)
	}
	if err != nil {
		return outputError(err)
	}
	return nil
}

func (c *command) rooms() *Error {
	s, e := c.openStore()
	if e != nil {
		return e
	}
	defer s.Close()

	rooms, err := s.ListRooms(c.ctx)
	if err != nil {
		return c.storeError(err)
	}
	if c.style.Format == render.JSON {
		err = render.WriteJSON(c.env.Stdout, render.RoomList{Rooms: rooms})
	} else {
		err = render.WriteRooms(c.env.Stdout, c.style, rooms)
	}
	if err != nil {
		return outputError(err)
	}
	return nil
}

func (c *command) delete() *Error {
	if e := checkRoomID(c.o.Room); e != nil {
		return e
	}
	if !c.o.Yes && !c.env.StdinTTY {
		return usageErrorf("refusing to delete without --yes (stdin is not a terminal)")
	}

	s, e := c.openStore()
	if e != nil {
		return e
	}
	defer s.Close()

	if !c.o.Yes {
		room, err := s.GetRoom(c.ctx, c.o.Room)
		if err != nil {
			return c.storeError(err)
		}
		ok, err := confirm(c.env.Stdin, c.env.Stderr, fmt.Sprintf(
			"Delete room %s and its %d messages permanently? [y/N] ", room.ID, room.MessageCount))
		if err != nil {
			return &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: "read confirmation: " + err.Error()}
		}
		if !ok {
			return &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: "delete cancelled"}
		}
	}

	if err := s.DeleteRoom(c.ctx, c.o.Room); err != nil {
		return c.storeError(err)
	}
	var err error
	switch c.style.Format {
	case render.JSON:
		err = render.WriteJSON(c.env.Stdout, render.RoomDeleted{ID: c.o.Room, Deleted: true})
	case render.Decorated:
		_, err = fmt.Fprintf(c.env.Stdout, "Deleted room %s.\n", c.o.Room)
	}
	if err != nil {
		return outputError(err)
	}
	return nil
}

// confirm asks a yes/no question; anything but y or yes means no.
func confirm(in io.Reader, out io.Writer, prompt string) (bool, error) {
	fmt.Fprint(out, prompt)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	if errors.Is(err, io.EOF) && line == "" {
		fmt.Fprintln(out)
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

func (c *command) send() *Error {
	if e := checkRoomID(c.o.Room); e != nil {
		return e
	}
	if e := checkName(c.o.Name); e != nil {
		return e
	}

	var content string
	if c.o.Stdin {
		var e *Error
		if content, e = readMessage(c.env.Stdin); e != nil {
			return e
		}
	} else {
		content = c.o.Args[0]
	}
	if err := chat.ValidateContent(content); err != nil {
		return usageErrorf("%v", err)
	}

	s, e := c.openStore()
	if e != nil {
		return e
	}
	defer s.Close()

	m, err := s.InsertMessage(c.ctx, c.o.Room, c.o.Name, content)
	if err != nil {
		return c.storeError(err)
	}
	if c.style.Format == render.JSON {
		if err := render.WriteJSON(c.env.Stdout, m); err != nil {
			return outputError(err)
		}
	}
	return nil
}

// readMessage reads a message from stdin. One trailing newline, which echo,
// heredocs and most files end with, is removed; everything else is kept.
// At most one byte past the size limit (plus a line ending) is read, so huge
// input is rejected without being buffered.
func readMessage(r io.Reader) (string, *Error) {
	b, err := io.ReadAll(io.LimitReader(r, chat.MaxContentBytes+3))
	if err != nil {
		return "", &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: "read stdin: " + err.Error()}
	}
	s := string(b)
	if strings.HasSuffix(s, "\r\n") {
		s = s[:len(s)-2]
	} else if strings.HasSuffix(s, "\n") {
		s = s[:len(s)-1]
	}
	return s, nil
}

func (c *command) read() *Error {
	if e := checkRoomID(c.o.Room); e != nil {
		return e
	}
	limit := chat.DefaultLimit
	if c.o.Limit != nil {
		limit = *c.o.Limit
	}
	if err := chat.ValidateLimit(limit); err != nil {
		return usageErrorf("%v", err)
	}

	s, e := c.openStore()
	if e != nil {
		return e
	}
	defer s.Close()

	page := render.MessagePage{}
	var err error
	if c.o.After == nil {
		// Most recent messages. Nothing newer exists, so has_more is false.
		page.Messages, err = s.LatestMessages(c.ctx, c.o.Room, limit)
	} else {
		page.NextCursor = *c.o.After
		page.Messages, page.HasMore, err = s.MessagesAfter(c.ctx, c.o.Room, *c.o.After, limit)
	}
	if err != nil {
		return c.storeError(err)
	}
	if n := len(page.Messages); n > 0 {
		page.NextCursor = page.Messages[n-1].ID
	}

	if err := c.writePage(page); err != nil {
		return outputError(err)
	}
	return nil
}

func (c *command) writePage(page render.MessagePage) error {
	if c.style.Format == render.JSON {
		return render.WriteJSON(c.env.Stdout, page)
	}
	w := bufio.NewWriter(c.env.Stdout)
	for _, m := range page.Messages {
		if err := render.WriteMessage(w, c.style, m); err != nil {
			return err
		}
	}
	return w.Flush()
}
