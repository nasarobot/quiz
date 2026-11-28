package auth

import (
	"errors"
	"net/http"

	"quiz/internal/httpx"
	"quiz/internal/validate"
)

// Handler serves the /api/auth endpoints (docs/rest-api.md → Auth). Each method only parses the
// request, calls the service, and turns the result or error into a response.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

// Signup handles POST /api/auth/signup → 201 {token, user}.
func (h *Handler) Signup(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}

	user, token, err := h.svc.Signup(r.Context(), req.Email, req.Password)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, authResponse{Token: token, User: user})
}

// Login handles POST /api/auth/login → 200 {token, user}.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}

	user, token, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, authResponse{Token: token, User: user})
}

// Me handles GET /api/auth/me → 200 {id, email}. Must be wrapped in Require.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserID(r.Context())
	if !ok {
		httpx.WriteInternal(w, r, errors.New("auth.Me registered without auth.Require"))
		return
	}

	user, err := h.svc.User(r.Context(), userID)
	if errors.Is(err, ErrUserNotFound) {
		// The token is validly signed but its user no longer exists: treat it as a bad token,
		// so the frontend logs out.
		unauthorized(w)
		return
	}
	if err != nil {
		httpx.WriteInternal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, user)
}

// writeAuthError maps service errors to responses. Anything not recognised is a 500.
func writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	// errors.As checks whether err (or anything it wraps) is a validate.Errors, and if so
	// copies it into v.
	var v validate.Errors
	switch {
	case errors.As(err, &v):
		httpx.WriteValidation(w, v)
	case errors.Is(err, ErrEmailTaken):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeEmailTaken, "Email is already registered")
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeInvalidCredentials, "Invalid email or password")
	default:
		httpx.WriteInternal(w, r, err)
	}
}
