// Command setup is the installation assistant: on the server, then on each
// computer. It only drives the programs of the USB stick, one question at a time.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// runner starts a program. stdin may be nil.
type runner func(stdin io.Reader, stdout io.Writer, name string, args ...string) error

func execute(stdin io.Reader, stdout io.Writer, name string, args ...string) error {
	c := exec.Command(name, args...) //nolint:gosec,noctx // programs of the kit; an installation has no time limit.
	c.Stdin, c.Stdout, c.Stderr = stdin, stdout, os.Stderr
	return c.Run()
}

func main() {
	d := newDialog()
	err := run(d)
	if err != nil {
		d.say("\nErreur : %v", err)
		d.say("Rien n'est perdu : corrige le problème, puis relance ce programme.")
	}
	if runtime.GOOS == "windows" && d.fd >= 0 { // the window would close at once
		d.say("\nAppuie sur Entrée pour fermer.")
		_, _ = d.line()
	}
	if err != nil {
		os.Exit(1)
	}
}

func run(d *dialog) error {
	kit := ""
	if len(os.Args) > 1 {
		kit = os.Args[1]
	} else {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		kit = filepath.Dir(self)
	}
	kit, err := filepath.Abs(kit)
	if err != nil {
		return err
	}
	if again, err := elevate(kit); again || err != nil {
		return err
	}
	d.say("Assistant d'installation de LabPulse")
	d.say("Entre crochets : la réponse proposée. Appuie sur Entrée pour l'accepter.")
	if runtime.GOOS == "linux" {
		d.say("\n1. Ce PC est le serveur LabPulse\n2. Ce PC est un poste à surveiller")
		choice, err := d.number("Ton choix", "1", 1, 2)
		if err != nil {
			return err
		}
		if choice == 1 {
			return newServerSetup(d, kit).run()
		}
	}
	return newComputerSetup(d, kit).run()
}

func missing(path string) error {
	if _, err := os.Stat(path); err != nil { //nolint:gosec // our own folder.
		return fmt.Errorf("fichier absent : %s. Copie le dossier complet sur la clé USB", path)
	}
	return nil
}
