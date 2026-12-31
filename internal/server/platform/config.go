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
	// PublicURL is the address that agents use. Only printed in instructions.
	PublicURL string
	// CAURL is where Caddy gives its own certificate authority. Empty when the
	// certificate comes from a public authority.
	CAURL string
	// QRURL is the address printed in the QR codes.
	QRURL string
	// Typst is the program that makes the PDF files.
	Typst string
	// UpdatesDir holds the signed agents. Empty means no updates.
	UpdatesDir string
	// BackupStatus is the file written after each backup. Empty when the
	// installation makes none, as on a developer's computer.
	BackupStatus string
}

// LoadConfig reads and checks the configuration.
func LoadConfig() (Config, error) {
	c := Config{
		DatabaseURL: os.Getenv("LABPULSE_DATABASE_URL"),
		ListenAddr:  os.Getenv("LABPULSE_LISTEN"),
		TrustProxy:  strings.EqualFold(os.Getenv("LABPULSE_TRUST_PROXY"), "true"),
		PublicURL:   os.Getenv("LABPULSE_PUBLIC_URL"),
		CAURL:       os.Getenv("LABPULSE_CA_URL"),
		QRURL:       strings.TrimRight(os.Getenv("LABPULSE_QR_URL"), "/"),
	}
	c.UpdatesDir = os.Getenv("LABPULSE_UPDATES_DIR")
	c.BackupStatus = os.Getenv("LABPULSE_BACKUP_STATUS")
	if c.Typst = os.Getenv("LABPULSE_TYPST"); c.Typst == "" {
		c.Typst = "typst"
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
