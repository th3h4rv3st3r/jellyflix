package legacyauth

import (
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

func TestVerifyPasswordHashPBKDF2SHA512(t *testing.T) {
	t.Parallel()

	password := "secret-pass"
	salt := []byte("salt-1234")
	iterations := 100_000
	hash := pbkdf2.Key([]byte(password), salt, iterations, 64, sha512.New)
	encoded := fmt.Sprintf("$PBKDF2-SHA512$iterations=%d$%s$%s", iterations, hex.EncodeToString(salt), hex.EncodeToString(hash))

	ok, err := verifyPasswordHash(encoded, password)
	if err != nil {
		t.Fatalf("verify password hash: %v", err)
	}
	if !ok {
		t.Fatal("expected password verification to succeed")
	}

	ok, err = verifyPasswordHash(encoded, "wrong-pass")
	if err != nil {
		t.Fatalf("verify password hash with wrong password: %v", err)
	}
	if ok {
		t.Fatal("expected wrong password verification to fail")
	}
}

func TestVerifyPasswordHashPBKDF2SHA1(t *testing.T) {
	t.Parallel()

	password := "legacy-pass"
	salt := []byte("legacy-salt")
	iterations := 5_000
	hash := pbkdf2.Key([]byte(password), salt, iterations, 32, sha1.New)
	encoded := fmt.Sprintf("$PBKDF2$iterations=%d$%s$%s", iterations, hex.EncodeToString(salt), hex.EncodeToString(hash))

	ok, err := verifyPasswordHash(encoded, password)
	if err != nil {
		t.Fatalf("verify legacy password hash: %v", err)
	}
	if !ok {
		t.Fatal("expected legacy password verification to succeed")
	}
}

func TestParsePasswordHashRejectsMissingIterations(t *testing.T) {
	t.Parallel()

	_, err := parsePasswordHash("$PBKDF2-SHA512$abcdef$1234")
	if err == nil {
		t.Fatal("expected parsePasswordHash to reject missing iterations")
	}
}
