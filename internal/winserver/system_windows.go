package winserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Names of the two services.
const (
	databaseService = "LabPulseDB"
	serverService   = "LabPulseServer"
	firewallRule    = "LabPulse Server"
)

// Accounts, by number: their names depend on the language of Windows.
const (
	sidSystem         = "*S-1-5-18"
	sidAdmins         = "*S-1-5-32-544"
	sidLocalService   = "*S-1-5-19" // runs LabPulse
	sidNetworkService = "*S-1-5-20" // runs PostgreSQL
)

// DefaultLayout is the place of a real installation.
func DefaultLayout() Layout {
	return Layout{
		Programs: filepath.Join(os.Getenv("ProgramFiles"), "LabPulse Server"),
		Data:     filepath.Join(os.Getenv("ProgramData"), "LabPulse Server"),
	}
}

// call runs a short command, and returns what it printed.
func call(env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed programs.
	c.Env = append(os.Environ(), env...)
	out, err := c.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("%s : %w : %s", filepath.Base(name), err, text)
	}
	return text, nil
}

// protect replaces the rights of a folder: only these accounts, and nothing
// inherited from ProgramData, which every user can read.
func protect(path string, grants ...string) error {
	args := []string{path, "/inheritance:r"}
	for _, g := range append([]string{sidSystem + ":(OI)(CI)F", sidAdmins + ":(OI)(CI)F"}, grants...) {
		args = append(args, "/grant:r", g)
	}
	_, err := call(nil, "icacls", args...)
	return err
}

func currentUser() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return "*" + user.User.Sid.String(), nil
}

// withService opens a service. missing is returned when it does not exist.
func withService(name string, work func(*mgr.Mgr, *mgr.Service) error) (missing bool, err error) {
	m, err := mgr.Connect()
	if err != nil {
		return false, err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = s.Close() }()
	return false, work(m, s)
}

func waitState(s *mgr.Service, want svc.State) error {
	for range 240 {
		status, err := s.Query()
		if err != nil {
			return err
		}
		if status.State == want {
			return nil
		}
		if want == svc.Running && status.State == svc.Stopped {
			return fmt.Errorf("le service %s s'est arrêté au démarrage", s.Name)
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("le service %s ne répond pas", s.Name)
}

func startService(name string) error {
	missing, err := withService(name, func(_ *mgr.Mgr, s *mgr.Service) error {
		if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return err
		}
		return waitState(s, svc.Running)
	})
	if missing {
		return ErrNotInstalled
	}
	return err
}

func stopService(name string) error {
	_, err := withService(name, func(_ *mgr.Mgr, s *mgr.Service) error {
		if _, err := s.Control(svc.Stop); errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return nil
		} else if err != nil {
			return err
		}
		return waitState(s, svc.Stopped)
	})
	return err
}

func deleteService(name string) error {
	if err := stopService(name); err != nil {
		return err
	}
	_, err := withService(name, func(_ *mgr.Mgr, s *mgr.Service) error { return s.Delete() })
	return err
}

// Start starts both services and waits until LabPulse answers.
func (l Layout) Start() error {
	if err := startService(databaseService); err != nil {
		return err
	}
	if err := startService(serverService); err != nil {
		return err
	}
	return l.waitReady()
}

// Stop stops both services.
func Stop() error { return errors.Join(stopService(serverService), stopService(databaseService)) }

func (l Layout) waitReady() error {
	s, err := l.Load()
	if err != nil {
		return err
	}
	for range 90 {
		time.Sleep(time.Second)
		if err = l.Server(s, nil, io.Discard, "healthcheck"); err != nil {
			continue
		}
		var c net.Conn
		if c, err = (&net.Dialer{Timeout: time.Second}).Dial("tcp", "127.0.0.1:443"); err == nil { //nolint:noctx // one second at most.
			return c.Close()
		}
	}
	return fmt.Errorf("LabPulse ne répond pas après 90 secondes. Regarde %s : %w", l.File("logs"), err)
}

// Server runs one command of server.exe.
func (l Layout) Server(s Settings, stdin io.Reader, stdout io.Writer, args ...string) error {
	c := exec.Command(l.Program("server.exe"), args...) //nolint:gosec,noctx // our own program, used by a person.
	c.Env = append(os.Environ(), l.ServerEnv(s)...)
	var problems strings.Builder
	c.Stdin, c.Stdout, c.Stderr = stdin, stdout, &problems
	if err := c.Run(); err != nil {
		return fmt.Errorf("%w : %s", err, strings.TrimSpace(problems.String()))
	}
	return nil
}

func (l Layout) dbEnv(s Settings) []string {
	return []string{
		"PGHOST=127.0.0.1", fmt.Sprintf("PGPORT=%d", DatabasePort), "PGUSER=labpulse", "PGPASSWORD=" + s.DBPassword,
		"PGCONNECT_TIMEOUT=5", "PGCLIENTENCODING=UTF8",
	}
}

// Drive is a disk that could hold the backups.
type Drive struct {
	Letter string // E:
	Label  string
	Free   uint64
}

// Drives lists the disks, without the one of Windows nor the one of the kit.
func Drives(kit string) ([]Drive, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	var out []Drive
	for i := range 26 {
		letter := string(rune('A'+i)) + ":"
		if mask&(1<<i) == 0 || strings.EqualFold(letter, os.Getenv("SystemDrive")) || strings.EqualFold(letter, filepath.VolumeName(kit)) {
			continue
		}
		root, _ := windows.UTF16PtrFromString(letter + `\`)
		if t := windows.GetDriveType(root); t != windows.DRIVE_FIXED && t != windows.DRIVE_REMOVABLE {
			continue
		}
		d := Drive{Letter: letter}
		if err := windows.GetDiskFreeSpaceEx(root, &d.Free, nil, nil); err != nil {
			continue // an empty card reader, or not formatted
		}
		label := make([]uint16, 64)
		if windows.GetVolumeInformation(root, &label[0], uint32(len(label)), nil, nil, nil, nil, 0) == nil {
			d.Label = windows.UTF16ToString(label)
		}
		out = append(out, d)
	}
	return out, nil
}

// volumePath gives the name of a disk that does not change with its letter.
func volumePath(letter string) (string, error) {
	root, err := windows.UTF16PtrFromString(letter + `\`)
	if err != nil {
		return "", err
	}
	name := make([]uint16, 64)
	if err := windows.GetVolumeNameForVolumeMountPoint(root, &name[0], uint32(len(name))); err != nil {
		return "", err
	}
	return windows.UTF16ToString(name), nil
}
