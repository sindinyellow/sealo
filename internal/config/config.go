package config

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Config holds runtime configuration for Sealo.
type Config struct {
	HTTPAddr       string
	DataDir        string
	DBDriver       string // "sqlite" or "postgres"
	DBDSN          string
	WAStoreDSN     string
	JWTSecret      string
	AllowedOrigins []string
}

// Load reads configuration from environment variables with zero-config defaults.
func Load() (*Config, error) {
	dataDir := getEnv("SEALO_DATA_DIR", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}

	dbDriver := strings.ToLower(getEnv("SEALO_DB_DRIVER", "sqlite"))
	defaultDSN := filepath.Join(dataDir, "sealo.db")
	dbDSN := getEnv("SEALO_DB_DSN", defaultDSN)
	waStoreDSN := getEnv("SEALO_WA_STORE_DSN", filepath.Join(dataDir, "wa_store.db"))

	jwtSecret, err := loadOrCreateJWTSecret(dataDir)
	if err != nil {
		return nil, err
	}

	return &Config{
		HTTPAddr:       getEnv("SEALO_HTTP_ADDR", ":8080"),
		DataDir:        dataDir,
		DBDriver:       dbDriver,
		DBDSN:          dbDSN,
		WAStoreDSN:     waStoreDSN,
		JWTSecret:      jwtSecret,
		AllowedOrigins: parseCSV(os.Getenv("SEALO_ALLOWED_ORIGINS")),
	}, nil
}

// IsOriginAllowed checks whether an HTTP/WebSocket Origin header is permitted.
// When allowedOrigins is empty, same-host origins and local loopback dev origins are allowed.
func IsOriginAllowed(origin string, reqHost string, allowedOrigins []string) bool {
	trimmedOrigin := strings.TrimSpace(origin)
	if trimmedOrigin == "" {
		return true
	}

	if len(allowedOrigins) > 0 {
		for _, entry := range allowedOrigins {
			e := strings.TrimSpace(entry)
			if e == "" {
				continue
			}
			if e == "*" || strings.EqualFold(trimmedOrigin, e) {
				return true
			}
		}
		return false
	}

	u, err := url.Parse(trimmedOrigin)
	if err != nil || u.Host == "" {
		return false
	}
	if reqHost != "" && strings.EqualFold(u.Host, strings.TrimSpace(reqHost)) {
		return true
	}
	hostname := strings.ToLower(u.Hostname())
	return hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1"
}

func parseCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func getEnv(key, fallback string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	return fallback
}

func loadOrCreateJWTSecret(dataDir string) (string, error) {
	if envSecret := strings.TrimSpace(os.Getenv("SEALO_JWT_SECRET")); envSecret != "" {
		return envSecret, nil
	}
	secretPath := filepath.Join(dataDir, ".jwt_secret")
	if raw, err := os.ReadFile(secretPath); err == nil {
		if s := strings.TrimSpace(string(raw)); len(s) >= 32 {
			return s, nil
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	secret := hex.EncodeToString(buf)
	if err := os.WriteFile(secretPath, []byte(secret), 0o600); err != nil {
		return "", err
	}
	return secret, nil
}
