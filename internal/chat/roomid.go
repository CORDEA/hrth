package chat

import (
	"crypto/rand"
	"encoding/hex"
)

const roomIDLen = 12

// NewRoomID returns a random room ID of 12 lowercase hexadecimal characters.
// Room IDs identify rooms; they are not secrets or credentials.
func NewRoomID() (string, error) {
	b := make([]byte, roomIDLen/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
