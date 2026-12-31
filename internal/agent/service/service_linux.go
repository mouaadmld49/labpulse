package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"labpulse/internal/agent"
	"labpulse/internal/protocol"
)

// StateDir holds the identity and the queue.
const StateDir = "/var/lib/labpulse-agent"

const (
	program   = "/usr/local/bin/labpulse-agent"
	unitPath  = "/etc/systemd/system/labpulse-agent.service"
	sleepPath = "/usr/lib/systemd/system-sleep/labpulse-agent"
)

// Root is needed for smartctl and for the hardware serial numbers. Everything
// else is taken away. /usr/local/bin is writable for the signed updates.
const unit = `[Unit]
Description=LabPulse agent
Wants=network-online.target
After=network-online.target

[Service]
ExecStart=/usr/local/bin/labpulse-agent run
Restart=always
RestartSec=5
TimeoutStopSec=15
StateDirectory=labpulse-agent
StateDirectoryMode=0700
MemoryMax=80M
CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN CAP_DAC_READ_SEARCH
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=/usr/local/bin
ProtectHome=read-only
ProtectKernelModules=yes
ProtectControlGroups=yes
PrivateTmp=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes

[Install]
WantedBy=multi-user.target
`

// sleepHook announces the suspension, then the wake-up.
const sleepHook = `#!/bin/sh
case "$1" in
pre) systemctl kill --signal=USR1 labpulse-agent.service; sleep 1 ;;
post) systemctl kill --signal=USR2 labpulse-agent.service ;;
esac
exit 0
`

// ProgramPath is where the installed program is.
func ProgramPath() string { return program }

// Prepare creates the protected state folder.
func Prepare() error {
	if os.Geteuid() != 0 {
		return errors.New("cette commande demande sudo")
	}
	if err := os.MkdirAll(StateDir, 0o700); err != nil {
		return err
	}
	return os.Chmod(StateDir, 0o700) //nolint:gosec // a folder needs the execute bit.
}

// Install copies the program and starts the service, now and at each start.
func Install() error {
	if err := copyProgram(); err != nil {
		return err
	}
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil { //nolint:gosec // public by nature.
		return err
	}
	if err := os.MkdirAll("/usr/lib/systemd/system-sleep", 0o755); err != nil { //nolint:gosec // public by nature.
		return err
	}
	if err := os.WriteFile(sleepPath, []byte(sleepHook), 0o755); err != nil { //nolint:gosec // must be executable.
		return err
	}
	return errors.Join(systemctl("daemon-reload"), systemctl("enable", Name), systemctl("restart", Name))
}

// Uninstall removes everything, including the identity and the queue.
func Uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("cette commande demande sudo")
	}
	err := systemctl("disable", "--now", Name)
	for _, path := range []string{unitPath, sleepPath, program} {
		if e := os.Remove(path); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}
	return errors.Join(err, systemctl("daemon-reload"), os.RemoveAll(StateDir))
}

func copyProgram() error {
	self, err := os.Executable()
	if err != nil || self == program {
		return err
	}
	in, err := os.Open(self) //nolint:gosec // this very program.
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	// A running program cannot be overwritten, but can be replaced.
	tmp := program + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755) //nolint:gosec // must be executable.
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, program)
}

func systemctl(args ...string) error {
	out, err := exec.Command("systemctl", args...).CombinedOutput() //nolint:gosec,noctx // fixed arguments, short command.
	if err != nil {
		return fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Logger writes to the journal through standard error.
func Logger() *slog.Logger { return slog.New(slog.NewTextHandler(os.Stderr, nil)) }

// Run works until systemd asks to stop.
func Run(main Main) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	power := make(chan agent.PowerEvent, 4)
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGUSR1, syscall.SIGUSR2)
	go func() {
		for s := range signals {
			if s == syscall.SIGUSR1 {
				power <- agent.Suspend
			} else {
				power <- agent.Resume
			}
		}
	}()
	main(ctx, power, stopReason)
	return nil
}

func stopReason() string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "systemctl", "is-system-running").Output()
	if strings.TrimSpace(string(out)) == "stopping" {
		return protocol.GoodbyeShutdown
	}
	return protocol.GoodbyeStop
}
