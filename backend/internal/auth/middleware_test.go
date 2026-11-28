package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// protected is a handler that records whether it ran and which user ID it saw.
type protected struct {
	called bool
	userID string
}

func (p *protected) serve(w http.ResponseWriter, r *http.Request) {
	p.called = true
	p.userID, _ = UserID(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func TestRequireAcceptsValidToken(t *testing.T) {
	tk := NewTokens(testSecret)
	token, err := tk.Issue(testUserID)
	if err != nil {
		t.Fatal(err)
	}

	for _, header := range []string{"Bearer " + token, "bearer " + token} {
		var p protected
		req := httptest.NewRequest(http.MethodGet, "/api/quizzes", nil)
		req.Header.Set("Authorization", header)
		rec := httptest.NewRecorder()

		Require(tk, p.serve)(rec, req)

		if !p.called || rec.Code != http.StatusNoContent {
			t.Fatalf("%q: called = %v, status = %d; want handler to run", header[:6], p.called, rec.Code)
		}
		if p.userID != testUserID {
			t.Errorf("user ID in context = %q, want %q", p.userID, testUserID)
		}
	}
}

func TestRequireRejects(t *testing.T) {
	tk := NewTokens(testSecret)
	valid, err := tk.Issue(testUserID)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := tokensAt(time.Now().Add(-2 * tokenLifetime)).Issue(testUserID)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		header string // "" means no Authorization header at all
	}{
		{"no header", ""},
		{"scheme only", "Bearer"},
		{"scheme and blank token", "Bearer   "},
		{"wrong scheme", "Basic " + valid},
		{"token without scheme", valid},
		{"invalid token", "Bearer not.a.jwt"},
		{"expired token", "Bearer " + expired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p protected
			req := httptest.NewRequest(http.MethodGet, "/api/quizzes", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()

			Require(tk, p.serve)(rec, req)

			if p.called {
				t.Error("protected handler must not run")
			}
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", rec.Code)
			}
			if rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Error("missing WWW-Authenticate: Bearer header")
			}
			if !strings.Contains(rec.Body.String(), `"unauthorized"`) {
				t.Errorf("body = %s, want code unauthorized", rec.Body.String())
			}
		})
	}
}

func TestUserIDMissing(t *testing.T) {
	if id, ok := UserID(context.Background()); ok || id != "" {
		t.Errorf("UserID on a bare context = (%q, %v), want (\"\", false)", id, ok)
	}
}
