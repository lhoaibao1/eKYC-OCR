package auth

import "testing"

func TestHashAndVerify(t *testing.T) {
	encoded, err := HashPassword("correct-horse-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyPassword(encoded, "correct-horse-1"); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPassword(encoded, "wrong-horse-111"); err == nil {
		t.Fatal("expected mismatch")
	}
}

func TestShortPassword(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected short password to fail")
	}
}
