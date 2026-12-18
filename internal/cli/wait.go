package cli

import (
	"context"
	"errors"
	"time"

	"github.com/hrth-app/hrth/internal/chat"
	"github.com/hrth-app/hrth/internal/render"
	"github.com/hrth-app/hrth/internal/store"
)

// wait blocks until messages after the cursor exist or the timeout expires,
// then exits. Unlike watch mode it always ends, so an agent whose shell tool
// must return before it can think again can use it in a loop.
func (c *command) wait() *Error {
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
	timeout := chat.DefaultTimeoutSeconds
	if c.o.Timeout != nil {
		timeout = *c.o.Timeout
	}
	if err := chat.ValidateTimeout(timeout); err != nil {
		return usageErrorf("%v", err)
	}
	after := *c.o.After

	// The timeout covers everything, including opening the database and
	// waiting for locks.
	ctx, cancel := context.WithTimeout(c.ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	page := render.MessagePage{NextCursor: after}
	timedOut := false

	s, err := c.openStoreCtx(ctx)
	if err == nil {
		defer s.Close()
		page.Messages, page.HasMore, err = pollAfter(ctx, s, c.o.Room, after, limit, pollInterval)
	}
	if err != nil {
		switch {
		case errors.Is(err, store.ErrRoomNotFound), c.ctx.Err() != nil:
			return c.storeError(err)
		case ctx.Err() != nil:
			// The deadline passed, possibly in the middle of a query or a
			// lock wait. Either way it is a normal timeout.
			timedOut = true
			page.Messages, page.HasMore = []store.Message{}, false
		default:
			return c.storeError(err)
		}
	}
	if n := len(page.Messages); n > 0 {
		page.NextCursor = page.Messages[n-1].ID
	}
	page.TimedOut = &timedOut

	if err := c.writePage(page); err != nil {
		return outputError(err)
	}
	return nil
}
