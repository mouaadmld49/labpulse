// Package winserver installs and runs the LabPulse server on Windows, without
// Docker: PostgreSQL is one service, LabPulse is another. This file and the ones
// without _windows in their name do not depend on the system.
package winserver

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Ports used inside this computer only.
const (
	DatabasePort = 54329
	ServerPort   = 8180
	caPort       = 2080
)

// Settings is the file settings.json, readable by administrators and the service.
type Settings struct {
	Version    string `json:"version"`
	Host       string `json:"host"`
	DBPassword string `json:"dbPassword"`
	SecretKey  string `json:"secretKey"`
	// BackupDir is on another disk. Empty until one is chosen.
	BackupDir string `json:"backupDir"`
}

// Layout tells where everything is.
type Layout struct {
	Programs string // C:\Program Files\LabPulse Server
	Data     string // C:\ProgramData\LabPulse Server
}

// Program returns the path of an installed program.
func (l Layout) Program(name string) string { return filepath.Join(l.Programs, name) }

// Postgres returns the path of a program of PostgreSQL.
func (l Layout) Postgres(name string) string { return filepath.Join(l.Programs, "pgsql", "bin", name) }

// File returns the path of a data file.
func (l Layout) File(name string) string { return filepath.Join(l.Data, name) }

const (
	settingsFile = "settings.json"
	// RecoveryFile holds the code that opens the backups.
	RecoveryFile = "recovery-code.txt"
	statusFile   = "backup.json"
)

// ErrNotInstalled tells that this computer has no LabPulse server.
var ErrNotInstalled = errors.New("LabPulse n'est pas installé sur ce PC")

// Load reads the settings.
func (l Layout) Load() (Settings, error) {
	var s Settings
	data, err := os.ReadFile(l.File(settingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, ErrNotInstalled
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(data, &s)
}

// Save writes the settings beside the old ones, then replaces them.
func (l Layout) Save(s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ") //nolint:gosec // in a folder closed to users.
	if err != nil {
		return err
	}
	tmp := l.File(settingsFile + ".new")
	return errors.Join(os.WriteFile(tmp, data, 0o600), os.Rename(tmp, l.File(settingsFile)))
}

// NewSettings draws the secrets.
func NewSettings(version, host string) Settings {
	password, key := make([]byte, 24), make([]byte, 32)
	_, _ = rand.Read(password) // never fails
	_, _ = rand.Read(key)
	return Settings{Version: version, Host: host, DBPassword: hex.EncodeToString(password), SecretKey: base64.StdEncoding.EncodeToString(key)}
}

// NewRecoveryCode returns 96 random bits, easy to copy on paper.
func NewRecoveryCode() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	text := hex.EncodeToString(b)
	var parts []string
	for i := 0; i < len(text); i += 4 {
		parts = append(parts, text[i:i+4])
	}
	return strings.Join(parts, "-")
}

// ServerEnv is the configuration of server.exe.
func (l Layout) ServerEnv(s Settings) []string {
	return []string{
		fmt.Sprintf("LABPULSE_DATABASE_URL=postgres://labpulse:%s@127.0.0.1:%d/labpulse?sslmode=disable", s.DBPassword, DatabasePort),
		"LABPULSE_SECRET_KEY=" + s.SecretKey,
		fmt.Sprintf("LABPULSE_LISTEN=127.0.0.1:%d", ServerPort),
		"LABPULSE_TRUST_PROXY=true",
		"LABPULSE_PUBLIC_URL=https://" + s.Host,
		"LABPULSE_QR_URL=http://" + s.Host,
		fmt.Sprintf("LABPULSE_CA_URL=http://127.0.0.1:%d/ca.crt", caPort),
		"LABPULSE_TYPST=" + l.Program("typst.exe"),
		"LABPULSE_UPDATES_DIR=" + l.File("updates"),
		"LABPULSE_BACKUP_STATUS=" + l.File(statusFile),
		"LABPULSE_STOP_WITH_STDIN=true",
	}
}

// CaddyEnv is the configuration of caddy.exe, which reads the same Caddyfile as
// under Linux.
func (l Layout) CaddyEnv(s Settings) []string {
	slash := func(p string) string { return strings.ReplaceAll(p, `\`, "/") }
	return []string{
		"LABPULSE_HOST=" + s.Host,
		fmt.Sprintf("LABPULSE_UPSTREAM=127.0.0.1:%d", ServerPort),
		fmt.Sprintf("LABPULSE_CA_SITE=http://127.0.0.1:%d", caPort),
		"LABPULSE_QR_SITE=http://:80",
		"LABPULSE_WWW=" + slash(l.Program("www")),
		"LABPULSE_PKI=" + slash(l.File("caddy/pki/authorities/local")),
		"XDG_DATA_HOME=" + l.Data,
		"XDG_CONFIG_HOME=" + l.File("caddy"),
	}
}
