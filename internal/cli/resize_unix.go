//go:build !windows

package cli

import (
	"os"
	"os/signal"
	"syscall"
)

// onResize calls f whenever the terminal window changes size, until the
// returned stop function is called.
func onResize(f func()) (stop func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGWINCH)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-ch:
				f()
			case <-done:
				return
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}
