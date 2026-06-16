// Package config loads server configuration from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port                string
	DatabaseURL         string
	JWTSecret           string
	AdminEmail          string
	AdminPassword       string
	SeedDemo            bool
	MediaMTXAPIURL      string
	MediaMTXPlaybackURL string
	OutputAgentToken    string
	RecordingsDir       string

	// Production hardening.
	LoginRateMax    int           // max login attempts per IP per window (0 = disabled)
	LoginRateWindow time.Duration // sliding window for the login rate limit
	RetentionDays   int           // auto-delete recordings older than N days (0 = disabled)
}

func Load() (Config, error) {
	c := Config{
		Port:                getenv("PORT", "8080"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		JWTSecret:           getenv("JWT_SECRET", "dev-insecure-secret-change-me"),
		AdminEmail:          getenv("ADMIN_EMAIL", "admin@rts.ch"),
		AdminPassword:       getenv("ADMIN_PASSWORD", "admin123"),
		SeedDemo:            getenv("SEED_DEMO_REPORTER", "true") == "true",
		MediaMTXAPIURL:      getenv("MEDIAMTX_API_URL", "http://mediamtx:9997"),
		MediaMTXPlaybackURL: getenv("MEDIAMTX_PLAYBACK_URL", "http://mediamtx:9996"),
		OutputAgentToken:    getenv("OUTPUT_AGENT_TOKEN", "rts-playout-secret"),
		RecordingsDir:       getenv("RECORDINGS_DIR", "/recordings"),
		LoginRateMax:        getenvInt("LOGIN_RATE_MAX", 10),
		LoginRateWindow:     time.Duration(getenvInt("LOGIN_RATE_WINDOW_SEC", 60)) * time.Second,
		RetentionDays:       getenvInt("RECORDINGS_RETENTION_DAYS", 0),
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL est requis")
	}
	return c, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getenvInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
