package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/hrth-app/hrth/internal/chat"
	"github.com/hrth-app/hrth/internal/render"
	"github.com/hrth-app/hrth/internal/store"
)

const keyCtrlC = 3

// interactive runs a watch session with a prompt. Incoming messages are
// printed above the prompt and the partly typed line is redrawn after them.
//
// All terminal output goes through one term.Terminal, which serializes
// writes and redraws the prompt, so the poller and the line editor never
// corrupt each other's output.
func (c *command) interactive() *Error {
	if !c.env.StdinTTY || !c.env.StdoutTTY {
		return usageErrorf("interactive mode requires a terminal")
	}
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

	// Check the room before touching the terminal.
	history, err := s.LatestMessages(c.ctx, c.o.Room, watchHistory)
	if err != nil {
		return c.storeError(err)
	}

	if c.env.MakeRaw != nil {
		restore, err := c.env.MakeRaw()
		if err != nil {
			return &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: "set up terminal: " + err.Error()}
		}
		// Deferred calls run on panics too, so the terminal is always
		// restored before the process exits.
		defer restore()
	}

	keys := &keyReader{r: c.env.Stdin, out: &c.outMu}
	t := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{keys, c.env.Stdout}, c.prompt())
	c.resizeTerminal(t)
	stopResize := onResize(func() { c.resizeTerminal(t) })
	defer stopResize()
	// Leave the shell prompt on a fresh line however the session ends.
	defer io.WriteString(c.env.Stdout, "\r\n")

	var head bytes.Buffer
	if c.style.Format == render.Decorated {
		render.WriteBanner(&head, c.style, render.SessionInfo{Room: c.o.Room, Name: c.o.Name, Mode: "interactive"})
	}
	var cursor int64
	if err := c.renderMessages(&head, history, &cursor); err != nil {
		return outputError(err)
	}
	if _, err := t.Write(head.Bytes()); err != nil {
		return outputError(err)
	}

	// The poller runs until the session ends; waiting for it before
	// returning guarantees nothing is printed after the terminal is
	// restored.
	ctx, cancel := context.WithCancel(c.ctx)
	nudge := make(chan struct{}, 1)
	pollErr := make(chan error, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		pollErr <- c.pollInto(ctx, s, t, cursor, nudge)
	}()
	defer wg.Wait()
	defer cancel()

	lines := make(chan lineResult)
	go readLines(ctx, t, keys, c.eraseInput(t), lines)

	for {
		select {
		case <-c.ctx.Done():
			return c.storeError(c.ctx.Err())
		case err := <-pollErr:
			if errors.Is(err, store.ErrRoomNotFound) {
				return roomDeleted(c.o.Room)
			}
			return c.storeError(err)
		case r := <-lines:
			if errors.Is(r.err, io.EOF) {
				if keys.ctrlC.Load() {
					return &Error{Code: ExitInterrupted, Kind: KindInterrupted, Msg: "interrupted"}
				}
				return nil // Ctrl+D on an empty line
			}
			if r.err != nil {
				return &Error{Code: ExitRuntime, Kind: KindRuntime, Msg: "read input: " + r.err.Error()}
			}
			if e := c.sendLine(s, t, r.line); e != nil {
				return e
			}
			select {
			case nudge <- struct{}{}:
			default:
			}
		}
	}
}

func (c *command) prompt() string {
	name := render.Sanitize(c.o.Name)
	if c.style.Color {
		name = "\x1b[1m" + render.ParticipantColor(c.o.Name) + name + "\x1b[0m"
	}
	return name + " > "
}

func (c *command) resizeTerminal(t *term.Terminal) {
	if c.env.Width == nil {
		return
	}
	if w := c.env.Width(); w > 0 {
		t.SetSize(w, 24) // the height is not used by the line editor
		c.liveWidth.Store(int64(w))
	}
}

// sendLine stores a typed line. The message is not echoed here: it appears
// when the poller reads it back, exactly once, like everyone else's.
func (c *command) sendLine(s *store.Store, t *term.Terminal, line string) *Error {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	if err := chat.ValidateContent(line); err != nil {
		c.notice(t, err.Error())
		return nil
	}
	_, err := s.InsertMessage(c.ctx, c.o.Room, c.o.Name, line)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrRoomNotFound):
		return roomDeleted(c.o.Room)
	case c.ctx.Err() != nil:
		return c.storeError(err)
	default:
		// The line is in the editor's history: Up brings it back.
		c.notice(t, "message not sent: "+c.storeError(err).Msg+" (press Up to retry)")
		return nil
	}
}

