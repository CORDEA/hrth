package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func mustRoom(t *testing.T, s *Store) Room {
	t.Helper()
	r, err := s.CreateRoom(context.Background())
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	return r
}

func mustSend(t *testing.T, s *Store, room, sender, content string) Message {
	t.Helper()
	m, err := s.InsertMessage(context.Background(), room, sender, content)
	if err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	return m
}

func TestOpenCreatesFilesAndSettings(t *testing.T) {
	s, dir := openTemp(t)
	ctx := context.Background()

	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal_mode = %q, %v; want wal", mode, err)
	}
	var fk int
	if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign_keys = %d, %v; want 1", fk, err)
	}
	var busy int
	if err := s.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil || busy != 5000 {
		t.Errorf("busy_timeout = %d, %v; want 5000", busy, err)
	}
	if v, err := userVersion(ctx, s.db); err != nil || v != len(migrations) {
		t.Errorf("user_version = %d, %v; want %d", v, err, len(migrations))
	}

	if runtime.GOOS == "windows" {
		return
	}
	// Write once so the -wal and -shm files exist.
	mustRoom(t, s)
	checkMode(t, dir, 0o700)
	for _, name := range []string{DBFileName, DBFileName + "-wal", DBFileName + "-shm"} {
		checkMode(t, filepath.Join(dir, name), 0o600)
	}
}

func checkMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Errorf("stat %s: %v", path, err)
		return
	}
	if got := fi.Mode().Perm(); got != want {
		t.Errorf("%s mode = %o, want %o", filepath.Base(path), got, want)
	}
}

func TestOpenKeepsExistingDirectoryMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissions are not enforced on Windows")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	checkMode(t, dir, 0o755)
	checkMode(t, filepath.Join(dir, DBFileName), 0o600)
}

func TestOpenUnusualPath(t *testing.T) {
	name := "a dir?with#odd%chars"
	if runtime.GOOS == "windows" {
		name = "a dir#with%odd chars" // '?' is not allowed in Windows file names
	}
	dir := filepath.Join(t.TempDir(), name)
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	mustRoom(t, s)
	if _, err := os.Stat(filepath.Join(dir, DBFileName)); err != nil {
		t.Errorf("database not created at the given path: %v", err)
	}
}

func TestReopenKeepsData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	r := mustRoom(t, s)
	mustSend(t, s, r.ID, "codex", "persisted")
	s.Close()

	s, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	msgs, err := s.LatestMessages(ctx, r.ID, 10)
	if err != nil || len(msgs) != 1 || msgs[0].Content != "persisted" {
		t.Fatalf("after reopen: %v, %v", msgs, err)
	}
}

func TestMigrateFromUnversioned(t *testing.T) {
	// A database file that exists but has no schema yet (version 0).
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, DBFileName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE unrelated (x)"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	if v, _ := userVersion(ctx, s.db); v != len(migrations) {
		t.Errorf("user_version = %d, want %d", v, len(migrations))
	}
	mustRoom(t, s)
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	s.Close()

	if _, err := Open(ctx, dir); !errors.Is(err, ErrTooNew) {
		t.Fatalf("Open = %v, want ErrTooNew", err)
	}
}

func TestRooms(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	base := time.Date(2026, 12, 18, 10, 20, 0, 500, time.FixedZone("JST", 9*3600))
	s.now = func() time.Time { return base }

	rooms, err := s.ListRooms(ctx)
	if err != nil || rooms == nil || len(rooms) != 0 {
		t.Fatalf("ListRooms on empty db = %#v, %v; want empty non-nil", rooms, err)
	}

	a := mustRoom(t, s)
	s.now = func() time.Time { return base.Add(time.Minute) }
	b := mustRoom(t, s)
	if want := time.Date(2026, 12, 18, 1, 20, 0, 0, time.UTC); !a.CreatedAt.Equal(want) || a.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt = %v, want %v in UTC", a.CreatedAt, want)
	}
	mustSend(t, s, a.ID, "codex", "1")
	mustSend(t, s, a.ID, "claude", "2")

	rooms, err = s.ListRooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 2 || rooms[0].ID != a.ID || rooms[0].MessageCount != 2 || rooms[1].ID != b.ID || rooms[1].MessageCount != 0 {
		t.Errorf("ListRooms = %+v", rooms)
	}

	got, err := s.GetRoom(ctx, a.ID)
	if err != nil || got.MessageCount != 2 || !got.CreatedAt.Equal(a.CreatedAt) {
		t.Errorf("GetRoom = %+v, %v", got, err)
	}
	if _, err := s.GetRoom(ctx, "000000000000"); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("GetRoom(missing) = %v", err)
	}
	if ok, err := s.RoomExists(ctx, a.ID); !ok || err != nil {
		t.Errorf("RoomExists = %v, %v", ok, err)
	}

	if err := s.DeleteRoom(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRoom(ctx, a.ID); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("second DeleteRoom = %v, want ErrRoomNotFound", err)
	}
	var orphans int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM messages WHERE room_id = ?", a.ID).Scan(&orphans); err != nil || orphans != 0 {
		t.Errorf("messages left after delete = %d, %v", orphans, err)
	}
	if ok, _ := s.RoomExists(ctx, a.ID); ok {
		t.Error("room still exists after delete")
	}
}

