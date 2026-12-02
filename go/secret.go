// Secrets: a new one, random (a token, a link's, a session's id), and one
// that is given compared with the one kept, in constant time.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
)

// newToken: an MCP token, 32 random bytes as hex.
func newToken() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// sameSecret compares in constant time, as bytes, so non-ASCII passwords work.
func sameSecret(given, secret string) bool {
	return subtle.ConstantTimeCompare([]byte(given), []byte(secret)) == 1
}
