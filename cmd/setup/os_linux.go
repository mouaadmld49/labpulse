package main

import (
	"errors"
	"os"

	"labpulse/internal/agent/service"
)

func elevate(string) (again bool, err error) {
	if os.Geteuid() != 0 {
		return false, errors.New("lance cette commande avec sudo")
	}
	return false, nil
}

func installedAgent() string { return service.ProgramPath() }