func TestCreateRoomRetriesOnCollision(t *testing.T) {
	s, _ := openTemp(t)
	ids := []string{"aaaaaaaaaaaa", "aaaaaaaaaaaa", "bbbbbbbbbbbb"}
	s.newRoomID = func() (string, error) {
		id := ids[0]
		ids = ids[1:]
		return id, nil
	}
	if r := mustRoom(t, s); r.ID != "aaaaaaaaaaaa" {
		t.Fatalf("first room = %s", r.ID)
	}
	if r := mustRoom(t, s); r.ID != "bbbbbbbbbbbb" {
		t.Fatalf("second room = %s, want retry to bbbbbbbbbbbb", r.ID)
	}

	s.newRoomID = func() (string, error) { return "aaaaaaaaaaaa", nil }
	if _, err := s.CreateRoom(context.Background()); err == nil {
		t.Fatal("CreateRoom succeeded although every ID collides")
	}
}

func TestMessages(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	a := mustRoom(t, s)
	b := mustRoom(t, s)

	// Empty room.
	if msgs, more, err := s.MessagesAfter(ctx, a.ID, 0, 10); err != nil || len(msgs) != 0 || more {
		t.Fatalf("MessagesAfter on empty room = %v, %v, %v", msgs, more, err)
	}
	if msgs, err := s.LatestMessages(ctx, a.ID, 10); err != nil || msgs == nil || len(msgs) != 0 {
		t.Fatalf("LatestMessages on empty room = %#v, %v", msgs, err)
	}

	// Interleave rooms so IDs are not consecutive within a room.
	var ids []int64
	for i := 1; i <= 5; i++ {
		ids = append(ids, mustSend(t, s, a.ID, "codex", fmt.Sprintf("a%d", i)).ID)
		mustSend(t, s, b.ID, "claude", fmt.Sprintf("b%d", i))
	}
	multi := "line 1\n  indented\n\ttab\n"
	m := mustSend(t, s, a.ID, "human", multi)
	ids = append(ids, m.ID)

	msgs, more, err := s.MessagesAfter(ctx, a.ID, 0, 4)
	if err != nil || !more || len(msgs) != 4 || msgs[0].Content != "a1" || msgs[3].Content != "a4" {
		t.Fatalf("page 1 = %v, more=%v, %v", contents(msgs), more, err)
	}
	msgs, more, err = s.MessagesAfter(ctx, a.ID, msgs[3].ID, 4)
	if err != nil || more || len(msgs) != 2 || msgs[0].Content != "a5" || msgs[1].Content != multi {
		t.Fatalf("page 2 = %v, more=%v, %v", contents(msgs), more, err)
	}
	if msgs, more, err := s.MessagesAfter(ctx, a.ID, ids[len(ids)-1], 4); err != nil || len(msgs) != 0 || more {
		t.Fatalf("after last = %v, %v, %v", msgs, more, err)
	}
	// Exactly limit messages left: has_more is false.
	if msgs, more, _ := s.MessagesAfter(ctx, a.ID, ids[3], 2); len(msgs) != 2 || more {
		t.Fatalf("exact page = %v, more=%v", contents(msgs), more)
	}

	latest, err := s.LatestMessages(ctx, a.ID, 3)
	if err != nil || len(latest) != 3 || latest[0].Content != "a4" || latest[2].Content != multi {
		t.Fatalf("LatestMessages = %v, %v", contents(latest), err)
	}
	for i := 1; i < len(latest); i++ {
		if latest[i].ID <= latest[i-1].ID {
			t.Fatalf("LatestMessages not ascending: %v", latest)
		}
	}

	if m.RoomID != a.ID || m.Sender != "human" || m.CreatedAt.IsZero() {
		t.Errorf("returned message = %+v", m)
	}
}

