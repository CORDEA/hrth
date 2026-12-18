//go:build windows

package cli

// onResize is a no-op on Windows, which has no resize signal; the width read
// at start-up is kept.
func onResize(func()) (stop func()) { return func() {} }
