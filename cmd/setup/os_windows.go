package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"

	"labpulse/internal/agent/service"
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
