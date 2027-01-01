package winserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// backupNow is a request of our own to the service.
const backupNow = svc.Cmd(128)

// RunService is the work of the Windows service.
func (l Layout) RunService() error { return svc.Run(serverService, &supervisor{l: l}) }

type supervisor struct{ l Layout }

// Execute implements svc.Handler.
func (v *supervisor) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	log := &journal{path: v.l.File(`logs\labpulse.log`)}
	settings, err := v.l.Load()
	if err != nil {
		log.say("settings: %v", err)
		return false, 1
	}
	if err := dieTogether(); err != nil {
		log.say("job: %v", err)
		return false, 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	asked := make(chan struct{}, 1)
	wg.Go(func() { v.keep(ctx, log, "server.exe", v.l.ServerEnv(settings), "serve") })
	wg.Go(func() {
		v.keep(ctx, log, "caddy.exe", v.l.CaddyEnv(settings), "run", "--adapter", "caddyfile", "--config", v.l.Program("Caddyfile"))
	})
	wg.Go(func() { v.backups(ctx, log, asked) })
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for r := range requests {
		switch r.Cmd {
		case svc.Interrogate:
			status <- r.CurrentStatus
		case backupNow:
			select {
			case asked <- struct{}{}:
			default:
			}
		case svc.Stop, svc.Shutdown:
			status <- svc.Status{State: svc.StopPending, WaitHint: 25000}
			cancel()
			wg.Wait()
			return false, 0
		}
	}
	return false, 0
}

// dieTogether stops server.exe and caddy.exe when this process disappears, even
// after a crash: they would keep the ports.
func dieTogether() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { //nolint:gosec // the way of this Windows function.
		return err
	}
	return windows.AssignProcessToJobObject(job, windows.CurrentProcess())
}

// keep runs a program, and starts it again when it ends.
func (v *supervisor) keep(ctx context.Context, log io.Writer, name string, env []string, args ...string) {
	for ctx.Err() == nil {
		c := exec.CommandContext(ctx, v.l.Program(name), args...) //nolint:gosec // our own programs.
		c.Env = append(os.Environ(), append(env, "TEMP="+v.l.File("tmp"), "TMP="+v.l.File("tmp"))...)
		c.Dir, c.Stdout, c.Stderr = v.l.File("tmp"), log, log
		// server.exe stops by itself when its input is closed; caddy.exe has
		// nothing to finish.
		if name == "server.exe" {
			in, err := c.StdinPipe()
			if err == nil {
				c.Cancel, c.WaitDelay = in.Close, 15*time.Second
			}
		}
		err := c.Run()
		if ctx.Err() != nil {
			return
		}
		_, _ = fmt.Fprintf(log, "%s %s ended, starting again: %v\n", time.Now().Format(time.RFC3339), name, err)
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

func (v *supervisor) backups(ctx context.Context, log *journal, asked <-chan struct{}) {
	// Not during the start.
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-asked:
		case <-tick.C:
			if !Due(time.Now(), v.l.Status().At) {
				continue
			}
		}
		s := Status{OK: true, At: time.Now().UTC()}
		file, err := v.l.makeBackup(time.Now())
		s.Message = file
		if err != nil {
			s.OK, s.Message = false, err.Error()
			log.say("backup: %v", err)
		}
		if err := v.l.SetStatus(s); err != nil {
			log.say("backup status: %v", err)
		}
	}
}

// journal is a file of at most 2 x 5 MB, shared by the programs.
type journal struct {
	path string
	mu   sync.Mutex
	file *os.File
	size int64
}

func (j *journal) say(format string, args ...any) {
	_, _ = fmt.Fprintf(j, time.Now().Format(time.RFC3339)+" "+format+"\n", args...)
}

// Write implements io.Writer. A full disk must not stop the server: the line is
// then lost.
func (j *journal) Write(b []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file != nil && j.size > 5<<20 {
		_ = j.file.Close()
		_ = os.Remove(j.path + ".old")
		_ = os.Rename(j.path, j.path+".old")
		j.file = nil
	}
	if j.file == nil {
		f, err := os.OpenFile(j.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return len(b), nil
		}
		j.file, j.size = f, 0
		if info, err := f.Stat(); err == nil {
			j.size = info.Size()
		}
	}
	n, _ := j.file.Write(b)
	j.size += int64(n)
	return len(b), nil
}

var errTimeout = errors.New("la sauvegarde n'est pas finie après 30 minutes")
