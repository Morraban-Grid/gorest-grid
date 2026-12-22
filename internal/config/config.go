// Package config reads the service configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// Config holds the runtime settings.
type Config struct {
	DatabaseURL string
	APIKeys     string // hashed keys; parsed by the auth package
	HTTPAddr    string
	LogLevel    slog.Level
	// SweepInterval is how often expired holds are cleaned up.
	SweepInterval time.Duration
}

// Load builds a Config using getenv, which is usually os.Getenv.
// Errors never include the database URL because it may contain a password.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		DatabaseURL: getenv("GOREST_DATABASE_URL"),
		APIKeys:     getenv("GOREST_API_KEYS"),
		HTTPAddr:    getenv("GOREST_HTTP_ADDR"),
		LogLevel:    slog.LevelInfo,

		SweepInterval: time.Second,
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("GOREST_DATABASE_URL is required")
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = ":8080"
	}
	if interval := getenv("GOREST_SWEEP_INTERVAL"); interval != "" {
		value, err := time.ParseDuration(interval)
		if err != nil || value <= 0 {
			return Config{}, errors.New("GOREST_SWEEP_INTERVAL must be a positive duration such as 1s")
		}
		cfg.SweepInterval = value
	}
	if level := getenv("GOREST_LOG_LEVEL"); level != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(level)); err != nil {
			return Config{}, fmt.Errorf("GOREST_LOG_LEVEL: %w", err)
		}
	}
	return cfg, nil
}
