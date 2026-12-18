package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	sqlite3 "modernc.org/sqlite/lib"
)

// Room is a stored room.
type Room struct {
	ID           string    `json:"id"`
	CreatedAt    time.Time `json:"created_at"`
	MessageCount int64     `json:"message_count"`
}

const maxRoomIDAttempts = 5

// CreateRoom creates a room with a new random ID.
func (s *Store) CreateRoom(ctx context.Context) (Room, error) {
	created := s.timestamp()
	for attempt := 0; attempt < maxRoomIDAttempts; attempt++ {
		id, err := s.newRoomID()
		if err != nil {
			return Room{}, fmt.Errorf("generate room ID: %w", err)
		}
		_, err = s.db.ExecContext(ctx,
			"INSERT INTO rooms (id, created_at) VALUES (?, ?)", id, formatTime(created))
		if isConstraint(err, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY) {
			continue
		}
		if err != nil {
			return Room{}, wrap(err)
		}
		return Room{ID: id, CreatedAt: created}, nil
	}
	return Room{}, errors.New("could not generate a unique room ID")
}

// ListRooms returns all rooms, oldest first.
func (s *Store) ListRooms(ctx context.Context) ([]Room, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT r.id, r.created_at, COUNT(m.id)
FROM rooms r
LEFT JOIN messages m ON m.room_id = r.id
GROUP BY r.id
ORDER BY r.created_at, r.id`)
	if err != nil {
		return nil, wrap(err)
	}
	defer rows.Close()

	rooms := []Room{}
	for rows.Next() {
		var r Room
		var created string
		if err := rows.Scan(&r.ID, &created, &r.MessageCount); err != nil {
			return nil, err
		}
		if r.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		rooms = append(rooms, r)
	}
	return rooms, wrap(rows.Err())
}

// GetRoom returns one room with its message count.
func (s *Store) GetRoom(ctx context.Context, id string) (Room, error) {
	r := Room{ID: id}
	var created string
	err := s.db.QueryRowContext(ctx, `
SELECT created_at, (SELECT COUNT(*) FROM messages WHERE room_id = rooms.id)
FROM rooms WHERE id = ?`, id).Scan(&created, &r.MessageCount)
	if errors.Is(err, sql.ErrNoRows) {
		return Room{}, ErrRoomNotFound
	}
	if err != nil {
		return Room{}, wrap(err)
	}
	r.CreatedAt, err = parseTime(created)
	return r, err
}

// RoomExists reports whether the room exists.
func (s *Store) RoomExists(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM rooms WHERE id = ?)", id).Scan(&ok)
	return ok, wrap(err)
}

// DeleteRoom deletes a room and, through the foreign key, its messages.
func (s *Store) DeleteRoom(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM rooms WHERE id = ?", id)
	if err != nil {
		return wrap(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrRoomNotFound
	}
	return nil
}

// timestamp returns the current time as stored: UTC, whole seconds.
func (s *Store) timestamp() time.Time {
	return s.now().UTC().Truncate(time.Second)
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("stored timestamp %q: %w", s, err)
	}
	return t.UTC(), nil
}
