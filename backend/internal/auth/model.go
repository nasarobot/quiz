package auth

import (
	"sort"
	"strings"
)

// User is a host account as the API shows it. The password hash is deliberately not a field
// here, so it can never be written into a response by accident.
type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// ValidationError lists invalid input fields and why, e.g. {"email": "must contain @"}.
// The handler turns it into a 422 validation_failed response.
//
// It is a map type with an Error method, which is all Go needs to treat it as an error: any type
// with an `Error() string` method satisfies the built-in error interface.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys) // map order is random in Go; sort so the message is stable
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + v[k]
	}
	return "invalid input: " + strings.Join(parts, ", ")
}
