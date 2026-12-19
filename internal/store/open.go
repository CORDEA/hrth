// Package store persists rooms and messages in a local SQLite database that
// many short-lived hrth processes share.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/CORDEA/hrth/internal/chat"
)

// DBFileName is the database file inside the data directory.
const DBFileName = "chat.db"

const busyTimeout = 5 * time.Second

// Errors returned by Store methods.
var (
	ErrRoomNotFound = errors.New("room not found")
	ErrUnavailable  = errors.New("database is temporarily unavailable")
	ErrTooNew       = errors.New("database was created by a newer version of hrth")
)

// Store is an open database.
type Store struct {
	db *sql.DB

	// Replaceable in tests.
	now       func() time.Time
	newRoomID func() (string, error)
}

// Open opens the database in dir, creating the directory, the database and
// its schema when needed. It is safe for many processes to call Open on the
// same directory at the same time.
func Open(ctx context.Context, dir string) (*Store, error) {
	path, err := prepareFiles(dir)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	// One connection: the CLI does one thing at a time, and it keeps
	// per-connection pragmas trivially consistent.
	db.SetMaxOpenConns(1)

	s := &Store{db: db, now: time.Now, newRoomID: chat.NewRoomID}
	if err := s.init(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// prepareFiles creates the data directory and an empty database file with
// owner-only permissions. SQLite gives its -wal and -shm files the same
// permissions as the database file.
func prepareFiles(dir string) (string, error) {
	_, statErr := os.Stat(dir)
	created := errors.Is(statErr, fs.ErrNotExist)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create data directory: %w", err)
	}
	// Tighten only a directory we created: HRTH_DATA_DIR may point at a
	// directory the user manages themselves.
	if created && runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", fmt.Errorf("set data directory permissions: %w", err)
		}
	}

	path := filepath.Join(dir, DBFileName)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return "", fmt.Errorf("open database: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("open database: %w", err)
	}
	return path, nil
}

// dsn builds a file: URI so that any path, including one containing '?',
// '#' or '%', reaches SQLite intact.
func dsn(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // Windows drive paths: file:///C:/...
	}
	u := url.URL{Scheme: "file", Path: p}
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	u.RawQuery = q.Encode()
	return u.String()
}

// init enables WAL mode and brings the schema up to date. When many
// processes open a fresh database together, SQLite can report SQLITE_BUSY
// during this setup without waiting on the busy handler: changing the journal
// mode never waits, and on Windows the first reads of a database that another
// process is switching to WAL can fail the same way. Every step is safe to
// repeat (a failed migration rolls back), so the whole sequence is retried
// until busyTimeout has passed.
func (s *Store) init(ctx context.Context) error {
	deadline := time.Now().Add(busyTimeout)
	for {
		err := s.enableWAL(ctx)
		if err == nil {
			err = migrate(ctx, s.db)
		}
		if err == nil {
			return nil
		}
		if !isBusy(err) || time.Now().After(deadline) {
			return wrap(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// enableWAL switches the database to WAL mode. The setting is stored in the
// database, so only the first process does real work.
func (s *Store) enableWAL(ctx context.Context) error {
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return err
	}
	if !strings.EqualFold(mode, "wal") {
		return fmt.Errorf("database does not support WAL mode (journal mode is %q); use a local filesystem", mode)
	}
	return nil
}

func isBusy(err error) bool {
	var e *sqlite.Error
	if errors.As(err, &e) {
		switch e.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return true
		}
	}
	return false
}

func isConstraint(err error, code int) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code() == code
}

// wrap turns lock contention into ErrUnavailable so callers can report it
// without knowing about SQLite.
func wrap(err error) error {
	if err != nil && isBusy(err) {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return err
}
