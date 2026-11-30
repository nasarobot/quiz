// Package config reads the server's settings from environment variables.
//
// Docker puts the variables from backend/.env into the environment (--env-file, or env_file in
// docker-compose.yml), so this package only reads them; it does not load any file itself.
package config

import (
	"errors"
	"fmt"
	"os"
)

// minJWTSecretBytes is the minimum length of JWT_SECRET (see docs/rest-api.md).
const minJWTSecretBytes = 32

// Config holds every setting the server needs.
type Config struct {
	DatabaseURL string // Supabase session pooler URL
	JWTSecret   string // HS256 signing key for host tokens
	Port        string // HTTP port, default "8080"
	StaticDir   string // optional: built frontend to serve (single-service deploys); empty = API only
}

// Load reads and validates the configuration.
//
// It reports every problem at once (errors.Join), so a misconfigured .env can be fixed in one go.
func Load() (Config, error) {
	cfg := Config{
		DatabaseURL: os.Getenv("DATABASE_URL"),
		JWTSecret:   os.Getenv("JWT_SECRET"),
		Port:        os.Getenv("PORT"),
		StaticDir:   os.Getenv("STATIC_DIR"),
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}

	var problems []error
	if cfg.DatabaseURL == "" {
		problems = append(problems, errors.New("DATABASE_URL is not set"))
	}
	if len(cfg.JWTSecret) < minJWTSecretBytes {
		problems = append(problems, fmt.Errorf("JWT_SECRET must be at least %d bytes", minJWTSecretBytes))
	}

	// errors.Join returns nil when the slice is empty.
	if err := errors.Join(problems...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
