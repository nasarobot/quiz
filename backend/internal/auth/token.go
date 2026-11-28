package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// tokenLifetime is how long a host JWT stays valid (docs/rest-api.md → JWT). No refresh token:
// after 7 days the host logs in again.
const tokenLifetime = 7 * 24 * time.Hour

// ErrInvalidToken is returned by Verify for any token that must not be accepted: malformed,
// wrong signature, wrong algorithm, expired, or missing its subject. Callers only need to know
// "reject it"; the underlying reason is wrapped for logging.
var ErrInvalidToken = errors.New("invalid token")

// Tokens issues and verifies host JWTs (HS256, claims: sub = users.id, iat, exp).
//
// It holds the secret, so main creates one Tokens and passes it to whoever needs it (the auth
// handlers, the middleware, later the WebSocket hub) instead of each reading the secret itself.
type Tokens struct {
	secret []byte
	now    func() time.Time // time.Now in production; tests replace it to move the clock
}

// NewTokens creates a Tokens using secret (config.JWTSecret, already checked to be ≥ 32 bytes).
func NewTokens(secret string) *Tokens {
	return &Tokens{secret: []byte(secret), now: time.Now}
}

// Issue returns a signed token for the user with the given ID.
func (t *Tokens) Issue(userID string) (string, error) {
	now := t.now()
	claims := jwt.RegisteredClaims{
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(tokenLifetime)),
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return signed, nil
}

// Verify checks tokenString and returns the user ID it was issued for.
// Every failure returns an error that matches ErrInvalidToken with errors.Is.
func (t *Tokens) Verify(tokenString string) (string, error) {
	var claims jwt.RegisteredClaims

	// The key function tells the library which key checks the signature. WithValidMethods
	// rejects any token whose header asks for a different algorithm (including "none"), which
	// stops an attacker from choosing how their own token gets checked.
	_, err := jwt.ParseWithClaims(tokenString, &claims,
		func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil {
		// %w keeps both errors matchable: errors.Is(err, ErrInvalidToken) is true, and the
		// library's reason (e.g. jwt.ErrTokenExpired) is still there for logs.
		return "", fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if claims.Subject == "" {
		return "", fmt.Errorf("%w: missing subject", ErrInvalidToken)
	}
	return claims.Subject, nil
}
