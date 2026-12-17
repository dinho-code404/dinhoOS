// Package security contains cryptographic primitives, audit logging and
// other cross-cutting security concerns.
package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2 parameters. 64 MiB / 3 iterations is a reasonable default for a
// home server; increase memory if hardware allows.
const (
	argonMemory  = 64 * 1024
	argonTime    = 3
	argonThreads = 2
	argonKeyLen  = 32
	argonSaltLen = 16
)

// ErrInvalidHash indicates a stored hash is malformed.
var ErrInvalidHash = errors.New("invalid password hash format")

// HashPassword returns an Argon2id PHC string.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("password must not be empty")
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword compares a password against a PHC hash in constant time.
// It returns (false, nil) for a mismatch and (false, err) for a malformed hash.
func VerifyPassword(encodedHash, password string) (bool, error) {
	params, salt, hash, err := decodeHash(encodedHash)
	if err != nil {
		return false, err
	}
	key := argon2.IDKey([]byte(password), salt, params.time, params.memory, params.threads, uint32(len(hash)))
	return subtle.ConstantTimeCompare(key, hash) == 1, nil
}

// DummyVerify performs a hash computation against a fixed dummy hash. It is
// used when a username does not exist to keep login timing uniform.
func DummyVerify(password string) {
	const dummy = "$argon2id$v=19$m=65536,t=3,p=2$MDAwMDAwMDAwMDAwMDAwMA$MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA"
	_, _ = VerifyPassword(dummy, password)
}

type argonParams struct {
	memory  uint32
	time    uint32
	threads uint8
}

func decodeHash(encoded string) (argonParams, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	var p argonParams
	var mem, iter uint32
	var par uint32
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iter, &par); err != nil {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	if mem < 8*1024 || mem > 1024*1024 || iter < 1 || iter > 10 || par < 1 || par > 64 {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	p = argonParams{memory: mem, time: iter, threads: uint8(par)}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) < 16 {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	return p, salt, hash, nil
}

// ValidatePassword enforces DinhoOS password policy.
func ValidatePassword(password, username string) error {
	if len(password) < 12 {
		return errors.New("password must be at least 12 characters")
	}
	if len(password) > 256 {
		return errors.New("password must be at most 256 characters")
	}
	if username != "" && strings.EqualFold(password, username) {
		return errors.New("password must not equal the username")
	}
	if len(username) >= 3 && strings.Contains(strings.ToLower(password), strings.ToLower(username)) {
		return errors.New("password must not contain the username")
	}
	lower := strings.ToLower(password)
	for _, weak := range []string{
		"password123", "123456789012", "qwertyuiop12", "dinhoos", "letmein12345",
		"adminadmin12", "changeme1234", "passwordpassword", "1234567890123",
	} {
		if strings.Contains(lower, weak) {
			return errors.New("password contains a commonly used weak phrase")
		}
	}
	var classes int
	var hasLower, hasUpper, hasDigit, hasSymbol bool
	for _, r := range password {
		switch {
		case r >= 'a' && r <= 'z':
			hasLower = true
		case r >= 'A' && r <= 'Z':
			hasUpper = true
		case r >= '0' && r <= '9':
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	for _, b := range []bool{hasLower, hasUpper, hasDigit, hasSymbol} {
		if b {
			classes++
		}
	}
	if classes < 3 {
		return errors.New("password must use at least three character classes (lowercase, uppercase, digit, symbol)")
	}
	return nil
}

// RandomToken returns n random bytes encoded as URL-safe base64.
func RandomToken(n int) (string, error) {
	if n < 16 {
		n = 16
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ConstantTimeEqual compares two strings without leaking length via timing.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// NewID returns a random lowercase hex identifier.
func NewID(bytes int) string {
	if bytes < 4 {
		bytes = 4
	}
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is fatal for security identifiers.
		panic("secure random source failed: " + err.Error())
	}
	const hex = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hex[v>>4]
		out[i*2+1] = hex[v&0x0f]
	}
	return string(out)
}

// ParseUintOr is a small helper for validating numeric strings.
func ParseUintOr(s string, def uint64) uint64 {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return def
	}
	return n
}
