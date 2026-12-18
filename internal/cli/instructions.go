package cli

import (
	"bufio"

	"github.com/hrth-app/hrth/internal/instructions"
	"github.com/hrth-app/hrth/internal/store"
)

// instructions prints participation instructions for an agent. It only reads
// the database: the room is checked so that a mistyped ID fails here rather
// than in the agent's first command.
func (c *command) instructions() *Error {
	if e := checkRoomID(c.o.Room); e != nil {
		return e
	}
	if e := checkName(c.o.Name); e != nil {
		return e
	}

	s, e := c.openStore()
	if e != nil {
		return e
	}
	defer s.Close()
	ok, err := s.RoomExists(c.ctx, c.o.Room)
	if err != nil {
		return c.storeError(err)
	}
	if !ok {
		return c.storeError(store.ErrRoomNotFound)
	}

	p := instructions.Params{Room: c.o.Room, Name: c.o.Name}
	// Agents run in their own shells. When the human relies on a custom
	// data directory, the agent must use it too or it will silently talk
	// to a different database.
	if c.env.Getenv(store.DataDirEnv) != "" {
		dir, err := store.DataDir(c.env.Getenv)
		if err != nil {
			return c.storeError(err)
		}
		p.DataDir = dir
	}

	w := bufio.NewWriter(c.env.Stdout)
	if err := instructions.Write(w, p); err != nil {
		return outputError(err)
	}
	if err := w.Flush(); err != nil {
		return outputError(err)
	}
	return nil
}
