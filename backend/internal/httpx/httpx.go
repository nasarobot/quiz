// Package httpx holds small helpers shared by every REST handler: writing JSON responses,
// writing errors in the format defined in docs/rest-api.md, and reading JSON request bodies.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
)

// maxBodyBytes is the request body limit (docs/rest-api.md → Conventions).
const maxBodyBytes = 1 << 20 // 1 MB

// Error codes returned in the "code" field (docs/rest-api.md → Errors).
const (
	CodeBadRequest         = "bad_request"
	CodeUnauthorized       = "unauthorized"
	CodeInvalidCredentials = "invalid_credentials"
	CodeNotFound           = "not_found"
	CodeEmailTaken         = "email_taken"
	CodeInvalidState       = "invalid_state"
	CodeValidationFailed   = "validation_failed"
	CodeInternal           = "internal"
)

// errorBody is the JSON shape of every error response:
//
//	{"error": {"code": "...", "message": "...", "fields": {...}}}
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"` // omitted unless validation failed
}

// WriteJSON writes v as a JSON response with the given status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Once the status line is written it cannot be changed, so an encoding error here can only
	// be logged. It only happens if v contains something JSON can't represent (a programming bug)
	// or the client has already gone away.
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("httpx: write json response: %v", err)
	}
}

// WriteError writes an error response without field details.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

// WriteValidation writes a 422 validation_failed response listing the invalid fields,
// e.g. {"title": "required", "questions[2].options": "must have 2 to 4 items"}.
func WriteValidation(w http.ResponseWriter, fields map[string]string) {
	WriteJSON(w, http.StatusUnprocessableEntity, errorBody{Error: errorDetail{
		Code:    CodeValidationFailed,
		Message: "Invalid input",
		Fields:  fields,
	}})
}

// WriteInternal logs err and writes a generic 500. Details never reach the client.
func WriteInternal(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("internal error: %s %s: %v", r.Method, r.URL.Path, err)
	WriteError(w, http.StatusInternalServerError, CodeInternal, "Internal server error")
}

// PathID returns the path parameter name (e.g. "id" for the pattern "/api/quizzes/{id}") if it
// is a well-formed UUID. Otherwise it writes 404 not_found and returns false.
//
// Checking here matters because Postgres rejects a malformed uuid with an error (which would
// become a 500); to the client, an ID that can't exist is simply not found.
func PathID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	id := r.PathValue(name)
	if !isUUID(id) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "Not found")
		return "", false
	}
	return id, true
}

// isUUID reports whether s has the canonical UUID form xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
// (hex digits, either case).
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
			if !isHex {
				return false
			}
		}
	}
	return true
}

// DecodeJSON reads the request body (at most 1 MB) as JSON into dst.
//
// On failure it writes a 400 bad_request response itself and returns false, so a handler can do:
//
//	var req signupRequest
//	if !httpx.DecodeJSON(w, r, &req) {
//		return
//	}
//
// Unknown fields are ignored. A body containing more than one JSON value is rejected.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	// MaxBytesReader makes reading fail once the limit is exceeded, so a huge body can't exhaust
	// memory.
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)

	if err := dec.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body is too large")
		case errors.Is(err, io.EOF):
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body is empty")
		default:
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body is not valid JSON")
		}
		return false
	}

	// A second Decode must hit the end of the body; anything else means trailing data.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "Request body must be a single JSON value")
		return false
	}
	return true
}
