package auth

import (
	"context"
	"net/http"
	"strings"

	"quiz/internal/httpx"
)

// contextKey is a private type for request-context keys. Because no other package can name this
// type, no other package can read or overwrite the value by accident, even with the same string.
type contextKey struct{}

// userIDKey is the context key under which Require stores the authenticated user's ID.
var userIDKey = contextKey{}

// Require wraps a handler so it only runs for requests with a valid host JWT in the
// "Authorization: Bearer <token>" header (docs/rest-api.md → Authentication).
//
// Without a valid token it writes 401 unauthorized and next never runs. With one, it stores the
// user ID in the request context and calls next. Wiring in main looks like:
//
//	mux.HandleFunc("GET /api/quizzes", auth.Require(tokens, quizHandler.List))
//
// Middleware in Go is just this pattern: a function that takes a handler and returns a new
// handler that does something before (or after) calling the original.
func Require(tokens *Tokens, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			unauthorized(w)
			return
		}
		userID, err := tokens.Verify(token)
		if err != nil {
			// Not logged: bad and expired tokens are routine, and the token itself must never
			// end up in logs.
			unauthorized(w)
			return
		}

		// Contexts are immutable: WithValue returns a new context containing the old one plus
		// the value, and r.WithContext returns a copy of the request that carries it.
		ctx := context.WithValue(r.Context(), userIDKey, userID)
		next(w, r.WithContext(ctx))
	}
}

// UserID returns the authenticated user's ID stored by Require. ok is false only if the handler
// was registered without Require, which is a wiring bug.
func UserID(ctx context.Context) (userID string, ok bool) {
	// The ".(string)" is a type assertion: Value returns `any`, and this checks it holds a
	// string. The two-value form returns ok = false instead of panicking when it doesn't.
	userID, ok = ctx.Value(userIDKey).(string)
	return userID, ok
}

// bearerToken extracts the token from an "Authorization: Bearer <token>" header.
func bearerToken(r *http.Request) (string, bool) {
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	// The scheme name is case-insensitive (RFC 9110), so "bearer" is accepted too.
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func unauthorized(w http.ResponseWriter) {
	// Tells the client which authentication scheme this endpoint expects.
	w.Header().Set("WWW-Authenticate", "Bearer")
	httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "Missing, invalid or expired token")
}
