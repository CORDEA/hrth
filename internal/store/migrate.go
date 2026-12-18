package store

import (
	"context"
	"database/sql"
	"fmt"
)

// migrations[i] upgrades the schema from version i to i+1. The schema version
// is kept in PRAGMA user_version. Append new steps; never edit old ones.
var migrations = []string{
	// 1: initial schema.
	`
CREATE TABLE rooms (
    id TEXT PRIMARY KEY,
    created_at TEXT NOT NULL
);

CREATE TABLE messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    room_id TEXT NOT NULL,
    sender TEXT NOT NULL,
    content TEXT NOT NULL,
    created_at TEXT NOT NULL,

    FOREIGN KEY (room_id)
        REFERENCES rooms(id)
        ON DELETE CASCADE
);

CREATE INDEX idx_messages_room_cursor
    ON messages(room_id, id);
`,
}

// migrate brings the schema up to date. The version is checked again inside
// a write transaction, so when several processes start together exactly one
// applies each step and the others see the result.
func migrate(ctx context.Context, db *sql.DB) error {
	target := len(migrations)

	v, err := userVersion(ctx, db)
	if err != nil {
		return err
	}
	if v == target {
		return nil
	}
	if v > target {
		return ErrTooNew
	}

	tx, err := db.BeginTx(ctx, nil) // BEGIN IMMEDIATE (see dsn)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > target {
		return ErrTooNew
	}
	for ; v < target; v++ {
		if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
			return fmt.Errorf("migrate schema to version %d: %w", v+1, err)
		}
	}
	// PRAGMA does not accept bound parameters; target is a trusted int.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", target)); err != nil {
		return err
	}
	return tx.Commit()
}

func userVersion(ctx context.Context, db *sql.DB) (int, error) {
	var v int
	err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}
