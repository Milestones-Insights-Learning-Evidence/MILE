package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

const password = "correct horse battery"

func TestPasswordRoundTrip(t *testing.T) {
	ctx := t.Context()
	hash, err := HashPassword(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") || strings.Contains(hash, password) {
		t.Errorf("unexpected hash %q", hash)
	}
	if match, rehash, err := VerifyPassword(ctx, password, hash); !match || rehash || err != nil {
		t.Errorf("the right password: match %v, rehash %v, err %v", match, rehash, err)
	}
	if match, _, err := VerifyPassword(ctx, password+"!", hash); match || err != nil {
		t.Errorf("a wrong password: match %v, err %v", match, err)
	}
	if again, _ := HashPassword(ctx, password); again == hash {
		t.Error("two hashes of one password are equal: the salt is not random")
	}
}

func TestOlderCostsStillWorkAndAskForARehash(t *testing.T) {
	old := params{memoryKiB: 19 * 1024, iterations: 2, threads: 1}
	salt := bytes.Repeat([]byte{7}, saltBytes)
	hash := encode(old, salt, argon2.IDKey([]byte(password), salt, old.iterations, old.memoryKiB, old.threads, keyBytes))
	if match, rehash, err := VerifyPassword(t.Context(), password, hash); !match || !rehash || err != nil {
		t.Errorf("match %v, rehash %v, err %v; want true, true, nil", match, rehash, err)
	}
	if match, rehash, _ := VerifyPassword(t.Context(), "something else", hash); match || rehash {
		t.Errorf("a wrong password: match %v, rehash %v; want false, false", match, rehash)
	}
}

// An account that does not exist, or has no password, never matches. The key an
// empty hash is compared with is all zeros, so check that nothing depends on it.
func TestNoAccountNeverMatches(t *testing.T) {
	for _, p := range []string{"", password} {
		if match, rehash, err := VerifyPassword(t.Context(), p, ""); match || rehash || err != nil {
			t.Errorf("%q: match %v, rehash %v, err %v", p, match, rehash, err)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	for _, tc := range []struct {
		name, password string
		want           error
	}{
		{"eleven characters", "abcdefghijk", ErrPasswordTooShort},
		{"twelve", "abcdefghijkl", nil},
		{"twelve Arabic letters", "كلمةسرطويلةج", nil},
		{"twelve code points that are eleven letters", "abcdefghije\u0301", ErrPasswordTooShort},
		{"the longest", strings.Repeat("a", maxPasswordBytes), nil},
		{"one byte longer", strings.Repeat("a", maxPasswordBytes+1), ErrPasswordTooLong},
		{"not text", "abcdefghijkl\xff", ErrPasswordNotText},
	} {
		if err := CheckNewPassword(tc.password); !errors.Is(err, tc.want) {
			t.Errorf("%s: err %v; want %v", tc.name, err, tc.want)
		}
	}
	if _, err := HashPassword(t.Context(), "short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Errorf("hashing a short password: err %v", err)
	}
	if match, _, err := VerifyPassword(t.Context(), strings.Repeat("a", maxPasswordBytes+1), ""); match || err != nil {
		t.Errorf("signing in with a very long password: match %v, err %v", match, err)
	}
}

// The letter é and the pair e + accent look the same and must sign in the same person.
func TestTheSameLettersFromAnotherKeyboard(t *testing.T) {
	hash, err := HashPassword(t.Context(), "caf\u00e9 du matin")
	if err != nil {
		t.Fatal(err)
	}
	if match, _, err := VerifyPassword(t.Context(), "cafe\u0301 du matin", hash); !match || err != nil {
		t.Errorf("match %v, err %v; want true, nil", match, err)
	}
}

func TestDamagedHashesAreRefused(t *testing.T) {
	salt, key := base64.RawStdEncoding.EncodeToString(make([]byte, saltBytes)), base64.RawStdEncoding.EncodeToString(make([]byte, keyBytes))
	for name, hash := range map[string]string{
		"not a hash":            "password",
		"another algorithm":     "$argon2i$v=19$m=65536,t=3,p=4$" + salt + "$" + key,
		"another version":       "$argon2id$v=16$m=65536,t=3,p=4$" + salt + "$" + key,
		"no costs":              "$argon2id$v=19$$" + salt + "$" + key,
		"text after the costs":  "$argon2id$v=19$m=65536,t=3,p=4,x=1$" + salt + "$" + key,
		"far too much memory":   "$argon2id$v=19$m=4194304,t=3,p=4$" + salt + "$" + key,
		"too many iterations":   "$argon2id$v=19$m=65536,t=4000000,p=4$" + salt + "$" + key,
		"no iterations":         "$argon2id$v=19$m=65536,t=0,p=4$" + salt + "$" + key,
		"no threads":            "$argon2id$v=19$m=65536,t=3,p=0$" + salt + "$" + key,
		"a short key":           "$argon2id$v=19$m=65536,t=3,p=4$" + salt + "$AAAA",
		"a salt that is broken": "$argon2id$v=19$m=65536,t=3,p=4$!!$" + key,
	} {
		if match, _, err := VerifyPassword(t.Context(), password, hash); match || !errors.Is(err, errBadHash) {
			t.Errorf("%s: match %v, err %v; want errBadHash", name, match, err)
		}
	}
}

func TestHashingWaitsForItsTurn(t *testing.T) {
	for range cap(hashing) {
		hashing <- struct{}{}
	}
	defer func() {
		for range cap(hashing) {
			<-hashing
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := HashPassword(ctx, password); !errors.Is(err, context.Canceled) {
		t.Errorf("hashing: err %v; want context.Canceled", err)
	}
	if match, _, err := VerifyPassword(ctx, password, ""); match || !errors.Is(err, context.Canceled) {
		t.Errorf("verifying: match %v, err %v; want false, context.Canceled", match, err)
	}
}

func TestTokens(t *testing.T) {
	token, hash := NewToken()
	if len(token) != 43 || len(hash) != 32 {
		t.Fatalf("token of %d characters, hash of %d bytes; want 43 and 32", len(token), len(hash))
	}
	if got, ok := HashToken(token); !ok || !bytes.Equal(got, hash) {
		t.Error("the token does not lead back to its hash")
	}
	if other, _ := NewToken(); other == token {
		t.Error("two tokens are equal")
	}
	for _, bad := range []string{"", "abc", token + "A", token[:42], token[:42] + "=", token + "\n", strings.Repeat("!", 43)} {
		if _, ok := HashToken(bad); ok {
			t.Errorf("%q was accepted as a token", bad)
		}
	}
}
