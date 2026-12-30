package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

const tokenBytes = 32

// NewToken returns a random token for a session, an invitation or a reset link,
// and the hash to store. The token itself goes to the person once and is never
// stored (DEC65).
func NewToken() (token string, hash []byte) {
	raw := make([]byte, tokenBytes)
	rand.Read(raw) // never fails: it ends the program instead
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(raw), sum[:]
}

// HashToken returns the hash to look a received token up by. ok is false when
// the text cannot be a token, so there is nothing to look up.
//
// A plain SHA-256 is enough here, unlike for a password: 32 random bytes cannot
// be guessed.
func HashToken(token string) (hash []byte, ok bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	// The length of the text is checked too, because the decoder skips line breaks.
	if err != nil || len(raw) != tokenBytes || len(token) != base64.RawURLEncoding.EncodedLen(tokenBytes) {
		return nil, false
	}
	sum := sha256.Sum256(raw)
	return sum[:], true
}
