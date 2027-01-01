package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"labpulse/internal/agent/service"
	"labpulse/internal/winserver"
)

// elevate starts this program again as an administrator, after the usual question
// of Windows. again tells that the new window does the work.
func elevate(kit string) (again bool, err error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}
	self, err := os.Executable()
	if err != nil {
		return false, err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(self)
	if err != nil {
		return false, err
	}
	// The last \. keeps the closing quote of a root such as E:\ readable.
	args, err := windows.UTF16PtrFromString(`"` + kit + `\."`)
	if err != nil {
		return false, err
	}
	if err := windows.ShellExecute(0, verb, file, args, nil, windows.SW_SHOWNORMAL); err != nil {
		return false, errors.New("ce programme demande l'autorisation de Windows : relance-le et réponds Oui")
	}
	os.Exit(0) // no need to keep this first window
	return true, nil
}

func installedAgent() string { return service.ProgramPath() }

func thisSystem(kit string) serverSystem {
	l := winserver.DefaultLayout()
	fromKit := filepath.Join(kit, "server", "labpulse.exe")
	return serverSystem{
		needed: fromKit, tool: l.Program("labpulse.exe"), recovery: l.File(winserver.RecoveryFile),
		install: func(host string) []string { return []string{fromKit, "install", host} },
		installed: func() (string, string) {
			s, err := l.Load()
			if err != nil {
				return "", ""
			}
			return s.Version, s.Host
		},
		prepare: noSleep, disk: windowsDisk,
	}
}

func noSleep(s *serverSetup) error {
	s.title("la mise en veille")
	s.say("En veille, le serveur ne surveille plus rien.")
	wanted, err := s.yes("Désactiver la veille automatique de ce PC quand il est branché au courant ?")
	if err != nil || !wanted {
		return err
	}
	for _, what := range []string{"standby-timeout-ac", "hibernate-timeout-ac"} {
		if err := s.start(nil, s.out, "powercfg", "/change", what, "0"); err != nil {
			return err
		}
	}
	return nil
}

func windowsDisk(s *serverSetup) error {
	drives, err := winserver.Drives(s.kit)
	if err != nil {
		return err
	}
	var names, lines []string
	for _, d := range drives {
		names = append(names, d.Letter)
		lines = append(lines, fmt.Sprintf("%s  %s  (%d Go libres)", d.Letter, d.Label, d.Free/1e9))
	}
	return s.chooseDisk(names, lines)
}
