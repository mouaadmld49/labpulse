package winserver

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc/mgr"
)

var errNoDisk = errors.New("aucun disque externe n'est choisi pour les sauvegardes. Une copie reste sur ce PC seulement")

// Backup asks the service for a backup, and waits for it. The service does the
// work: what it can write at noon is then really tested.
func (l Layout) Backup() error {
	before := l.Status().At
	missing, err := withService(serverService, func(_ *mgr.Mgr, s *mgr.Service) error {
		_, err := s.Control(backupNow)
		return err
	})
	if missing {
		return ErrNotInstalled
	}
	if err != nil {
		return fmt.Errorf("le service LabPulse est arrêté : %w", err)
	}
	for end := time.Now().Add(30 * time.Minute); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		if s := l.Status(); s.At.After(before) {
			if !s.OK {
				return errors.New(s.Message)
			}
			return nil
		}
	}
	return errTimeout
}

func (l Layout) makeBackup(now time.Time) (string, error) {
	s, err := l.Load()
	if err != nil {
		return "", err
	}
	code, err := os.ReadFile(l.File(RecoveryFile))
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(l.File("tmp"), "backup")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(work) }()
	if _, err := call(l.dbEnv(s), l.Postgres("pg_dump.exe"), "-Fc", "-f", filepath.Join(work, "database"), "labpulse"); err != nil {
		return "", err
	}
	// Without its authority, every agent would have to be installed again.
	if err := errors.Join(CopyDir(l.File(`caddy\pki`), filepath.Join(work, "pki")), CopyFile(l.File(settingsFile), filepath.Join(work, settingsFile))); err != nil {
		return "", err
	}
	local := filepath.Join(l.File("backups"), BackupName(now))
	if err := WriteArchive(local, work, string(code)); err != nil {
		return "", err
	}
	if err := Keep(l.File("backups"), 7); err != nil {
		return "", err
	}
	if s.BackupDir == "" {
		return "", errNoDisk
	}
	if _, err := os.Stat(s.BackupDir); err != nil {
		return "", errors.New("le disque externe des sauvegardes n'est pas branché. Une copie reste sur ce PC seulement")
	}
	final := filepath.Join(s.BackupDir, filepath.Base(local))
	part := final + ".part"
	if err := CopyFile(local, part); err != nil {
		return "", fmt.Errorf("le disque externe refuse la copie : %w", err)
	}
	a, err1 := sum(local)
	b, err2 := sum(part)
	if err := errors.Join(err1, err2); err != nil {
		return "", err
	}
	if a != b {
		return "", errors.New("la copie sur le disque externe est abîmée")
	}
	return final, errors.Join(os.Rename(part, final), Keep(s.BackupDir, 30))
}

func sum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return string(h.Sum(nil)), err
}

// UseDisk chooses the disk of the backups, and makes the first one. Its other
// files are not touched.
func (l Layout) UseDisk(letter string) error {
	letter = strings.ToUpper(strings.TrimRight(letter, `\`))
	if len(letter) != 2 || letter[1] != ':' || strings.EqualFold(letter, os.Getenv("SystemDrive")) {
		return errors.New("donne la lettre d'un disque, comme E:, mais pas celle du disque de Windows")
	}
	volume, err := volumePath(letter)
	if err != nil {
		return fmt.Errorf("disque %s : %w", letter, err)
	}
	const folder = "LabPulse sauvegardes"
	if err := os.MkdirAll(letter+`\`+folder, 0o700); err != nil {
		return err
	}
	// Impossible, and not needed, on a disk without rights such as exFAT.
	_, _ = call(nil, "icacls", letter+`\`+folder, "/grant", sidLocalService+":(OI)(CI)M")
	s, err := l.Load()
	if err != nil {
		return err
	}
	s.BackupDir = volume + folder
	if err := l.Save(s); err != nil {
		return err
	}
	return l.Backup()
}

// Opened is a backup whose code is right, ready to be put back.
type Opened struct {
	folder string
	code   string
	s      Settings
}

// Close removes the extracted files.
func (o Opened) Close() { _ = os.RemoveAll(o.folder) }

// Open checks and extracts a backup. Nothing is changed yet. An empty code means
// the one of this server.
func (l Layout) Open(file, code string) (Opened, error) {
	o := Opened{code: strings.ToLower(strings.TrimSpace(code))}
	if o.code == "" {
		own, err := os.ReadFile(l.File(RecoveryFile))
		if err != nil {
			return o, err
		}
		o.code = strings.TrimSpace(string(own))
	}
	var err error
	if o.folder, err = os.MkdirTemp(l.File("tmp"), "restore"); err != nil {
		return o, err
	}
	if err = ReadArchive(file, o.folder, o.code); err == nil {
		o.s, err = Layout{Data: o.folder}.Load()
	}
	if err != nil {
		o.Close()
	}
	return o, err
}

// Restore puts a backup in place of the present data. The database is first filled
// beside the current one: a failure changes nothing.
func (l Layout) Restore(o Opened) error {
	s, err := l.Load()
	if err != nil {
		return err
	}
	env := l.dbEnv(s)
	if err := startService(databaseService); err != nil {
		return err
	}
	if _, err := call(env, l.Postgres("dropdb.exe"), "--if-exists", "labpulse_new"); err != nil {
		return err
	}
	if _, err := call(env, l.Postgres("createdb.exe"), "labpulse_new"); err != nil {
		return err
	}
	if _, err := call(env, l.Postgres("pg_restore.exe"), "--exit-on-error", "-d", "labpulse_new", filepath.Join(o.folder, "database")); err != nil {
		return fmt.Errorf("la base n'a pas pu être relue, rien n'a été modifié : %w", err)
	}
	if err := stopService(serverService); err != nil {
		return err
	}
	if _, err := call(env, l.Postgres("dropdb.exe"), "--if-exists", "--force", "labpulse_before"); err != nil {
		return err
	}
	if _, err := call(env, l.Postgres("psql.exe"), "-d", "postgres", "-v", "ON_ERROR_STOP=1",
		"-c", "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='labpulse'",
		"-c", "ALTER DATABASE labpulse RENAME TO labpulse_before",
		"-c", "ALTER DATABASE labpulse_new RENAME TO labpulse"); err != nil {
		return err
	}
	// This server keeps its own database password, version and backup disk.
	s.SecretKey, s.Host = o.s.SecretKey, o.s.Host
	pki := l.File(`caddy\pki`)
	if err := errors.Join(
		l.Save(s),
		os.WriteFile(l.File(RecoveryFile), []byte(o.code+"\r\n"), 0o600),
		os.RemoveAll(l.File(`caddy\pki.before`)), os.Rename(pki, l.File(`caddy\pki.before`)),
		CopyDir(filepath.Join(o.folder, "pki"), pki),
		// Certificates signed by the former authority.
		os.RemoveAll(l.File(`caddy\certificates`)),
	); err != nil {
		return err
	}
	return l.Start()
}
