// Package auth signs people in: password hashes, one-time tokens, sessions, and
// limits on wrong attempts.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

const (
	minPasswordCharacters = 12
	// maxPasswordBytes stops a very long password from costing the server work.
	maxPasswordBytes = 1024
)

var (
	ErrPasswordTooShort = fmt.Errorf("a password needs at least %d characters", minPasswordCharacters)
	ErrPasswordTooLong  = fmt.Errorf("a password can have at most %d bytes", maxPasswordBytes)
	ErrPasswordNotText  = errors.New("a password must be valid text")

	errBadHash = errors.New("the stored password hash is not a valid Argon2id hash")
)

// params are the costs of one Argon2id hash. They are stored with it, so raising
// them later does not break the passwords people already have.
type params struct {
	memoryKiB  uint32
	iterations uint32
	threads    uint8
}

// current is the second recommended option of RFC 9106, section 4.
var current = params{memoryKiB: 64 * 1024, iterations: 3, threads: 4}

const (
	saltBytes = 16
	keyBytes  = 32
)

// hashing limits how many hashes run at once. Each needs 64 MiB, so without a
// limit a burst of sign-ins could use up the server's memory.
var hashing = make(chan struct{}, 4)

// CheckNewPassword reports why a password cannot be chosen. It is not used when
// signing in, so a later change to the rules locks nobody out.
func CheckNewPassword(password string) error {
	switch {
	case !utf8.ValidString(password):
		return ErrPasswordNotText
	case len(password) > maxPasswordBytes:
		return ErrPasswordTooLong
	case utf8.RuneCountInString(norm.NFC.String(password)) < minPasswordCharacters:
		return ErrPasswordTooShort
	}
	return nil
}

// HashPassword checks a new password and returns its hash, in the usual form
// $argon2id$v=19$m=65536,t=3,p=4$salt$key. It waits while other hashes run,
// until ctx ends.
func HashPassword(ctx context.Context, password string) (string, error) {
	if err := CheckNewPassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, saltBytes)
	rand.Read(salt) // never fails: it ends the program instead
	key, err := derive(ctx, password, salt, current)
	if err != nil {
		return "", err
	}
	return encode(current, salt, key), nil
}

// VerifyPassword reports whether the password matches the stored hash. When it
// does and the hash was made with other costs than today's, rehash is true and
// the caller stores a new one.
//
// An empty hash means that the account does not exist or has no password. The
// answer is then always no, after the same work, so the time it takes does not
// reveal which addresses have an account.
func VerifyPassword(ctx context.Context, password, hash string) (match, rehash bool, err error) {
	if len(password) > maxPasswordBytes {
		return false, false, nil
	}
	p, salt, want := current, make([]byte, saltBytes), make([]byte, keyBytes)
	if hash != "" {
		if p, salt, want, err = decode(hash); err != nil {
			return false, false, err
		}
	}
	got, err := derive(ctx, password, salt, p)
	if err != nil {
		return false, false, err
	}
	match = subtle.ConstantTimeCompare(got, want) == 1 && hash != ""
	return match, match && p != current, nil
}

// derive runs Argon2id. The password is normalised first, because the same
// letters, in Arabic for example, can reach the server as different bytes from
// different keyboards.
func derive(ctx context.Context, password string, salt []byte, p params) ([]byte, error) {
	select {
	case hashing <- struct{}{}:
		defer func() { <-hashing }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return argon2.IDKey([]byte(norm.NFC.String(password)), salt, p.iterations, p.memoryKiB, p.threads, keyBytes), nil
}

func encode(p params, salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		p.memoryKiB, p.iterations, p.threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// decode reads a stored hash. It refuses costs far above today's, so a damaged
// or altered row cannot make the server run out of memory.
func decode(hash string) (p params, salt, key []byte, err error) {
	fields := strings.Split(hash, "$")
	if len(fields) != 6 || fields[0] != "" || fields[1] != "argon2id" || fields[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return params{}, nil, nil, errBadHash
	}
	if _, err := fmt.Sscanf(fields[3], "m=%d,t=%d,p=%d", &p.memoryKiB, &p.iterations, &p.threads); err != nil {
		return params{}, nil, nil, errBadHash
	}
	salt, saltErr := base64.RawStdEncoding.Strict().DecodeString(fields[4])
	key, keyErr := base64.RawStdEncoding.Strict().DecodeString(fields[5])
	if saltErr != nil || keyErr != nil || len(salt) != saltBytes || len(key) != keyBytes ||
		p.memoryKiB < 8*uint32(p.threads) || p.memoryKiB > 4*current.memoryKiB ||
		p.iterations < 1 || p.iterations > 10 || p.threads < 1 || p.threads > 16 ||
		encode(p, salt, key) != hash { // nothing left over that the scan ignored
		return params{}, nil, nil, errBadHash
	}
	return p, salt, key, nil
}
