package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupState(t *testing.T) {
	now := time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "backup.json")
	if got := backupState("", now); got != "none" {
		t.Errorf("no backups here: %s", got)
	}
	if got := backupState(path, now); got != "late" {
		t.Errorf("never made: %s", got)
	}
	for content, want := range map[string]string{
		`{"ok":true,"at":"2027-01-11T02:30:00Z"}`:  "ok",
		`{"ok":true,"at":"2027-01-08T08:59:00Z"}`:  "late",
		`{"ok":false,"at":"2027-01-11T02:30:00Z"}`: "failed",
		`{"ok":tr`: "failed",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := backupState(path, now); got != want {
			t.Errorf("%s: got %s, want %s", content, got, want)
		}
	}
}
