package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quiz/internal/db"
	"quiz/internal/validate"
)

const maxEmailChars = 254

// Errors the handler maps to specific responses. Declaring them as package-level values lets
// callers compare with errors.Is, even after they have been wrapped.
var (
	ErrEmailTaken         = errors.New("email already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrUserNotFound       = errors.New("user not found")
)

// Service holds the signup / login / current-user logic and its database access.
type Service struct {
	pool   *pgxpool.Pool
	tokens *Tokens

	// dummyHash is checked against when a login email does not exist, so an unknown email takes
	// as long to reject as a wrong password. Otherwise response time would reveal which emails
	// have accounts.
	dummyHash string
}

// NewService creates the auth service. It hashes a throwaway password once (about 50 ms) to
// get dummyHash.
func NewService(pool *pgxpool.Pool, tokens *Tokens) (*Service, error) {
	dummy, err := HashPassword("dummy password for timing")
	if err != nil {
		return nil, err
	}
	return &Service{pool: pool, tokens: tokens, dummyHash: dummy}, nil
}

// Signup creates a user and returns it with a fresh token.
//
// Errors: validate.Errors, ErrEmailTaken, or an unexpected (internal) error.
func (s *Service) Signup(ctx context.Context, email, password string) (User, string, error) {
	email = normalizeEmail(email)
	if v := validateSignup(email, password); len(v) > 0 {
		return User{}, "", v
	}

	// Hashing is slow on purpose and doesn't touch the database, so it happens once, outside
	// the retry loop.
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, "", err
	}

	user := User{Email: email}
	err = db.WithRetry(ctx, func(ctx context.Context) error {
		// QueryRow runs the insert; Scan copies the RETURNING column into user.ID.
		return s.pool.QueryRow(ctx,
			`insert into users (email, password_hash) values ($1, $2) returning id`,
			email, hash,
		).Scan(&user.ID)
	})
	if db.IsUniqueViolation(err, "users_email_key") {
		return User{}, "", ErrEmailTaken
	}
	if err != nil {
		return User{}, "", fmt.Errorf("insert user: %w", err)
	}

	return s.withToken(user)
}

// Login checks the email and password and returns the user with a fresh token.
//
// Errors: validate.Errors, ErrInvalidCredentials (same error for an unknown email and a wrong
// password), or an unexpected (internal) error.
func (s *Service) Login(ctx context.Context, email, password string) (User, string, error) {
	email = normalizeEmail(email)
	if v := validateLogin(email, password); len(v) > 0 {
		return User{}, "", v
	}

	user := User{Email: email}
	var hash string
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		return s.pool.QueryRow(ctx,
			`select id, password_hash from users where email = $1`, email,
		).Scan(&user.ID, &hash)
	})
	unknownEmail := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !unknownEmail {
		return User{}, "", fmt.Errorf("select user: %w", err)
	}
	if unknownEmail {
		hash = s.dummyHash // still do the slow comparison; see dummyHash
	}

	ok, err := CheckPassword(hash, password)
	if err != nil {
		return User{}, "", err
	}
	if !ok || unknownEmail {
		return User{}, "", ErrInvalidCredentials
	}

	return s.withToken(user)
}

// User returns the user with the given ID, or ErrUserNotFound.
func (s *Service) User(ctx context.Context, id string) (User, error) {
	var user User
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		return s.pool.QueryRow(ctx,
			`select id, email from users where id = $1`, id,
		).Scan(&user.ID, &user.Email)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("select user: %w", err)
	}
	return user, nil
}

func (s *Service) withToken(user User) (User, string, error) {
	token, err := s.tokens.Issue(user.ID)
	if err != nil {
		return User{}, "", err
	}
	return user, token, nil
}

// normalizeEmail trims spaces and lowercases, so "  Host@Example.com " and "host@example.com"
// are the same account (docs/rest-api.md → signup).
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// validateSignup checks an already-normalized email and the password. An empty result means
// valid. Lengths: email in characters, password in bytes (bcrypt's limit is in bytes).
func validateSignup(email, password string) validate.Errors {
	v := validate.Errors{}
	switch {
	case email == "":
		v["email"] = "required"
	case !strings.Contains(email, "@"):
		v["email"] = "must contain @"
	case utf8.RuneCountInString(email) > maxEmailChars:
		v["email"] = fmt.Sprintf("must be at most %d characters", maxEmailChars)
	}
	switch {
	case password == "":
		v["password"] = "required"
	case len(password) < minPasswordBytes || len(password) > maxPasswordBytes:
		v["password"] = fmt.Sprintf("must be %d to %d bytes", minPasswordBytes, maxPasswordBytes)
	}
	return v
}

// validateLogin only checks that both fields are present. Length rules are not applied: a
// password that could never have been registered simply fails as invalid credentials.
func validateLogin(email, password string) validate.Errors {
	v := validate.Errors{}
	if email == "" {
		v["email"] = "required"
	}
	if password == "" {
		v["password"] = "required"
	}
	return v
}
