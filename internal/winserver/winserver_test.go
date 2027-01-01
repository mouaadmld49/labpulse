package winserver

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArchive(t *testing.T) {
	from := t.TempDir()
	big := make([]byte, 3*pieceSize+17)
	_, _ = rand.Read(big)
	if err := errors.Join(os.MkdirAll(filepath.Join(from, "caddy", "pki"), 0o700), os.WriteFile(filepath.Join(from, "database"), big, 0o600),
		os.WriteFile(filepath.Join(from, "caddy", "pki", "root.key"), []byte("TOP SECRET"), 0o600)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "a.backup")
	if err := WriteArchive(path, from, "abcd-1234"); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(dir, "out")
	if err := ReadArchive(path, to, " ABCD-1234 "); err != nil { // typed by a person
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(to, "database")); !bytes.Equal(got, big) {
		t.Error("the database changed")
	}
	if got, _ := os.ReadFile(filepath.Join(to, "caddy", "pki", "root.key")); string(got) != "TOP SECRET" {
		t.Error("the authority changed")
	}
	if err := ReadArchive(path, filepath.Join(dir, "wrong"), "abcd-1235"); !errors.Is(err, ErrBackup) {
		t.Errorf("wrong code: %v", err)
	}

	data, _ := os.ReadFile(path)
	if bytes.Contains(data, []byte("TOP SECRET")) {
		t.Error("readable secret")
	}
	head := len(backupMagic) + saltSize
	sealed := pieceSize + 16
	swapped := bytes.Clone(data)
	copy(swapped[head:], data[head+sealed:head+2*sealed])
	copy(swapped[head+sealed:], data[head:head+sealed])
	flipped := bytes.Clone(data)
	flipped[len(flipped)/2] ^= 1
	for name, bad := range map[string][]byte{
		"cut between two pieces": data[:head+2*sealed], "cut inside": data[:len(data)-5], "pieces swapped": swapped,
		"one bit": flipped, "only the head": data[:head], "another file": []byte("hello"), "longer": append(bytes.Clone(data), 1),
	} {
		p := filepath.Join(dir, "bad")
		if err := os.WriteFile(p, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ReadArchive(p, filepath.Join(dir, "bad-"+strings.ReplaceAll(name, " ", "-")), "abcd-1234"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDue(t *testing.T) {
	day := func(d, h, m int) time.Time { return time.Date(2027, 1, d, h, m, 0, 0, time.Local) }
	for _, tt := range []struct {
		now, last time.Time
		want      bool
	}{
		{day(10, 12, 29), day(9, 12, 30), false},
		{day(10, 12, 30), day(9, 12, 31), true},
		{day(10, 18, 0), day(10, 12, 31), false},
		{day(10, 8, 0), day(8, 12, 31), true}, // switched off yesterday
		{day(10, 8, 0), time.Time{}, true},
	} {
		if got := Due(tt.now, tt.last); got != tt.want {
			t.Errorf("%v after %v: %v", tt.now, tt.last, got)
		}
	}
}

func TestKeepTouchesOnlyOurFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"labpulse-2027-01-01-123000.backup", "labpulse-2027-01-03-123000.backup", "labpulse-2027-01-02-123000.backup", "photos.backup", "labpulse-notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Keep(dir, 2); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 4 {
		t.Errorf("left: %v", files)
	}
	if _, err := os.Stat(filepath.Join(dir, "labpulse-2027-01-01-123000.backup")); err == nil {
		t.Error("the oldest must go")
	}
}

func TestSettings(t *testing.T) {
	l := Layout{Programs: "p", Data: t.TempDir()}
	if _, err := l.Load(); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("got %v", err)
	}
	a, b := NewSettings("0.8.0", "192.168.1.10"), NewSettings("0.8.0", "192.168.1.10")
	if a.DBPassword == b.DBPassword || a.SecretKey == b.SecretKey || len(NewRecoveryCode()) != 29 {
		t.Error("weak secrets")
	}
	if err := l.Save(a); err != nil {
		t.Fatal(err)
	}
	if got, err := l.Load(); err != nil || got != a {
		t.Errorf("got %+v, %v", got, err)
	}
}
