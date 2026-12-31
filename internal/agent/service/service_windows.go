package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"labpulse/internal/agent"
	"labpulse/internal/protocol"
)

// StateDir holds the identity, the queue and the journal.
var StateDir = filepath.Join(os.Getenv("ProgramData"), "LabPulse")

var programDir = filepath.Join(os.Getenv("ProgramFiles"), "LabPulse")

const (
	pbtSuspend         = 0x4
	pbtResumeAutomatic = 0x12
	// Only the system and administrators; nothing inherited from ProgramData,
	// which every user can read.
	privateACL = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
)

// ProgramPath is where the installed program is.
func ProgramPath() string { return filepath.Join(programDir, "labpulse-agent.exe") }

// Prepare creates the protected state folder.
func Prepare() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("ouvre PowerShell en tant qu'administrateur")
	}
	if err := os.MkdirAll(StateDir, 0o700); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(privateACL)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(StateDir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// Install copies the program and starts the service, now and at each start.
func Install() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	if err := remove(m); err != nil {
		return err
	}
	path := ProgramPath()
	if err := copyProgram(path); err != nil {
		return err
	}
	s, err := m.CreateService(Name, path, mgr.Config{
		DisplayName: "LabPulse", Description: "Surveille l'état matériel de ce poste.",
		StartType: mgr.StartAutomatic,
	}, "run")
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	restart := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 5 * time.Second}
	recovery := errors.Join(
		s.SetRecoveryActions([]mgr.RecoveryAction{restart, restart, restart}, 86400),
		s.SetRecoveryActionsOnNonCrashFailures(true),
	)
	if err := s.Start(); err != nil {
		return err
	}
	if recovery != nil { // the agent works, but must be checked after a crash
		fmt.Println("Attention : le redémarrage automatique n'a pas pu être réglé :", recovery)
	}
	return nil
}

// Uninstall removes everything, including the identity and the queue.
func Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	return errors.Join(remove(m), os.RemoveAll(programDir), os.RemoveAll(StateDir))
}

func remove(m *mgr.Mgr) error {
	s, err := m.OpenService(Name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	_, _ = s.Control(svc.Stop)
	for range 40 {
		status, err := s.Query()
		if err != nil || status.State == svc.Stopped {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err := errors.Join(s.Delete(), s.Close()); err != nil {
		return err
	}
	// Windows removes the service a little later.
	for range 40 {
		s, err := m.OpenService(Name)
		if err != nil {
			return nil
		}
		_ = s.Close()
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("l'ancien service est encore en cours de suppression : ferme la fenêtre Services et réessaie")
}

func copyProgram(to string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(programDir, 0o755); err != nil {
		return err
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// Logger writes to a file of at most 2 x 1 MB, since a service has no screen.
func Logger() *slog.Logger {
	if service, err := svc.IsWindowsService(); err != nil || !service {
		return slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	path := filepath.Join(StateDir, "agent.log")
	return slog.New(slog.NewTextHandler(&rotating{path: path}, nil))
}

type rotating struct {
	path string
	file *os.File
	size int64
}

// Write is called by one goroutine at a time: slog's handler holds a lock.
func (r *rotating) Write(b []byte) (int, error) {
	if r.file != nil && r.size > 1<<20 {
		_ = r.file.Close()
		_ = os.Remove(r.path + ".old")
		_ = os.Rename(r.path, r.path+".old")
		r.file = nil
	}
	if r.file == nil {
		f, err := os.OpenFile(r.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, err
		}
		r.size = 0
		if info, err := f.Stat(); err == nil {
			r.size = info.Size()
		}
		r.file = f
	}
	n, err := r.file.Write(b)
	r.size += int64(n)
	return n, err
}

// Run works until Windows asks to stop, or until Ctrl+C in a console.
func Run(main Main) error {
	service, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if service {
		return svc.Run(Name, &handler{main: main})
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	main(ctx, nil, func() string { return protocol.GoodbyeStop })
	return nil
}

type handler struct{ main Main }

// Execute implements svc.Handler.
func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepts = svc.AcceptStop | svc.AcceptPreShutdown | svc.AcceptPowerEvent
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	power := make(chan agent.PowerEvent, 4)
	var shutdown atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.main(ctx, power, func() string {
			if shutdown.Load() {
				return protocol.GoodbyeShutdown
			}
			return protocol.GoodbyeStop
		})
	}()
	status <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case <-done:
			if ctx.Err() == nil {
				return false, 1 // unexpected end: Windows starts the service again
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.PreShutdown:
				shutdown.Store(r.Cmd == svc.PreShutdown)
				status <- svc.Status{State: svc.StopPending, WaitHint: 15000}
				cancel()
				<-done
				return false, 0
			case svc.PowerEvent:
				switch r.EventType {
				case pbtSuspend:
					send(power, agent.Suspend)
				case pbtResumeAutomatic:
					send(power, agent.Resume)
				}
			default:
				slog.Warn(fmt.Sprintf("unexpected request %d", r.Cmd))
			}
		}
	}
}

func send(c chan<- agent.PowerEvent, e agent.PowerEvent) {
	select {
	case c <- e:
	default:
	}
}
