package platform

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config is read from environment variables.
type Config struct {
	DatabaseURL string
	ListenAddr  string
	// SecretKey encrypts TOTP secrets at rest (32 bytes).
	SecretKey []byte
	// TrustProxy reads the client address from X-Forwarded-For. Only safe when
	// the server can be reached solely through Caddy.
	TrustProxy bool
}

// LoadConfig reads and checks the configuration.
func LoadConfig() (Config, error) {
	c := Config{
		DatabaseURL: os.Getenv("LABPULSE_DATABASE_URL"),
		ListenAddr:  os.Getenv("LABPULSE_LISTEN"),
		TrustProxy:  strings.EqualFold(os.Getenv("LABPULSE_TRUST_PROXY"), "true"),
	}
	if c.ListenAddr == "" {
		c.ListenAddr = "127.0.0.1:8080"
	}
	if c.DatabaseURL == "" {
		return c, errors.New("LABPULSE_DATABASE_URL is required")
	}
	key, err := base64.StdEncoding.DecodeString(os.Getenv("LABPULSE_SECRET_KEY"))
	if err != nil || len(key) != 32 {
		return c, fmt.Errorf("LABPULSE_SECRET_KEY must be 32 bytes encoded in base64")
	}
	c.SecretKey = key
	return c, nil
}
