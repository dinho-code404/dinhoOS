package security

import (
	"strings"
	"testing"
)

func TestHashPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("CorrectHorseBatteryStaple#42")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("hash is not Argon2id PHC format: %q", hash)
	}
	ok, err := VerifyPassword(hash, "CorrectHorseBatteryStaple#42")
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if !ok {
		t.Fatal("correct password did not verify")
	}
	ok, err = VerifyPassword(hash, "wrong password")
	if err != nil {
		t.Fatalf("VerifyPassword wrong: %v", err)
	}
	if ok {
		t.Fatal("wrong password verified")
	}
}

func TestHashPasswordUniqueSalt(t *testing.T) {
	a, err := HashPassword("same-password-value")
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashPassword("same-password-value")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("two hashes of the same password are identical; salt is not random")
	}
}

func TestVerifyRejectsMalformedHash(t *testing.T) {
	if _, err := VerifyPassword("not-a-hash", "anything"); err == nil {
		t.Fatal("expected an error for a malformed hash")
	}
}

func TestValidatePasswordPolicy(t *testing.T) {
	cases := []struct {
		name     string
		password string
		username string
		wantErr  bool
	}{
		{"too short", "Ab#1xy", "admin", true},
		{"no variety", "alllowercaseletters", "admin", true},
		{"contains username", "admin-Str0ng-Pass", "admin", true},
		{"valid", "Str0ng-Dashboard-Passw0rd", "admin", false},
		{"common password", "Password123!", "bob", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePassword(tc.password, tc.username)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q", tc.password)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.password, err)
			}
		})
	}
}

func TestRandomTokenLength(t *testing.T) {
	tok, err := RandomToken(24)
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) < 24 {
		t.Fatalf("token too short: %d", len(tok))
	}
	tok2, _ := RandomToken(24)
	if tok == tok2 {
		t.Fatal("tokens are not unique")
	}
}

func TestConstantTimeEqual(t *testing.T) {
	if !ConstantTimeEqual("abc", "abc") {
		t.Fatal("equal strings reported unequal")
	}
	if ConstantTimeEqual("abc", "abd") {
		t.Fatal("different strings reported equal")
	}
}