func TestMessagesRoomNotFound(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	const missing = "000000000000"
	if _, err := s.InsertMessage(ctx, missing, "codex", "x"); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("InsertMessage = %v", err)
	}
	if _, _, err := s.MessagesAfter(ctx, missing, 0, 10); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("MessagesAfter = %v", err)
	}
	if _, err := s.LatestMessages(ctx, missing, 10); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("LatestMessages = %v", err)
	}
}

func TestConcurrentOpenInProcess(t *testing.T) {
	dir := t.TempDir()
	const n = 16
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := Open(context.Background(), dir)
			if err != nil {
				errs <- err
				return
			}
			_, err = s.CreateRoom(context.Background())
			s.Close()
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

// Multi-process test: the test binary re-runs itself as helper processes that
// open the same fresh database at once and write messages concurrently.

const (
	helperEnv     = "HRTH_STORE_TEST_HELPER"
	helperDirEnv  = "HRTH_STORE_TEST_DIR"
	helperRoomEnv = "HRTH_STORE_TEST_ROOM"
	helperNEnv    = "HRTH_STORE_TEST_N"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("helper process only")
	}
	ctx := context.Background()
	s, err := Open(ctx, os.Getenv(helperDirEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "open:", err)
		os.Exit(1)
	}
	defer s.Close()
	room := os.Getenv(helperRoomEnv)
	if room == "" {
		r, err := s.CreateRoom(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "create:", err)
			os.Exit(1)
		}
		room = r.ID
	}
	n, _ := strconv.Atoi(os.Getenv(helperNEnv))
	for i := 0; i < n; i++ {
		if _, err := s.InsertMessage(ctx, room, "proc", strconv.Itoa(i)); err != nil {
			fmt.Fprintln(os.Stderr, "insert:", err)
			os.Exit(1)
		}
	}
}

func runHelpers(t *testing.T, procs int, env ...string) {
	t.Helper()
	cmds := make([]*exec.Cmd, procs)
	outs := make([][]byte, procs)
	var wg sync.WaitGroup
	for i := range cmds {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
		cmd.Env = append(os.Environ(), append([]string{helperEnv + "=1"}, env...)...)
		cmds[i] = cmd
	}
	for i, cmd := range cmds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], _ = cmd.CombinedOutput()
		}()
	}
	wg.Wait()
	for i, cmd := range cmds {
		if !cmd.ProcessState.Success() {
			t.Errorf("helper %d failed: %s", i, outs[i])
		}
	}
}

func TestConcurrentProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns processes")
	}
	dir := filepath.Join(t.TempDir(), "data")

	// Fresh directory: every process races to create the directory, the
	// database file, WAL mode and the schema.
	runHelpers(t, 8, helperDirEnv+"="+dir, helperNEnv+"=0")

	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rooms, err := s.ListRooms(context.Background())
	if err != nil || len(rooms) != 8 {
		t.Fatalf("rooms after concurrent init = %d, %v; want 8", len(rooms), err)
	}

	// Concurrent writers to one room.
	const procs, each = 8, 50
	room := rooms[0].ID
	runHelpers(t, procs, helperDirEnv+"="+dir, helperRoomEnv+"="+room, helperNEnv+"="+strconv.Itoa(each))

	msgs, more, err := s.MessagesAfter(context.Background(), room, 0, 1000)
	if err != nil || more {
		t.Fatal(err, more)
	}
	if len(msgs) != procs*each {
		t.Fatalf("got %d messages, want %d", len(msgs), procs*each)
	}
	for i := 1; i < len(msgs); i++ {
		if msgs[i].ID <= msgs[i-1].ID {
			t.Fatalf("IDs not strictly increasing at %d: %d then %d", i, msgs[i-1].ID, msgs[i].ID)
		}
	}
}

func contents(msgs []Message) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = m.Content
	}
	return out
}