// notice prints a local status line that is not part of the conversation.
func (c *command) notice(t *term.Terminal, msg string) {
	line := "error: " + render.Sanitize(msg)
	if c.style.Color {
		line = "\x1b[31m" + line + "\x1b[0m"
	}
	c.outMu.Lock()
	t.Write([]byte(line + "\n"))
	c.outMu.Unlock()
}

// eraseInput returns a function that removes a submitted line from the
// screen, so that the message is shown once, when it comes back from the
// database like everyone else's.
//
// After Enter the editor leaves the cursor at the start of the row below
// the input. The input (prompt plus text) occupied len/width+1 rows: when it
// exactly fills its last row, the editor has already moved to an empty row
// below it, which also needs clearing.
func (c *command) eraseInput(t *term.Terminal) func(string) {
	promptLen := utf8.RuneCountInString(render.Sanitize(c.o.Name)) + len(" > ")
	return func(line string) {
		width := int(c.liveWidth.Load())
		if width <= 0 {
			width = 80 // the editor's default
		}
		rows := (promptLen+utf8.RuneCountInString(line))/width + 1
		// Up to the first row of the input, then clear to the end of the
		// screen.
		t.Write([]byte(fmt.Sprintf("\x1b[%dA\r\x1b[J", rows)))
	}
}

func (c *command) renderMessages(w io.Writer, msgs []store.Message, cursor *int64) error {
	st := c.style
	if st.Format == render.Decorated {
		if w := c.liveWidth.Load(); w > 0 {
			st.Width = int(w)
		}
	}
	for _, m := range msgs {
		if err := render.WriteMessage(w, st, m); err != nil {
			return err
		}
		*cursor = m.ID
	}
	return nil
}

// pollInto prints new messages above the prompt until ctx ends. A nudge
// polls at once, so a just-sent message shows without waiting a full tick.
func (c *command) pollInto(ctx context.Context, s *store.Store, t *term.Terminal, cursor int64, nudge <-chan struct{}) error {
	timer := time.NewTimer(pollInterval)
	defer timer.Stop()
	for {
		msgs, more, err := s.MessagesAfter(ctx, c.o.Room, cursor, watchPageSize)
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, store.ErrUnavailable):
			// Retry on the next tick.
		case err != nil:
			return err
		}
		if len(msgs) > 0 {
			var b bytes.Buffer
			if err := c.renderMessages(&b, msgs, &cursor); err != nil {
				return err
			}
			c.outMu.Lock()
			_, err := t.Write(b.Bytes())
			c.outMu.Unlock()
			if err != nil {
				return err
			}
		}
		if more {
			continue
		}
		timer.Reset(pollInterval)
		select {
		case <-ctx.Done():
			return nil
		case <-nudge:
		case <-timer.C:
		}
	}
}

type lineResult struct {
	line string
	err  error
}

// readLines feeds typed lines to out until reading fails or ctx ends. A read
// from the terminal cannot be cancelled, so after ctx ends this goroutine
// stays blocked until the next key or until the process exits.
func readLines(ctx context.Context, t *term.Terminal, keys *keyReader, erase func(string), out chan<- lineResult) {
	for {
		line, err := t.ReadLine()
		if err == nil {
			keys.release(func() { erase(line) })
		} else {
			keys.release(nil)
		}
		select {
		case out <- lineResult{line, err}:
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
	}
}

// keyReader sits between the keyboard and the line editor.
//
// It remembers whether Ctrl+C was pressed: the editor reports Ctrl+C and
// Ctrl+D the same way (io.EOF), but Ctrl+C is an interruption.
//
// It also takes the output lock as soon as Enter arrives, before the editor
// sees it. The editor leaves the submitted line on screen; readLines erases
// it and then releases the lock. Holding the lock in between stops an
// incoming message from being printed below the line, where the erase would
// remove the wrong rows.
type keyReader struct {
	r      io.Reader
	out    *sync.Mutex
	ctrlC  atomic.Bool
	locked atomic.Bool
}

func (k *keyReader) Read(p []byte) (int, error) {
	n, err := k.r.Read(p)
	chunk := p[:n]
	if bytes.IndexByte(chunk, keyCtrlC) >= 0 {
		k.ctrlC.Store(true)
	}
	if bytes.ContainsAny(chunk, "\r\n") && !k.locked.Load() {
		k.out.Lock()
		k.locked.Store(true)
	}
	return n, err
}

// release ends the critical section started by Read, if any.
func (k *keyReader) release(erase func()) {
	if k.locked.Load() {
		if erase != nil {
			erase()
		}
		k.locked.Store(false)
		k.out.Unlock()
	}
}

func roomDeleted(room string) *Error {
	return &Error{Code: ExitRoomNotFound, Kind: KindRoomNotFound, Msg: "room deleted: " + room}
}
