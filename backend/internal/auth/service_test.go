package auth

import (
	"strings"
	"testing"
)

// These tests cover the input rules only. The database parts of Service are checked by running
// the server against Supabase (see the curl checks in the commit discussion), not by unit tests.

func TestNormalizeEmail(t *testing.T) {
	if got := normalizeEmail("  Host@Example.COM \n"); got != "host@example.com" {
		t.Errorf("normalizeEmail = %q, want host@example.com", got)
	}
}

func TestValidateSignup(t *testing.T) {
	longEmail := strings.Repeat("a", maxEmailChars-len("@x.io")+1) + "@x.io" // 255 chars

	tests := []struct {
		name       string
		email      string
		password   string
		wantFields []string // fields expected in the error; none means valid
	}{
		{"valid", "host@example.com", "correct horse", nil},
		{"exactly 8 bytes", "host@example.com", "12345678", nil},
		{"exactly 72 bytes", "host@example.com", strings.Repeat("x", 72), nil},
		{"both missing", "", "", []string{"email", "password"}},
		{"no @", "host.example.com", "correct horse", []string{"email"}},
		{"email too long", longEmail, "correct horse", []string{"email"}},
		{"password too short", "host@example.com", "1234567", []string{"password"}},
		{"password too long", "host@example.com", strings.Repeat("x", 73), []string{"password"}},
		// "é" is 2 bytes in UTF-8, so 37 of them is 74 bytes even though it is 37 characters.
		{"multibyte password over 72 bytes", "host@example.com", strings.Repeat("é", 37), []string{"password"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := validateSignup(tt.email, tt.password)
			if len(v) != len(tt.wantFields) {
				t.Fatalf("got %v, want errors for %v", v, tt.wantFields)
			}
			for _, f := range tt.wantFields {
				if _, ok := v[f]; !ok {
					t.Errorf("missing error for %q in %v", f, v)
				}
			}
		})
	}
}

func TestValidateLogin(t *testing.T) {
	if v := validateLogin("host@example.com", "x"); len(v) != 0 {
		t.Errorf("short password should not be a login validation error: %v", v)
	}
	if v := validateLogin("", ""); len(v) != 2 {
		t.Errorf("want email and password required, got %v", v)
	}
}

func TestValidationErrorMessageIsSorted(t *testing.T) {
	v := ValidationError{"password": "required", "email": "required"}
	if got := v.Error(); got != "invalid input: email: required, password: required" {
		t.Errorf("Error() = %q", got)
	}
}
