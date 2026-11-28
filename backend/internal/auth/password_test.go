package auth

import (
	"strings"
	"testing"
)

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if hash == "correct horse battery" {
		t.Fatal("hash must not be the plain password")
	}

	ok, err := CheckPassword(hash, "correct horse battery")
	if err != nil || !ok {
		t.Errorf("right password: ok = %v, err = %v; want true, nil", ok, err)
	}

	ok, err = CheckPassword(hash, "wrong horse battery")
	if err != nil || ok {
		t.Errorf("wrong password: ok = %v, err = %v; want false, nil", ok, err)
	}
}

func TestHashPasswordIsSalted(t *testing.T) {
	a, err := HashPassword("same password")
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashPassword("same password")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("two hashes of the same password should differ (random salt)")
	}
}

func TestHashPasswordRejectsOver72Bytes(t *testing.T) {
	if _, err := HashPassword(strings.Repeat("x", maxPasswordBytes+1)); err == nil {
		t.Error("expected an error for a password longer than 72 bytes")
	}
	if _, err := HashPassword(strings.Repeat("x", maxPasswordBytes)); err != nil {
		t.Errorf("72 bytes should be accepted: %v", err)
	}
}

func TestCheckPasswordBrokenHash(t *testing.T) {
	ok, err := CheckPassword("not-a-bcrypt-hash", "anything")
	if ok || err == nil {
		t.Errorf("ok = %v, err = %v; want false and an error", ok, err)
	}
}
