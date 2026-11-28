package session

import (
	"errors"
	"net/http"

	"quiz/internal/auth"
	"quiz/internal/httpx"
	"quiz/internal/validate"
)

// Handler serves the session REST endpoints (docs/rest-api.md → Sessions). Every route must be
// wrapped in auth.Require. Live play goes over WebSocket, not through here.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Create handles POST /api/quizzes/{id}/sessions → 201 {id, room_code, status}.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	quizID, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}
	created, err := h.svc.Create(r.Context(), userID, quizID)
	if err != nil {
		writeSessionError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

// List handles GET /api/sessions → 200 [summary].
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	list, err := h.svc.List(r.Context(), userID)
	if err != nil {
		httpx.WriteInternal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

// Get handles GET /api/sessions/{id} → 200 detail.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	sessionID, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}
	detail, err := h.svc.Get(r.Context(), userID, sessionID)
	if err != nil {
		writeSessionError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

// Invalidate handles POST /api/sessions/{id}/questions/{question_id}/invalidate → 200 detail.
func (h *Handler) Invalidate(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	sessionID, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}
	questionID, ok := httpx.PathID(w, r, "question_id")
	if !ok {
		return
	}
	detail, err := h.svc.Invalidate(r.Context(), userID, sessionID, questionID)
	if err != nil {
		writeSessionError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

// requireUser reads the user ID that auth.Require stored; missing means a wiring bug.
func requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		httpx.WriteInternal(w, r, errors.New("session route registered without auth.Require"))
	}
	return userID, ok
}

// writeSessionError maps service errors to responses. Anything not recognised is a 500.
func writeSessionError(w http.ResponseWriter, r *http.Request, err error) {
	var v validate.Errors
	switch {
	case errors.As(err, &v):
		httpx.WriteValidation(w, v)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "Not found")
	case errors.Is(err, ErrInvalidState):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeInvalidState,
			"Only a completed question of an ended session can be invalidated")
	default:
		httpx.WriteInternal(w, r, err)
	}
}
