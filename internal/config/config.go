// Package config загружает настройки приложения из переменных окружения.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ListenAddr     string
	DatabaseURL    string
	DataDir        string
	PublicBaseURL  string
	CookieSecure   bool
	MaxUploadBytes int64
	SessionTTL     time.Duration
	AdminUsername  string
	AdminPassword  string
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func Load() (*Config, error) {
	c := &Config{
		ListenAddr:    env("LISTEN_ADDR", ":8080"),
		DataDir:       env("DATA_DIR", "/data"),
		PublicBaseURL: strings.TrimRight(env("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		AdminUsername: env("ADMIN_USERNAME", ""),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
	}

	secure, err := strconv.ParseBool(env("COOKIE_SECURE", "false"))
	if err != nil {
		return nil, fmt.Errorf("COOKIE_SECURE: %w", err)
	}
	c.CookieSecure = secure

	mb, err := strconv.Atoi(env("MAX_UPLOAD_MB", "5"))
	if err != nil || mb < 1 || mb > 50 {
		return nil, fmt.Errorf("MAX_UPLOAD_MB: ожидается число от 1 до 50")
	}
	c.MaxUploadBytes = int64(mb) << 20

	hours, err := strconv.Atoi(env("SESSION_TTL_HOURS", "12"))
	if err != nil || hours < 1 || hours > 720 {
		return nil, fmt.Errorf("SESSION_TTL_HOURS: ожидается число от 1 до 720")
	}
	c.SessionTTL = time.Duration(hours) * time.Hour

	c.DatabaseURL = os.Getenv("DATABASE_URL")
	if c.DatabaseURL == "" {
		pw := os.Getenv("POSTGRES_PASSWORD")
		if pw == "" {
			return nil, fmt.Errorf("задайте DATABASE_URL или POSTGRES_PASSWORD")
		}
		u := url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(env("POSTGRES_USER", "qrevac"), pw),
			Host:     env("POSTGRES_HOST", "postgres") + ":" + env("POSTGRES_PORT", "5432"),
			Path:     "/" + env("POSTGRES_DB", "qrevac"),
			RawQuery: "sslmode=" + env("POSTGRES_SSLMODE", "disable"),
		}
		c.DatabaseURL = u.String()
	}
	return c, nil
}
