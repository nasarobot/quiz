package auth

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// Password length limits, in bytes (docs/rest-api.md → signup). bcrypt only looks at the first
// 72 bytes, so longer passwords are rejected instead of silently truncated. Signup validation
// uses these; HashPassword does not check the minimum.
const (
	minPasswordBytes = 8
	maxPasswordBytes = 72
)

// HashPassword returns the bcrypt hash of password, for storing in users.password_hash.
//
// bcrypt generates a random salt for every call and stores it inside the hash, so hashing the
// same password twice gives two different strings. Both still verify with CheckPassword.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// CheckPassword reports whether password matches hash.
//
// A wrong password is not an error: it returns (false, nil). An error means the stored hash
// itself is broken, which is a server problem, not a login failure.
func CheckPassword(hash, password string) (bool, error) {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
		return false, nil
	default:
		return false, fmt.Errorf("check password: %w", err)
	}
}
