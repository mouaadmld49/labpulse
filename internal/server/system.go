package server

import (
	"encoding/json"
	"net/http"
	"os"
	"time"

	"labpulse/internal/server/platform"
)

// Version is set at build time.
var Version = "dev"

// backupStatus is written by deploy/server/labpulse after each backup.
type backupStatus struct {
	OK bool      `json:"ok"`
	At time.Time `json:"at"`
}

// lateBackup leaves room for a weekend with the server off.
const lateBackup = 3 * 24 * time.Hour

// backupState turns the file into one word. A backup that silently stopped is
// worse than none, because everybody counts on it.
func backupState(path string, now time.Time) string {
	if path == "" {
		return "none"
	}
	data, err := os.ReadFile(path) //nolint:gosec // chosen by the installation.
	if err != nil {
		return "late" // never made
	}
	var s backupStatus
	switch err := json.Unmarshal(data, &s); {
	case err != nil, !s.OK:
		return "failed"
	case now.Sub(s.At) > lateBackup:
		return "late"
	default:
		return "ok"
	}
}

func systemStatus(path string, clock platform.Clock) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		platform.WriteJSON(w, http.StatusOK, map[string]string{"version": Version, "backup": backupState(path, clock.Now())})
	}
}
