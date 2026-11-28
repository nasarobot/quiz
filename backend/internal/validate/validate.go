// Package validate holds the error type every feature's service returns for invalid input.
// Handlers turn it into a 422 validation_failed response (httpx.WriteValidation).
//
// It lives in its own small package, rather than in httpx, so services don't depend on HTTP code.
package validate

import (
	"sort"
	"strings"
)

// Errors lists invalid input fields and why, e.g. {"title": "required",
// "questions[2].options": "must have 2 to 4 items"}.
//
// It is a map type with an Error method, which is all Go needs to treat it as an error: any type
// with an `Error() string` method satisfies the built-in error interface.
type Errors map[string]string

func (e Errors) Error() string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys) // map order is random in Go; sort so the message is stable
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + e[k]
	}
	return "invalid input: " + strings.Join(parts, ", ")
}
