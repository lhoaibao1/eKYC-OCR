package click

import (
	"crypto/rand"
	"encoding/hex"
)

// NewPublicID returns a non-sequential click id. 128 random bits, hex, prefix clk_.
// It is safe to put on a redirect URL and is not enumerable.
func NewPublicID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "clk_" + hex.EncodeToString(b[:]), nil
}
