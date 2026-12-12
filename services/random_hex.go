package services

import (
	"crypto/rand"
	"encoding/hex"
)

// NewRandomHex returns randomByteCount random bytes as hex text, for secrets and unguessable values.
func NewRandomHex(randomByteCount int) (string, error) {
	randomBytes := make([]byte, randomByteCount)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}

	return hex.EncodeToString(randomBytes), nil
}
