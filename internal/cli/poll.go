package cli

import (
	"context"
	"time"

	"github.com/hrth-app/hrth/internal/store"
)

// pollInterval is how often the database is checked for new messages. There
// is no server to push notifications, so polling is how processes hear each
// other.
const pollInterval = 500 * time.Millisecond

// pollAfter waits until the room has messages after cursor and returns the
// first page of them. It stops early with ctx's error when ctx ends, and with
// store.ErrRoomNotFound when the room is deleted while waiting.
//
// No read transaction is held between checks, so polling never blocks
// writers.
func pollAfter(ctx context.Context, s *store.Store, room string, after int64, limit int, interval time.Duration) ([]store.Message, bool, error) {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		msgs, more, err := s.MessagesAfter(ctx, room, after, limit)
		if err != nil {
			return nil, false, err
		}
		if len(msgs) > 0 {
			return msgs, more, nil
		}
		timer.Reset(interval)
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-timer.C:
		}
	}
}
