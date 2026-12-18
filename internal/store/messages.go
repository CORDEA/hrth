package store

import (
	"context"
	"slices"
	"time"
)

// Message is a stored message. IDs increase monotonically across all rooms
// and serve as read cursors; they are not consecutive within a room.
type Message struct {
	ID        int64     `json:"id"`
	RoomID    string    `json:"room_id"`
	Sender    string    `json:"sender"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// InsertMessage stores a message. The caller validates sender and content.
func (s *Store) InsertMessage(ctx context.Context, roomID, sender, content string) (Message, error) {
	m := Message{RoomID: roomID, Sender: sender, Content: content, CreatedAt: s.timestamp()}

	tx, err := s.db.BeginTx(ctx, nil) // BEGIN IMMEDIATE (see dsn)
	if err != nil {
		return Message{}, wrap(err)
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM rooms WHERE id = ?)", roomID).Scan(&exists); err != nil {
		return Message{}, wrap(err)
	}
	if !exists {
		return Message{}, ErrRoomNotFound
	}
	res, err := tx.ExecContext(ctx,
		"INSERT INTO messages (room_id, sender, content, created_at) VALUES (?, ?, ?, ?)",
		roomID, sender, content, formatTime(m.CreatedAt))
	if err != nil {
		return Message{}, wrap(err)
	}
	if m.ID, err = res.LastInsertId(); err != nil {
		return Message{}, err
	}
	if err := tx.Commit(); err != nil {
		return Message{}, wrap(err)
	}
	return m, nil
}

// MessagesAfter returns up to limit messages with an ID greater than after,
// oldest first, and whether more such messages exist.
//
// Writers are serialized and a message ID is assigned and committed within
// one write transaction, so a reader never sees ID n+1 before ID n. Polling
// with "ID > last seen" therefore never skips a message.
func (s *Store) MessagesAfter(ctx context.Context, roomID string, after int64, limit int) ([]Message, bool, error) {
	msgs, err := s.queryMessages(ctx, `
SELECT id, room_id, sender, content, created_at
FROM messages
WHERE room_id = ? AND id > ?
ORDER BY id ASC
LIMIT ?`, roomID, after, limit+1)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(msgs) > limit
	if hasMore {
		msgs = msgs[:limit]
	}
	if len(msgs) == 0 {
		if err := s.requireRoom(ctx, roomID); err != nil {
			return nil, false, err
		}
	}
	return msgs, hasMore, nil
}

// LatestMessages returns the most recent n messages, oldest first.
func (s *Store) LatestMessages(ctx context.Context, roomID string, n int) ([]Message, error) {
	msgs, err := s.queryMessages(ctx, `
SELECT id, room_id, sender, content, created_at
FROM messages
WHERE room_id = ?
ORDER BY id DESC
LIMIT ?`, roomID, n)
	if err != nil {
		return nil, err
	}
	if len(msgs) == 0 {
		if err := s.requireRoom(ctx, roomID); err != nil {
			return nil, err
		}
	}
	slices.Reverse(msgs)
	return msgs, nil
}

func (s *Store) queryMessages(ctx context.Context, query string, args ...any) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, wrap(err)
	}
	defer rows.Close()

	msgs := []Message{}
	for rows.Next() {
		var m Message
		var created string
		if err := rows.Scan(&m.ID, &m.RoomID, &m.Sender, &m.Content, &created); err != nil {
			return nil, err
		}
		if m.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	return msgs, wrap(rows.Err())
}

// requireRoom returns ErrRoomNotFound when the room does not exist. Messages
// cannot outlive their room, so it is only needed when a query found none.
func (s *Store) requireRoom(ctx context.Context, roomID string) error {
	ok, err := s.RoomExists(ctx, roomID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrRoomNotFound
	}
	return nil
}
