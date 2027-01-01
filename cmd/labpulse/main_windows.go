// Command labpulse installs and manages the LabPulse server on Windows.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"labpulse/internal/winserver"
)

const usage = `Utilisation, dans PowerShell en tant qu'administrateur :
  labpulse status                     état du serveur et des sauvegardes
  labpulse start | stop               démarre ou arrête LabPulse
  labpulse admin EMAIL "NOM"          crée un administrateur
  labpulse reset-totp EMAIL           téléphone perdu : nouveau second facteur
  labpulse room CODE "NOM"            crée une salle
  labpulse key [NOMBRE]               clé d'installation pour NOMBRE postes, valable 24 h
  labpulse devices                    liste des postes
  labpulse revoke CODE                refuse un poste volé
  labpulse trial [JOURS]              mesures des derniers jours (7 au plus)
  labpulse backup                     sauvegarde maintenant
  labpulse backup-disk E:             choisit le disque externe des sauvegardes
  labpulse restore FICHIER            remet une sauvegarde
  labpulse install [ADRESSE]          installe ou met à jour, depuis la clé USB
  labpulse uninstall                  supprime LabPulse`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	l := winserver.DefaultLayout()
	if service, err := svc.IsWindowsService(); err == nil && service {
		return l.RunService()
	}
	if len(args) == 0 || args[0] == "help" {
		fmt.Println(usage)
		return nil
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("ouvre PowerShell en tant qu'administrateur")
	}
	arg := func(otherwise string) string {
		if len(args) > 1 {
			return args[1]
		}
		return otherwise
	}
	switch args[0] {
	case "install":
		self, err := os.Executable()
		if err != nil {
			return err
		}
		if err := l.Install(filepath.Dir(filepath.Dir(self)), arg(""), os.Stdout); err != nil {
			return err
		}
		code, err := os.ReadFile(l.File(winserver.RecoveryFile))
		fmt.Printf("\nCode de récupération, à écrire sur papier et à garder loin du serveur :\n\n    %s\n\nSans ce code, une sauvegarde ne peut pas être relue sur un autre PC.\n", strings.TrimSpace(string(code)))
		return err
	case "uninstall":
		return uninstall(l)
	}
	s, err := l.Load()
	if err != nil {
		return err
	}
	server := func(a ...string) error {
		return l.Server(s, os.Stdin, os.Stdout, a...)
	}
	need := func(n int) error {
		if len(args) <= n {
			return errors.New("il manque une réponse\n" + usage)
		}
		return nil
	}
	switch args[0] {
	case "start":
		return l.Start()
	case "stop":
		return winserver.Stop()
	case "status":
		return status(l, s)
	case "admin":
		if err := need(2); err != nil {
			return err
		}
		return server("create-admin", "-email", args[1], "-name", args[2])
	case "reset-totp":
		return server("reset-totp", "-email", arg(""))
	case "room":
		if err := need(2); err != nil {
			return err
		}
		return server("add-room", "-code", args[1], "-name", args[2])
	case "key":
		return server("enroll-token", "-uses", arg("1"))
	case "devices":
		return server("devices")
	case "revoke":
		return server("revoke", "-code", arg(""))
	case "trial":
		return server("trial", "-days", arg("7"))
	case "backup":
		if err := l.Backup(); err != nil {
			return err
		}
		fmt.Println("Sauvegarde faite :", l.Status().Message)
		return nil
	case "backup-disk":
		if err := l.UseDisk(arg("")); err != nil {
			return err
		}
		fmt.Println("Sauvegarde faite :", l.Status().Message)
		return nil
	case "restore":
		return restore(l, arg(""))
	default:
		return errors.New("commande inconnue\n" + usage)
	}
}

func status(l winserver.Layout, s winserver.Settings) error {
	fmt.Printf("LabPulse %s : https://%s\n", s.Version, s.Host)
	if err := l.Server(s, nil, io.Discard, "healthcheck"); err != nil {
		fmt.Println("Serveur : NE RÉPOND PAS. Essaie « labpulse start ».")
	} else {
		fmt.Println("Serveur : fonctionne")
	}
	b := l.Status()
	switch {
	case b.At.IsZero():
		fmt.Println("Sauvegarde : aucune pour le moment")
	case b.OK:
		fmt.Printf("Sauvegarde : %s, %s\n", b.At.Local().Format("02/01/2006 15:04"), b.Message)
	default:
		fmt.Printf("Sauvegarde : ÉCHEC le %s, %s\n", b.At.Local().Format("02/01/2006 15:04"), b.Message)
	}
	return nil
}

var input = bufio.NewReader(os.Stdin)

func ask(question string) (string, error) {
	fmt.Print(question)
	text, err := input.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || text == "") {
		return "", err
	}
	return strings.TrimSpace(text), nil
}

func restore(l winserver.Layout, file string) error {
	if _, err := os.Stat(file); err != nil {
		return errors.New("fichier introuvable")
	}
	backup, err := l.Open(file, "")
	if errors.Is(err, winserver.ErrBackup) {
		code, asked := ask("Code de récupération de cette sauvegarde : ")
		if asked != nil {
			return asked
		}
		backup, err = l.Open(file, code)
	}
	if err != nil {
		return fmt.Errorf("%w. Rien n'a été modifié", err)
	}
	defer backup.Close()
	fmt.Println("Les données actuelles de LabPulse seront remplacées par celles de", filepath.Base(file))
	answer, err := ask("Écris RESTAURER pour continuer : ")
	if err != nil {
		return err
	}
	if answer != "RESTAURER" {
		return errors.New("abandon, rien n'a été modifié")
	}
	if err := l.Restore(backup); err != nil {
		return err
	}
	s, err := l.Load()
	fmt.Println("Sauvegarde remise. Adresse du serveur : https://" + s.Host)
	return err
}

func uninstall(l winserver.Layout) error {
	answer, err := ask("Écris SUPPRIMER pour enlever LabPulse de ce PC (les données restent), ou TOUT pour effacer aussi les données : ")
	if err != nil {
		return err
	}
	if answer != "SUPPRIMER" && answer != "TOUT" {
		return errors.New("abandon, rien n'a été modifié")
	}
	return l.Uninstall(answer == "TOUT")
}
