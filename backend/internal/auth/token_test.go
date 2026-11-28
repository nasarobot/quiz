package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testSecret = "test-secret-that-is-at-least-32-bytes-long"
	testUserID = "6f1c2b9e-1d4a-4c3e-9a57-2f0e8b7d4c11"
)

// tokensAt returns a Tokens whose clock is fixed at now.
func tokensAt(now time.Time) *Tokens {
	tk := NewTokens(testSecret)
	tk.now = func() time.Time { return now }
	return tk
}

func TestIssueAndVerify(t *testing.T) {
	tk := NewTokens(testSecret)
	token, err := tk.Issue(testUserID)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	got, err := tk.Verify(token)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got != testUserID {
		t.Errorf("user ID = %q, want %q", got, testUserID)
	}
}

func TestVerifyExpiry(t *testing.T) {
	issued := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	token, err := tokensAt(issued).Issue(testUserID)
	if err != nil {
		t.Fatal(err)
	}

	// Just before the 7 days are up: still valid.
	if _, err := tokensAt(issued.Add(tokenLifetime - time.Minute)).Verify(token); err != nil {
		t.Errorf("token should still be valid: %v", err)
	}

	// Just after: expired.
	_, err = tokensAt(issued.Add(tokenLifetime + time.Minute)).Verify(token)
	if !errors.Is(err, ErrInvalidToken) || !errors.Is(err, jwt.ErrTokenExpired) {
		t.Errorf("err = %v, want ErrInvalidToken wrapping jwt.ErrTokenExpired", err)
	}
}

// sign creates a token by hand, to build tokens Issue would never produce.
func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.Claims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func TestVerifyRejects(t *testing.T) {
	now := time.Now()
	valid := jwt.RegisteredClaims{
		Subject:   testUserID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}
	good := sign(t, jwt.SigningMethodHS256, []byte(testSecret), valid)

	noSubject := valid
	noSubject.Subject = ""
	noExpiry := valid
	noExpiry.ExpiresAt = nil
	issuedInFuture := valid
	issuedInFuture.IssuedAt = jwt.NewNumericDate(now.Add(time.Hour))

	tests := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"garbage", "not.a.jwt"},
		{"tampered signature", good[:len(good)-2] + "xx"},
		{"wrong secret", sign(t, jwt.SigningMethodHS256, []byte("another-secret-also-32-bytes-long!!"), valid)},
		{"different HMAC algorithm", sign(t, jwt.SigningMethodHS512, []byte(testSecret), valid)},
		{"alg none", sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid)},
		{"missing subject", sign(t, jwt.SigningMethodHS256, []byte(testSecret), noSubject)},
		{"missing expiry", sign(t, jwt.SigningMethodHS256, []byte(testSecret), noExpiry)},
		{"issued in the future", sign(t, jwt.SigningMethodHS256, []byte(testSecret), issuedInFuture)},
	}

	tk := NewTokens(testSecret)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID, err := tk.Verify(tt.token)
			if !errors.Is(err, ErrInvalidToken) {
				t.Errorf("err = %v, want ErrInvalidToken", err)
			}
			if userID != "" {
				t.Errorf("user ID = %q, want empty", userID)
			}
		})
	}
}
