package quiz

import (
	"errors"
	"net/http"

	"quiz/internal/auth"
	"quiz/internal/httpx"
	"quiz/internal/validate"
)

// Handler serves the /api/quizzes endpoints (docs/rest-api.md → Quizzes). Every route must be
// wrapped in auth.Require.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// List handles GET /api/quizzes → 200 [summary].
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

// Create handles POST /api/quizzes → 201 quiz.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	var in Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	quiz, err := h.svc.Create(r.Context(), userID, in)
	if err != nil {
		writeQuizError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, quiz)
}

// Get handles GET /api/quizzes/{id} → 200 quiz.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	quizID, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}
	quiz, err := h.svc.Get(r.Context(), userID, quizID)
	if err != nil {
		writeQuizError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, quiz)
}

// Update handles PUT /api/quizzes/{id} → 200 quiz.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	quizID, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}
	var in Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	quiz, err := h.svc.Update(r.Context(), userID, quizID, in)
	if err != nil {
		writeQuizError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, quiz)
}

// Delete handles DELETE /api/quizzes/{id} → 204, no body.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	quizID, ok := httpx.PathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), userID, quizID); err != nil {
		writeQuizError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requireUser reads the user ID that auth.Require stored. A missing one means the route was
// registered without auth.Require: a wiring bug, reported as a 500.
func requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		httpx.WriteInternal(w, r, errors.New("quiz route registered without auth.Require"))
	}
	return userID, ok
}

// writeQuizError maps service errors to responses. Anything not recognised is a 500.
func writeQuizError(w http.ResponseWriter, r *http.Request, err error) {
	var v validate.Errors
	switch {
	case errors.As(err, &v):
		httpx.WriteValidation(w, v)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "Quiz not found")
	default:
		httpx.WriteInternal(w, r, err)
	}
}
