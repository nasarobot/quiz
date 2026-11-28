package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// decodeError parses an error response body written by WriteError / WriteValidation.
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorDetail {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not an error body: %v (%s)", err, rec.Body.String())
	}
	return body.Error
}

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusCreated, map[string]string{"status": "ok"})

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok"}` {
		t.Errorf("body = %s", got)
	}
}

func TestWriteErrorOmitsFields(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusNotFound, CodeNotFound, "Not found")

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "fields") {
		t.Errorf("fields should be omitted: %s", rec.Body.String())
	}
	if got := decodeError(t, rec); got.Code != CodeNotFound {
		t.Errorf("code = %q, want %q", got.Code, CodeNotFound)
	}
}

func TestWriteValidation(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteValidation(rec, map[string]string{"title": "required"})

	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", rec.Code)
	}
	got := decodeError(t, rec)
	if got.Code != CodeValidationFailed || got.Fields["title"] != "required" {
		t.Errorf("unexpected error body: %+v", got)
	}
}

func TestDecodeJSON(t *testing.T) {
	type target struct {
		Title string `json:"title"`
	}

	tests := []struct {
		name   string
		body   string
		wantOK bool
		want   string // expected Title when wantOK
	}{
		{name: "valid", body: `{"title":"Capitals"}`, wantOK: true, want: "Capitals"},
		{name: "unknown fields ignored", body: `{"title":"A","extra":1}`, wantOK: true, want: "A"},
		{name: "empty body", body: ``, wantOK: false},
		{name: "invalid json", body: `{"title":`, wantOK: false},
		{name: "wrong type", body: `{"title":5}`, wantOK: false},
		{name: "trailing data", body: `{"title":"A"}{"title":"B"}`, wantOK: false},
		{name: "too large", body: `{"title":"` + strings.Repeat("x", maxBodyBytes) + `"}`, wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			var dst target
			ok := DecodeJSON(rec, req, &dst)

			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v (response: %s)", ok, tt.wantOK, rec.Body.String())
			}
			if ok && dst.Title != tt.want {
				t.Errorf("Title = %q, want %q", dst.Title, tt.want)
			}
			if !ok {
				if rec.Code != http.StatusBadRequest {
					t.Errorf("status = %d, want 400", rec.Code)
				}
				if got := decodeError(t, rec); got.Code != CodeBadRequest {
					t.Errorf("code = %q, want %q", got.Code, CodeBadRequest)
				}
			}
		})
	}
}
