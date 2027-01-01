// Command key is the developer's assistant for the signing key: it creates the key
// on this computer, makes a copy on a USB stick, then signs an installation folder.
// Schools never need it.
package main

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"labpulse/internal/agent/update"
	"labpulse/internal/signing"
)

type assistant struct {
	in      *bufio.Reader
	out     io.Writer
	home    string            // folder of the private key
	kit     string            // folder of this program
	trusted ed25519.PublicKey // key inside the agents of this kit, or nil
}

func main() {
	home, err := os.UserHomeDir()
	self, err2 := os.Executable()
	if err = errors.Join(err, err2); err == nil {
		a := assistant{bufio.NewReader(os.Stdin), os.Stdout, filepath.Join(home, ".labpulse"), filepath.Dir(self), update.Key()}
		err = a.run()
		if err != nil {
			a.say("\nErreur : %v", err)
		}
		a.say("\nAppuie sur Entrée pour fermer.")
		_, _ = a.in.ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}

func (a assistant) say(format string, args ...any) { _, _ = fmt.Fprintf(a.out, format+"\n", args...) }

func (a assistant) ask(question string) (string, error) {
	_, _ = fmt.Fprint(a.out, question)
	text, err := a.in.ReadString('\n')
	if err != nil && text == "" {
		return "", errors.New("interrompu")
	}
	return strings.TrimSpace(text), nil
}

func (a assistant) private() string { return filepath.Join(a.home, "signing.key") }
func (a assistant) public() string  { return filepath.Join(a.home, "public.key") }

func (a assistant) run() error {
	a.say("Clé de signature de LabPulse\n")
	a.say("Elle prouve aux agents qu'une mise à jour vient bien de toi.")
	if _, err := os.Stat(a.private()); errors.Is(err, os.ErrNotExist) {
		if a.trusted != nil {
			return fmt.Errorf("les agents de ce dossier ont déjà une clé, mais elle n'est pas sur ce PC. Remets ta copie « signing.key » et « public.key » dans %s", a.home)
		}
		if err := a.create(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	public, err := os.ReadFile(a.public())
	if err != nil {
		return fmt.Errorf("le fichier « public.key » manque dans %s : remets ta copie", a.home)
	}
	if a.trusted == nil {
		a.say("\nLes agents de ce dossier ne connaissent pas encore ta clé.")
		a.say("Envoie cette ligne à Claude. Elle est PUBLIQUE, elle ne permet pas de signer :\n\n    %s", strings.TrimSpace(string(public)))
		a.say("\nN'envoie jamais le fichier signing.key, à personne.")
		return nil
	}
	if strings.TrimSpace(string(public)) != base64.StdEncoding.EncodeToString(a.trusted) {
		return errors.New("les agents de ce dossier ont été faits avec une autre clé que la tienne")
	}
	return a.sign()
}

func (a assistant) create() error {
	answer, err := a.ask("\nCréer la clé maintenant ? À faire une seule fois (o/n) : ")
	if err != nil {
		return err
	}
	if !strings.HasPrefix(strings.ToLower(answer), "o") {
		return errors.New("aucune clé n'a été créée")
	}
	if err := signing.NewKey(a.private(), a.public()); err != nil {
		return err
	}
	a.say("Clé créée dans %s", a.home)
	a.say("\nFais maintenant une copie sur une clé USB que tu rangeras en lieu sûr.")
	a.say("Ce ne doit pas être la clé USB d'installation. Sans copie, une panne de ce PC empêcherait toute mise à jour future.")
	for {
		answer, err := a.ask("Lettre de cette clé USB, comme E (ou « plus tard ») : ")
		if err != nil {
			return err
		}
		if strings.HasPrefix(strings.ToLower(answer), "plus") {
			a.say("ATTENTION : copie toi-même le dossier %s avant de continuer.", a.home)
			return nil
		}
		if len(strings.TrimRight(answer, `:\`)) == 1 {
			answer = strings.ToUpper(strings.TrimRight(answer, `:\`)) + `:\`
		}
		if err := a.copyTo(answer); err != nil {
			a.say("  Copie impossible : %v", err)
			continue
		}
		a.say("Copie faite et vérifiée. Éjecte cette clé USB et range-la.")
		return nil
	}
}

// copyTo copies both halves, and reads them again.
func (a assistant) copyTo(root string) error {
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return errors.New("ce disque n'existe pas")
	}
	if rel, err := filepath.Rel(root, a.kit); err == nil && filepath.IsLocal(rel) {
		return errors.New("c'est le disque du dossier d'installation, choisis-en un autre")
	}
	folder := filepath.Join(root, "LabPulse cle de signature")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	for _, from := range []string{a.private(), a.public()} {
		data, err := os.ReadFile(from) //nolint:gosec // our own folder.
		if err != nil {
			return err
		}
		to := filepath.Join(folder, filepath.Base(from))
		if old, err := os.ReadFile(to); err == nil && !bytes.Equal(old, data) { //nolint:gosec // same
			return errors.New("une autre clé est déjà sur ce disque")
		}
		if err := os.WriteFile(to, data, 0o600); err != nil { //nolint:gosec // same
			return err
		}
		if again, err := os.ReadFile(to); err != nil || !bytes.Equal(again, data) { //nolint:gosec // same
			return errors.New("la copie est abîmée")
		}
	}
	return nil
}

func (a assistant) sign() error {
	version, err := os.ReadFile(filepath.Join(a.kit, "VERSION"))
	if err != nil {
		return errors.New("lance ce programme depuis le dossier d'installation complet")
	}
	v := strings.TrimSpace(string(version))
	agent := filepath.Join(a.kit, "agents", "windows", "labpulse-agent.exe")
	if err := signing.Sign(a.private(), a.public(), "windows", v, agent, filepath.Join(a.kit, "updates")); err != nil {
		return err
	}
	a.say("\nDossier signé. Après la mise à jour du serveur avec ce dossier, les agents passeront seuls à la version %s.", v)
	return nil
}
