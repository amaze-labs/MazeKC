// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestHashAndVerify(t *testing.T) {
	hash, err := HashPasswordWithCost("correct horse battery staple", bcrypt.MinCost)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if hash == "correct horse battery staple" {
		t.Fatal("password stored in clear")
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Error("correct password rejected")
	}
	if VerifyPassword(hash, "wrong") {
		t.Error("wrong password accepted")
	}
}

func TestVerifyRejectsGarbageHash(t *testing.T) {
	if VerifyPassword("", "anything") {
		t.Error("empty hash accepted a password")
	}
	if VerifyPassword("not-a-bcrypt-hash", "anything") {
		t.Error("malformed hash accepted a password")
	}
}

func TestHashRejectsEmptyPassword(t *testing.T) {
	if _, err := HashPasswordWithCost("", bcrypt.MinCost); err == nil {
		t.Error("expected an error for an empty password")
	}
}

func TestCheckHash(t *testing.T) {
	h, err := HashPasswordWithCost("correct horse battery", bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckHash(h); err != nil {
		t.Fatalf("valid hash refused: %v", err)
	}
	// What Compose leaves of an unquoted hash: every $x expanded to nothing.
	for _, bad := range []string{"", "2a$12$", "$2a.ci.smoke.test", "hunter2", h[:len(h)-1]} {
		if CheckHash(bad) == nil {
			t.Errorf("CheckHash(%q) = nil, want an error", bad)
		}
	}
}
