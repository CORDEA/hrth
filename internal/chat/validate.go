// Package chat holds the rules for rooms, participants and messages that do
// not depend on storage or presentation.
package chat

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits.
const (
	MaxNameRunes    = 32
	MaxContentBytes = 64 * 1024

	MinLimit     = 1
	MaxLimit     = 1000
	DefaultLimit = 50

	MinTimeoutSeconds     = 1
	MaxTimeoutSeconds     = 300
	DefaultTimeoutSeconds = 30
)

// Validation errors. Messages are user-facing.
var (
	ErrNameRequired    = errors.New("participant name is required")
	ErrNameTooLong     = fmt.Errorf("participant name must be at most %d characters", MaxNameRunes)
	ErrNameInvalid     = errors.New("participant name contains control characters")
	ErrNameSpacing     = errors.New("participant name must not start or end with whitespace")
	ErrNameEncoding    = errors.New("participant name is not valid UTF-8")
	ErrContentEmpty    = errors.New("message is empty")
	ErrContentTooLarge = errors.New("message exceeds the maximum size")
	ErrContentEncoding = errors.New("message is not valid UTF-8")
	ErrRoomIDInvalid   = errors.New("invalid room ID (want 12 lowercase hexadecimal characters)")
)

// ValidateName checks a participant display name. Names are labels, not
// identities: duplicates are allowed.
func ValidateName(name string) error {
	if !utf8.ValidString(name) {
		return ErrNameEncoding
	}
	if strings.TrimSpace(name) == "" {
		return ErrNameRequired
	}
	if utf8.RuneCountInString(name) > MaxNameRunes {
		return ErrNameTooLong
	}
	for _, r := range name {
		if isUnsafeRune(r) {
			return ErrNameInvalid
		}
	}
	first, _ := utf8.DecodeRuneInString(name)
	last, _ := utf8.DecodeLastRuneInString(name)
	if unicode.IsSpace(first) || unicode.IsSpace(last) {
		return ErrNameSpacing
	}
	return nil
}

// isUnsafeRune reports runes that must never appear in a name: control
// characters, line and paragraph separators, and bidirectional overrides,
// which could make one name render as another.
func isUnsafeRune(r rune) bool {
	switch {
	case unicode.IsControl(r):
		return true
	case r == ' ' || r == ' ':
		return true
	case r >= '‪' && r <= '‮', r >= '⁦' && r <= '⁩', r == '‎', r == '‏', r == '؜':
		return true
	}
	return false
}

// ValidateContent checks a message body. Content is stored exactly as given;
// it is never truncated.
func ValidateContent(content string) error {
	if len(content) > MaxContentBytes {
		return ErrContentTooLarge
	}
	if !utf8.ValidString(content) {
		return ErrContentEncoding
	}
	if strings.TrimSpace(content) == "" {
		return ErrContentEmpty
	}
	return nil
}

// ValidateRoomID checks the room ID format.
func ValidateRoomID(id string) error {
	if len(id) != roomIDLen {
		return ErrRoomIDInvalid
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ErrRoomIDInvalid
		}
	}
	return nil
}

// ValidateLimit checks a --limit value.
func ValidateLimit(n int) error {
	if n < MinLimit || n > MaxLimit {
		return fmt.Errorf("limit must be between %d and %d", MinLimit, MaxLimit)
	}
	return nil
}

// ValidateTimeout checks a --timeout value in seconds.
func ValidateTimeout(seconds int) error {
	if seconds < MinTimeoutSeconds || seconds > MaxTimeoutSeconds {
		return fmt.Errorf("timeout must be between %d and %d seconds", MinTimeoutSeconds, MaxTimeoutSeconds)
	}
	return nil
}
