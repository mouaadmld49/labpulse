package winserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Status is read by the server, which warns the administrator.
type Status struct {
	OK bool      `json:"ok"`
	At time.Time `json:"at"`
	// Message explains a failure, or gives the file.
	Message string `json:"message"`
}

// Status returns the result of the last backup.
func (l Layout) Status() Status {
	var s Status
	if data, err := os.ReadFile(l.File(statusFile)); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// SetStatus remembers the result of a backup.
func (l Layout) SetStatus(s Status) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(l.File(statusFile), data, 0o600)
}

// Due tells whether the daily backup must be made now: after 12:30, because many
// servers are switched off at night, or as soon as possible when a day was missed.
func Due(now, last time.Time) bool {
	at := time.Date(now.Year(), now.Month(), now.Day(), 12, 30, 0, 0, now.Location())
	if now.Before(at) {
		at = at.AddDate(0, 0, -1)
	}
	return last.Before(at)
}

const backupPattern = "labpulse-????-??-??-??????.backup"

// BackupName is the name of a new backup.
func BackupName(at time.Time) string { return "labpulse-" + at.Format("2006-01-02-150405") + ".backup" }

// Keep removes our oldest backups; dates sort by name.
func Keep(folder string, count int) error {
	files, err := filepath.Glob(filepath.Join(folder, backupPattern))
	if err != nil {
		return err
	}
	slices.Sort(files)
	for _, f := range files[:max(0, len(files)-count)] {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	return nil
}
